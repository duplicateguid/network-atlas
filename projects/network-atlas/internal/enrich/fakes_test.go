package enrich

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/enrich/enrichtest"
	"udit.ca/network-atlas/internal/model"
)

const testUser = "demo"

// fakeStore keeps in memory what a Queue reads and writes.
type fakeStore struct {
	mu      sync.Mutex
	devices []model.Device
	states  map[string]model.Enrichment
	runs    []model.AIRun
	// failures maps a method name to the error it returns.
	failures map[string]error
}

func (s *fakeStore) failure(method string) error { return s.failures[method] }

func (s *fakeStore) fail(method string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures[method] = err
}

// read copies a device with its status filled as model.Enrichment describes, and
// the resolved fields that the queue reads.
func (s *fakeStore) read(device model.Device) model.Device {
	device.Facts = slices.Clone(device.Facts)
	known := slices.DeleteFunc(slices.Clone(device.Facts), func(fact model.Fact) bool {
		return fact.Level == model.LevelSuggested
	})
	slices.SortStableFunc(known, compareFacts)
	device.Name, device.Type = strongest(known, model.FieldName), model.DeviceType(strongest(known, model.FieldType))
	device.Vendor, device.Model = strongest(known, model.FieldVendor), strongest(known, model.FieldModel)
	device.Tags = nil
	if tags := strongest(known, model.FieldTags); tags != "" {
		device.Tags = strings.Split(tags, tagSeparator)
	}
	device.Enrichment = s.states[device.ID].Status
	if device.Enrichment == model.EnrichmentSuggested && countSuggestions(device) == 0 {
		device.Enrichment = model.EnrichmentDone
	}
	return device
}

func (s *fakeStore) index(id string) int {
	return slices.IndexFunc(s.devices, func(device model.Device) bool { return device.ID == id })
}

func (s *fakeStore) Devices(context.Context) ([]model.Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []model.Device{}
	for _, device := range s.devices {
		result = append(result, s.read(device))
	}
	return result, s.failure("Devices")
}

func (s *fakeStore) Device(_ context.Context, id string) (model.Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.index(id) < 0 {
		return model.Device{}, model.ErrNotFound
	}
	return s.read(s.devices[s.index(id)]), s.failure("Device")
}

func (s *fakeStore) AddSuggestions(_ context.Context, id string, facts []model.Fact) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.index(id) < 0 {
		return model.ErrNotFound
	}
	if err := s.failure("AddSuggestions"); err != nil {
		return err
	}
	device := &s.devices[s.index(id)]
	// As model.EnrichmentStore says, a suggestion replaces the earlier one for
	// the same field.
	kept := slices.DeleteFunc(slices.Clone(device.Facts), func(old model.Fact) bool {
		return old.Level == model.LevelSuggested &&
			slices.ContainsFunc(facts, func(fact model.Fact) bool { return fact.Field == old.Field })
	})
	device.Facts = append(kept, facts...)
	return nil
}

func (s *fakeStore) SaveEnrichments(ctx context.Context, states []model.Enrichment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, state := range states {
		if s.index(state.DeviceID) < 0 {
			return model.ErrNotFound
		}
	}
	if err := s.failure("SaveEnrichments"); err != nil {
		return err
	}
	for _, state := range states {
		s.states[state.DeviceID] = state
	}
	return nil
}

func (s *fakeStore) Enrichments(context.Context) ([]model.Enrichment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []model.Enrichment{}
	for _, state := range s.states {
		result = append(result, state)
	}
	return result, s.failure("Enrichments")
}

func (s *fakeStore) SaveAIRun(ctx context.Context, run model.AIRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.failure("SaveAIRun"); err != nil {
		return err
	}
	s.runs = slices.DeleteFunc(s.runs, func(old model.AIRun) bool { return old.ID == run.ID })
	s.runs = append(s.runs, run)
	slices.SortFunc(s.runs, func(a, b model.AIRun) int { return b.SentAt.Compare(a.SentAt) })
	return nil
}

func (s *fakeStore) AIRuns(_ context.Context, since time.Time) ([]model.AIRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []model.AIRun{}
	for _, run := range s.runs {
		if !run.SentAt.Before(since) {
			result = append(result, run)
		}
	}
	return result, s.failure("AIRuns")
}

// change edits a stored device.
func (s *fakeStore) change(id string, edit func(*model.Device)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edit(&s.devices[s.index(id)])
}

func (s *fakeStore) remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices = slices.Delete(s.devices, s.index(id), s.index(id)+1)
	delete(s.states, id)
}

func (s *fakeStore) state(id string) model.Enrichment {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.states[id]
}

// suggestions returns the suggested facts of a device.
func (s *fakeStore) suggestions(id string) []model.Fact {
	device, _ := s.Device(context.Background(), id)
	return slices.DeleteFunc(device.Facts, func(fact model.Fact) bool { return fact.Level != model.LevelSuggested })
}

type fakeSettings struct {
	mu    sync.Mutex
	value model.AISettings
	err   error
}

func (s *fakeSettings) Settings(context.Context) (model.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return model.Settings{AI: s.value}, s.err
}

func (s *fakeSettings) set(edit func(*fakeSettings)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edit(s)
}

// fakeBus is a model.EventBus that keeps what was published.
type fakeBus struct {
	mu          sync.Mutex
	published   []model.Event
	subscribers []chan model.Event
}

func (b *fakeBus) Publish(event model.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.published = append(b.published, event)
	for _, subscriber := range b.subscribers {
		subscriber <- event // large enough for any test
	}
}

func (b *fakeBus) Subscribe(ctx context.Context) <-chan model.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	channel := make(chan model.Event, 1000)
	b.subscribers = append(b.subscribers, channel)
	context.AfterFunc(ctx, func() { b.drop(channel) })
	return channel
}

// drop closes one subscription, or all of them when channel is nil.
func (b *fakeBus) drop(channel chan model.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.subscribers = slices.DeleteFunc(b.subscribers, func(subscriber chan model.Event) bool {
		if channel != nil && subscriber != channel {
			return false
		}
		close(subscriber)
		return true
	})
}

func (b *fakeBus) events(kind model.EventType) []model.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(b.published), func(event model.Event) bool { return event.Type != kind })
}

// harness is a Queue with everything around it faked.
type harness struct {
	*Queue
	store    *fakeStore
	settings *fakeSettings
	bus      *fakeBus
	enricher *enrichtest.Enricher
	log      *bytes.Buffer
}

func newHarness(t *testing.T, devices ...model.Device) *harness {
	t.Helper()
	h := &harness{
		store: &fakeStore{devices: devices, states: map[string]model.Enrichment{}, failures: map[string]error{}},
		settings: &fakeSettings{value: model.AISettings{
			Enabled: true, CLI: "claude", Model: "haiku", DailyLimit: 5, Send: model.AISend{Names: true, Services: true},
		}},
		bus:      &fakeBus{},
		enricher: &enrichtest.Enricher{},
		log:      &bytes.Buffer{},
	}
	queue, err := New(Options{
		Store: h.store, Settings: h.settings, Enricher: h.enricher, Events: h.bus, Username: testUser, Log: h.log,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.Queue = queue
	return h
}

// scanEnds publishes the end of a sweep.
func (h *harness) scanEnds() {
	h.bus.Publish(model.Event{
		Type: model.EventScanProgress, Scan: &model.ScanRun{Tier: model.TierSweep, Status: model.ScanOK},
	})
}

func (h *harness) status(t *testing.T) model.AIStatus {
	t.Helper()
	status, err := h.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return status
}

// newDevice is a device that waits for enrichment.
func newDevice(id string) model.Device {
	return model.Device{ID: id, MAC: "00:00:5e:00:53:01", EvidenceHash: "hash-" + id, Facts: []model.Fact{
		fact(model.FieldVendor, "Vendor "+id, model.SourceMACPrefix, model.LevelDerived),
	}}
}

func fact(field model.Field, value, source string, level model.Level) model.Fact {
	return model.Fact{Field: field, Value: value, Source: source, Level: level}
}
