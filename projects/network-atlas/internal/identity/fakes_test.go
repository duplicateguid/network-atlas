package identity

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	macA       = "00:00:5e:00:53:01"
	macB       = "00:00:5e:00:53:02"
	macOwn     = "00:00:5e:00:53:10"
	macWifi    = "00:00:5e:00:53:11"
	macPrivate = "02:00:5e:00:53:24"

	ipA    = "192.168.50.21"
	ipB    = "192.168.50.22"
	ipC    = "192.168.50.23"
	ipOwn  = "192.168.50.10"
	ip6A   = "2001:db8:50::21"
	ip6B   = "2001:db8:50::22"
	ipLink = "fe80::21"

	eth    = "eth0"
	docker = "docker0"
	cidr   = "192.168.50.0/24"
	cast   = "_googlecast._tcp"
	ipp    = "_ipp._tcp"
	sshd   = "sshd"
)

var start = time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)

// fakeStore keeps devices as internal/store does, as far as a Merger sees it.
type fakeStore struct {
	mu        sync.Mutex
	devices   []model.Device
	changes   []model.Change
	sightings []model.Sighting
	evidence  map[string][]model.Evidence
	updates   []model.Update
	host      model.Host

	devicesErr, deviceErr, hostErr, changesErr error
	// applyErrs are returned by the next calls of Apply, one each.
	applyErrs []error
}

func (s *fakeStore) Devices(context.Context) ([]model.Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []model.Device{}
	for _, device := range s.devices {
		result = append(result, filled(device))
	}
	return result, s.devicesErr
}

func filled(device model.Device) model.Device {
	device = cloneDevice(device)
	device.Name = resolved(device.Facts, model.FieldName)
	device.Hostname = resolved(device.Facts, model.FieldHostname)
	return device
}

func (s *fakeStore) index(id string) int {
	return slices.IndexFunc(s.devices, func(device model.Device) bool { return device.ID == id })
}

func (s *fakeStore) Device(_ context.Context, id string) (model.Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.index(id)
	if index < 0 || s.deviceErr != nil {
		return model.Device{}, fmt.Errorf("read %s: %w", id, model.ErrNotFound)
	}
	return filled(s.devices[index]), nil
}

func (s *fakeStore) Host(context.Context) (model.Host, error) {
	return s.host, s.hostErr
}

func (s *fakeStore) Changes(_ context.Context, filter model.ChangeFilter) ([]model.Change, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result []model.Change
	for _, change := range slices.Backward(s.changes) {
		if change.DeviceID == filter.DeviceID && slices.Contains(filter.Kinds, change.Kind) {
			result = append(result, change)
		}
	}
	return result[:min(len(result), filter.Limit)], s.changesErr
}

func (s *fakeStore) Apply(_ context.Context, update model.Update) ([]model.Change, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.applyErrs) > 0 {
		err := s.applyErrs[0]
		s.applyErrs = s.applyErrs[1:]
		if err != nil {
			return nil, err
		}
	}
	devices := s.applied(update)
	macs := map[string]bool{}
	for _, device := range devices {
		if device.MAC != "" && macs[device.MAC] {
			return nil, fmt.Errorf("two devices with %s: %w", device.MAC, model.ErrInvalid)
		}
		macs[device.MAC] = true
	}
	s.devices = devices
	s.updates = append(s.updates, update)
	for _, sighting := range update.Sightings {
		if !slices.Contains(s.sightings, sighting) {
			s.sightings = append(s.sightings, sighting)
		}
	}
	if s.evidence == nil {
		s.evidence = map[string][]model.Evidence{}
	}
	for id, evidence := range update.Evidence {
		s.evidence[id] = evidence
	}
	var recorded []model.Change
	for _, change := range update.Changes {
		change.ID = fmt.Sprintf("c%d", len(s.changes)+1)
		s.changes = append(s.changes, change)
		recorded = append(recorded, change)
	}
	return recorded, nil
}

// applied is what the devices are after an update, keeping what the user said.
func (s *fakeStore) applied(update model.Update) []model.Device {
	devices := slices.Clone(s.devices)
	for _, written := range update.Devices {
		written = cloneDevice(written)
		kept := slices.DeleteFunc(written.Facts, func(fact model.Fact) bool { return !discovered(fact) })
		index := slices.IndexFunc(devices, func(device model.Device) bool { return device.ID == written.ID })
		if index < 0 {
			written.Facts = kept
			devices = append(devices, written)
			continue
		}
		for _, fact := range devices[index].Facts {
			if !discovered(fact) {
				kept = append(kept, fact)
			}
		}
		written.Facts, written.Known = kept, devices[index].Known
		devices[index] = written
	}
	return slices.DeleteFunc(devices, func(device model.Device) bool { return update.Merged[device.ID] != "" })
}

func (s *fakeStore) DeleteDevice(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.index(id)
	if index < 0 {
		return model.ErrNotFound
	}
	s.devices = slices.Delete(s.devices, index, index+1)
	return nil
}

// fakeClassifier calls a device with a cast service a speaker and labels it.
type fakeClassifier struct{}

func (fakeClassifier) Classify(device model.Device) model.Device {
	device.Facts = slices.DeleteFunc(slices.Clone(device.Facts), func(fact model.Fact) bool {
		return fact.Source == model.SourceRules
	})
	device.Services = slices.Clone(device.Services)
	for index := range device.Services {
		if device.Services[index].Name != cast {
			continue
		}
		device.Services[index].Label = "Google Cast"
		device.Facts = append(device.Facts, model.Fact{
			Field: model.FieldType, Value: string(model.TypeSpeaker),
			Source: model.SourceRules, Level: model.LevelDerived,
		})
	}
	return device
}

type fakeBus struct {
	mu     sync.Mutex
	events []model.Event
}

func (b *fakeBus) Publish(event model.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, event)
}

func (b *fakeBus) Subscribe(context.Context) <-chan model.Event { return nil }

func (b *fakeBus) count(kind model.EventType) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	count := 0
	for _, event := range b.events {
		if event.Type == kind {
			count++
		}
	}
	return count
}

// harness is a Merger over fakes, with a clock that a test moves.
type harness struct {
	t      *testing.T
	store  *fakeStore
	bus    *fakeBus
	log    *bytes.Buffer
	merger *Merger
	now    time.Time
	ids    int
	read   int // changes already returned by newChanges
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		t: t, store: &fakeStore{host: model.Host{Interface: eth}}, bus: &fakeBus{}, log: &bytes.Buffer{}, now: start,
	}
	merger, err := New(Options{
		Store: h.store, Classifier: fakeClassifier{}, Events: h.bus, Log: h.log,
		Now:   func() time.Time { return h.now },
		NewID: func() string { h.ids++; return fmt.Sprintf("d%d", h.ids) },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h.merger = merger
	return h
}

func (h *harness) later(duration time.Duration) { h.now = h.now.Add(duration) }

func (h *harness) observe(observations ...model.Observation) {
	h.t.Helper()
	if err := h.merger.Observe(context.Background(), h.stamp(observations)); err != nil {
		h.t.Fatalf("Observe: %v", err)
	}
}

func (h *harness) sweep(observations ...model.Observation) {
	h.t.Helper()
	request := model.ScanRequest{Tier: model.TierSweep, Subnets: []model.Subnet{{CIDR: cidr}, {CIDR: "bad"}}}
	if err := h.merger.FinishSweep(context.Background(), request, h.stamp(observations)); err != nil {
		h.t.Fatalf("FinishSweep: %v", err)
	}
}

// stamp gives the current time to observations that have none.
func (h *harness) stamp(observations []model.Observation) []model.Observation {
	result := slices.Clone(observations)
	for index := range result {
		if result[index].ObservedAt.IsZero() {
			result[index].ObservedAt = h.now
		}
	}
	return result
}

func (h *harness) device(id string) model.Device {
	h.t.Helper()
	device, err := h.store.Device(context.Background(), id)
	if err != nil {
		h.t.Fatalf("Device(%s): %v", id, err)
	}
	return device
}

func (h *harness) deviceIDs() []string {
	result := []string{}
	for _, device := range h.store.devices {
		result = append(result, device.ID)
	}
	return result
}

// newChanges returns what was recorded since the last call.
func (h *harness) newChanges() []model.Change {
	result := h.store.changes[h.read:]
	h.read = len(h.store.changes)
	return result
}

// kinds describes changes as their device and kind, with what moved.
func kinds(changes []model.Change) []string {
	result := []string{}
	for _, change := range changes {
		text := change.DeviceID + " " + string(change.Kind)
		if change.From != "" || change.To != "" {
			text += " " + change.From + ">" + change.To
		}
		if change.Service != nil {
			text += " " + change.Service.Name
		}
		result = append(result, text)
	}
	return result
}

// current lists the addresses a device holds.
func current(device model.Device) []string {
	result := []string{}
	for _, address := range device.Addresses {
		if address.Current {
			result = append(result, address.IP)
		}
	}
	return result
}

func expect[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if fmt.Sprintf("%#v", got) != fmt.Sprintf("%#v", want) {
		t.Errorf("%s = %#v, want %#v", what, got, want)
	}
}

// answered is what a sweep sees of a device that replies.
func answered(mac string, ips ...string) model.Observation {
	return model.Observation{
		Source: model.SourceNmap, Tier: model.TierSweep, Interface: eth,
		MAC: mac, Addresses: ips, Reach: model.ReachAnswered,
	}
}

func heard(mac string, ips ...string) model.Observation {
	return model.Observation{
		Source: model.SourceMDNS, Tier: model.TierListen, Interface: eth,
		MAC: mac, Addresses: ips, Reach: model.ReachAdvertised,
	}
}

func neighbour(reach model.Reach, mac string, ips ...string) model.Observation {
	return model.Observation{
		Source: model.SourceNeighbour, Tier: model.TierListen, Interface: eth,
		MAC: mac, Addresses: ips, Reach: reach,
	}
}

// own is what an inventory reads of an interface of this machine.
func own(mac, networkInterface string, ips ...string) model.Observation {
	return model.Observation{
		Source: model.SourceIP, Tier: model.TierInventory, Interface: networkInterface,
		MAC: mac, Addresses: ips, ThisMachine: true,
	}
}

func sockets(services ...model.Service) model.Observation {
	return model.Observation{
		Source: model.SourceSockets, Tier: model.TierInventory, ThisMachine: true, Services: services,
	}
}

func socket(name string, port int, exposure model.Exposure, bind string) model.Service {
	return model.Service{Name: name, Protocol: "tcp", Port: port, Exposure: exposure, Binds: []string{bind}}
}

func fact(field model.Field, value, source string) model.Fact {
	return model.Fact{Field: field, Value: value, Source: source, Level: model.LevelStated}
}

func with(observation model.Observation, facts ...model.Fact) model.Observation {
	observation.Facts = facts
	return observation
}

func serving(observation model.Observation, names ...string) model.Observation {
	for _, name := range names {
		observation.Services = append(observation.Services, model.Service{Name: name, Protocol: "tcp", Port: 80})
	}
	return observation
}
