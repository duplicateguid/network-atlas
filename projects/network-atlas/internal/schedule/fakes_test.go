package schedule

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	homeSubnet  = "192.168.50.0/24"
	guestSubnet = "192.168.60.0/24"
)

var errTest = errors.New("test failure")

// fakeRunner is a model.TierRunner that keeps its requests.
type fakeRunner struct {
	mu       sync.Mutex
	requests []model.ScanRequest
	// work replaces a run that succeeds at once.
	work func(context.Context, model.ScanRequest, func(model.ScanProgress)) error
}

func (r *fakeRunner) RunTier(ctx context.Context, request model.ScanRequest, progress func(model.ScanProgress)) error {
	r.mu.Lock()
	r.requests = append(r.requests, request)
	work := r.work
	r.mu.Unlock()
	if work == nil {
		return nil
	}
	return work(ctx, request, progress)
}

// takes makes each run last a while.
func takes(duration time.Duration) func(context.Context, model.ScanRequest, func(model.ScanProgress)) error {
	return func(ctx context.Context, _ model.ScanRequest, _ func(model.ScanProgress)) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(duration):
			return nil
		}
	}
}

func (r *fakeRunner) ran(tier model.Tier) []model.ScanRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(r.requests), func(request model.ScanRequest) bool { return request.Tier != tier })
}

type fakeSubnets struct {
	subnets []model.Subnet
	err     error
}

func (s *fakeSubnets) ConnectedSubnets(context.Context) ([]model.Subnet, error) {
	return s.subnets, s.err
}

type fakeSettings struct {
	mu    sync.Mutex
	value model.ScheduleSettings
	err   error
}

func (s *fakeSettings) Settings(context.Context) (model.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return model.Settings{Schedule: s.value}, s.err
}

func (s *fakeSettings) set(edit func(*fakeSettings)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edit(s)
}

// fakeStore keeps the scan runs in memory.
type fakeStore struct {
	mu               sync.Mutex
	runs             []model.ScanRun
	saveErr, readErr error
}

func (s *fakeStore) SaveScanRun(ctx context.Context, run model.ScanRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.saveErr != nil {
		return s.saveErr
	}
	s.runs = slices.DeleteFunc(s.runs, func(old model.ScanRun) bool { return old.ID == run.ID })
	s.runs = append(s.runs, run)
	slices.SortStableFunc(s.runs, func(a, b model.ScanRun) int { return b.StartedAt.Compare(a.StartedAt) })
	return nil
}

func (s *fakeStore) ScanRuns(_ context.Context, filter model.ScanFilter) ([]model.ScanRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []model.ScanRun{}
	for _, run := range s.runs {
		if run.Tier == filter.Tier && (filter.Limit == 0 || len(result) < filter.Limit) {
			result = append(result, run)
		}
	}
	return result, s.readErr
}

func (s *fakeStore) fail(save, read error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveErr, s.readErr = save, read
}

// fakeBus is a model.EventBus that keeps what was published.
type fakeBus struct {
	mu     sync.Mutex
	scans  []model.ScanRun
	notify func(model.ScanRun)
}

func (b *fakeBus) Publish(event model.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if event.Type != model.EventScanProgress || event.At.IsZero() {
		panic("unexpected event")
	}
	b.scans = append(b.scans, *event.Scan)
	if b.notify != nil {
		b.notify(*event.Scan)
	}
}

func (b *fakeBus) Subscribe(context.Context) <-chan model.Event { return nil }

func (b *fakeBus) published() []model.ScanRun {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.scans)
}

// harness is a Scheduler with everything around it faked. Its sweep runs every
// 15 minutes and its inventory only on request.
type harness struct {
	*Scheduler
	runner   *fakeRunner
	subnets  *fakeSubnets
	settings *fakeSettings
	store    *fakeStore
	bus      *fakeBus
	log      *bytes.Buffer
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		runner: &fakeRunner{},
		subnets: &fakeSubnets{subnets: []model.Subnet{
			{CIDR: homeSubnet, Interface: "eth0", Gateway: "192.168.50.1"},
			{CIDR: guestSubnet, Interface: "wlan0"},
		}},
		settings: &fakeSettings{value: model.ScheduleSettings{SweepIntervalMinutes: 15, ApprovedSubnets: []string{homeSubnet}}},
		store:    &fakeStore{},
		bus:      &fakeBus{},
		log:      &bytes.Buffer{},
	}
	scheduler, err := New(Options{
		Runner: h.runner, Subnets: h.subnets, Settings: h.settings, Store: h.store, Events: h.bus, Log: h.log,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.Scheduler = scheduler
	return h
}

// follow runs the schedule in the background and returns how to stop it.
func (h *harness) follow(t *testing.T) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	synctest.Wait()
	return func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run = %v", err)
		}
	}
}

// pass moves the fake clock on.
func pass(duration time.Duration) {
	time.Sleep(duration)
	synctest.Wait()
}

func (h *harness) expectRuns(t *testing.T, tier model.Tier, want int) {
	t.Helper()
	if got := len(h.runner.ran(tier)); got != want {
		t.Fatalf("%s ran %d times, want %d", tier, got, want)
	}
}

func (h *harness) status(t *testing.T, tier model.Tier) model.TierStatus {
	t.Helper()
	statuses, err := h.Tiers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(statuses, func(status model.TierStatus) bool { return status.Tier == tier })
	return statuses[index]
}
