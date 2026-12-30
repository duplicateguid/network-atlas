package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/events"
	"udit.ca/network-atlas/internal/model"
)

// fixture is the part of the API fixture that the read routes answer with.
type fixture struct {
	Devices    model.DevicesResponse    `json:"devices"`
	Device     model.DeviceResponse     `json:"device"`
	Changes    model.ChangesResponse    `json:"changes"`
	Scans      model.ScansResponse      `json:"scans"`
	Collectors model.CollectorsResponse `json:"collectors"`
}

func fixtureData(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "model", "testdata", "api-fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func loadFixture(t *testing.T) fixture {
	t.Helper()
	var result fixture
	if err := json.Unmarshal(fixtureData(t), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

// fakeStore answers from memory. A method named in failures returns that
// error. The methods that write are in fake_edit_test.go,
// or not implemented.
type fakeStore struct {
	model.Store
	devices    []model.Device
	evidence   []model.Evidence
	history    []model.Change
	changes    []model.Change
	sightings  []model.Sighting
	runs       []model.ScanRun
	collectors []model.CollectorState
	host       model.Host
	stats      model.StorageStats
	failures   map[string]error
	heard      []model.SightingFilter
	edits      []model.DeviceEdit
	onWrite    func()
}

func (s *fakeStore) Devices(context.Context) ([]model.Device, error) {
	return slices.Clone(s.devices), s.failures["Devices"]
}

func (s *fakeStore) Device(ctx context.Context, id string) (model.Device, error) {
	index := slices.IndexFunc(s.devices, func(device model.Device) bool { return device.ID == id })
	if index < 0 {
		return model.Device{}, model.ErrNotFound
	}
	return s.devices[index], errors.Join(ctx.Err(), s.failures["Device"])
}

func (s *fakeStore) Evidence(context.Context, string) ([]model.Evidence, error) {
	return s.evidence, s.failures["Evidence"]
}

func (s *fakeStore) Host(context.Context) (model.Host, error) { return s.host, s.failures["Host"] }

// within reports whether a change is one that the times and kinds of a filter
// select.
func within(change model.Change, filter model.ChangeFilter) bool {
	return !change.At.Before(filter.Since) && (filter.Until.IsZero() || !change.At.After(filter.Until)) &&
		(len(filter.Kinds) == 0 || slices.Contains(filter.Kinds, change.Kind))
}

func (s *fakeStore) Changes(ctx context.Context, filter model.ChangeFilter) ([]model.Change, error) {
	if filter.DeviceID != "" {
		history := slices.DeleteFunc(slices.Clone(s.history), func(change model.Change) bool { return !within(change, filter) })
		return limited(history, filter.Limit), errors.Join(ctx.Err(), s.failures["History"])
	}
	var result []model.Change
	for _, change := range s.changes {
		if !change.At.Before(filter.Since) && slices.Contains(filter.Kinds, change.Kind) {
			result = append(result, change)
		}
	}
	return result, s.failures["Changes"]
}

func (s *fakeStore) Sightings(_ context.Context, filter model.SightingFilter) ([]model.Sighting, error) {
	if filter.Tier == model.TierListen {
		s.heard = append(s.heard, filter)
	}
	var result []model.Sighting
	for _, sighting := range s.sightings {
		if (filter.DeviceID == "" || sighting.DeviceID == filter.DeviceID) &&
			(filter.Tier == "" || sighting.Tier == filter.Tier) && !sighting.At.Before(filter.Since) {
			result = append(result, sighting)
		}
	}
	slices.SortFunc(result, func(a, b model.Sighting) int { return a.At.Compare(b.At) })
	return result, s.failures["Sightings"]
}

func (s *fakeStore) ScanRuns(_ context.Context, filter model.ScanFilter) ([]model.ScanRun, error) {
	var result []model.ScanRun
	for _, run := range s.runs {
		if (filter.Tier == "" || run.Tier == filter.Tier) && !run.StartedAt.Before(filter.Since) {
			result = append(result, run)
		}
	}
	return limited(result, filter.Limit), s.failures["ScanRuns"]
}

// limited keeps the first of a list, all of it when the limit is zero.
func limited[T any](list []T, limit int) []T {
	if limit > 0 && len(list) > limit {
		return list[:limit]
	}
	return list
}

func (s *fakeStore) CollectorStates(context.Context) ([]model.CollectorState, error) {
	return s.collectors, s.failures["CollectorStates"]
}

func (s *fakeStore) Stats(context.Context) (model.StorageStats, error) {
	return s.stats, s.failures["Stats"]
}

type fakeScheduler struct {
	model.Scheduler
	scanned []model.Tier
	reloads int
	current *model.ScanRun
	tiers   []model.TierStatus
	subnets []model.Subnet
	failure map[string]error
}

func (s *fakeScheduler) Current() (model.ScanRun, bool) {
	if s.current == nil {
		return model.ScanRun{}, false
	}
	return *s.current, true
}

func (s *fakeScheduler) Tiers(context.Context) ([]model.TierStatus, error) {
	return s.tiers, s.failure["Tiers"]
}

func (s *fakeScheduler) Subnets(context.Context) ([]model.Subnet, error) {
	return s.subnets, s.failure["Subnets"]
}

func (s *fakeScheduler) ScanNow(_ context.Context, tier model.Tier) (model.ScanRun, error) {
	s.scanned = append(s.scanned, tier)
	return model.ScanRun{ID: "r1", Tier: tier, Status: model.ScanRunning}, s.failure["ScanNow"]
}

func (s *fakeScheduler) Reload(ctx context.Context) error {
	s.reloads++
	return errors.Join(ctx.Err(), s.failure["Reload"])
}

type fakeQueue struct {
	model.EnrichQueue
	runs    int
	asked   []string // the devices of RunDevice
	refusal error    // of RunNow and RunDevice
	status  model.AIStatus
	failure error
}

func (q *fakeQueue) Status(context.Context) (model.AIStatus, error) { return q.status, q.failure }

func (q *fakeQueue) RunNow(context.Context) error {
	q.runs++
	return q.refusal
}

func (q *fakeQueue) RunDevice(_ context.Context, id string) error {
	q.asked = append(q.asked, id)
	return q.refusal
}

type fakeCLI struct {
	model.AgentCLI
	info    model.CLIInfo
	list    model.ModelList
	check   model.CLICheck
	failure error
	// asked holds the arguments of each call of Models.
	asked []string
	// takes is how long Check and Models work.
	takes time.Duration
	// during runs while Check works.
	during func()
}

func (c *fakeCLI) Models(ctx context.Context, cli string, refresh bool) (model.ModelList, error) {
	c.asked = append(c.asked, fmt.Sprintf("%s %t", cli, refresh))
	if err := c.work(ctx); err != nil {
		return model.ModelList{}, err
	}
	return c.list, c.failure
}

func (c *fakeCLI) work(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(c.takes):
		return nil
	}
}

func (c *fakeCLI) Check(ctx context.Context) (model.CLICheck, error) {
	if c.during != nil {
		c.during()
	}
	if err := c.work(ctx); err != nil {
		return model.CLICheck{}, err
	}
	return c.check, c.failure
}

func (c *fakeCLI) Info(context.Context) model.CLIInfo { return c.info }

type fakes struct {
	store     *fakeStore
	scheduler *fakeScheduler
	queue     *fakeQueue
	cli       *fakeCLI
	settings  *fakeSettings
}

func (f fakes) backend() *Backend {
	return &Backend{Store: f.store, Scheduler: f.scheduler, Queue: f.queue, CLI: f.cli, Events: events.New(), Settings: f.settings, Remover: f.store}
}

// sightingsOf turns presence blocks back into one sweep sighting each.
func sightingsOf(id string, presence model.Presence) []model.Sighting {
	var result []model.Sighting
	for index, block := range presence.Blocks {
		if block == '1' {
			at := presence.Start.Add(time.Duration(index*presence.BlockHours)*time.Hour + time.Hour)
			result = append(result, model.Sighting{DeviceID: id, At: at, Tier: model.TierSweep, Source: model.SourceNmap, Reach: model.ReachAnswered})
		}
	}
	return result
}

// newFakes holds what the fixture was made from: its devices, the sightings
// behind their presence, and what the other parts report.
func newFakes(data fixture) fakes {
	info := *data.Devices.AI.CLI
	status := data.Scans.AI
	status.CLI = nil
	store := &fakeStore{
		evidence: data.Device.Evidence, history: data.Device.History, changes: data.Changes.Changes,
		runs: data.Scans.Runs, collectors: data.Collectors.Collectors,
		host: data.Devices.Network.Host, stats: data.Scans.Storage, failures: map[string]error{},
	}
	store.stats.RawCaptureBytes = 0
	for _, view := range data.Devices.Devices {
		store.devices = append(store.devices, view.Device)
		presence := view.Presence
		if view.ID == data.Device.Device.ID {
			presence = data.Device.Device.Presence
		}
		store.sightings = append(store.sightings, sightingsOf(view.ID, presence)...)
	}
	return fakes{
		store:     store,
		scheduler: &fakeScheduler{tiers: data.Scans.Tiers[1:], subnets: data.Scans.Subnets, failure: map[string]error{}},
		queue:     &fakeQueue{status: status},
		cli:       &fakeCLI{info: info},
		settings:  &fakeSettings{settings: model.Settings{AI: model.AISettings{Enabled: true}}},
	}
}
