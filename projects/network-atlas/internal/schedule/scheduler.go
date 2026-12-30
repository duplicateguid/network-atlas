package schedule

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// maxWait bounds how long the schedule goes without looking at the wall clock,
// which moves on while the machine is suspended and timers do not.
const maxWait = time.Minute

// ErrNotRunning is returned by ScanNow before Run is ready and after it ends.
var ErrNotRunning = errors.New("the scan schedule is not running")

var (
	errIncomplete = errors.New("schedule: a runner, subnets, settings, a store and an event bus are needed")
	errStarted    = errors.New("schedule: the scheduler was already started")
)

// scheduledTiers are the tiers that a Scheduler runs.
var scheduledTiers = []model.Tier{model.TierSweep, model.TierInventory}

// Store is the part of model.Store that a Scheduler uses.
type Store interface {
	SaveScanRun(ctx context.Context, run model.ScanRun) error
	ScanRuns(ctx context.Context, filter model.ScanFilter) ([]model.ScanRun, error)
}

// Settings is the part of model.SettingsStore that a Scheduler uses.
type Settings interface {
	Settings(ctx context.Context) (model.Settings, error)
}

// Options are the parts a Scheduler works with. All but Log are needed.
type Options struct {
	Runner   model.TierRunner
	Subnets  model.SubnetSource
	Settings Settings
	Store    Store
	Events   model.EventBus
	// Log receives what went wrong and which subnets wait for approval.
	Log io.Writer
}

// Scheduler implements model.Scheduler.
type Scheduler struct {
	runner   model.TierRunner
	source   model.SubnetSource
	settings Settings
	store    Store
	events   model.EventBus

	logMu sync.Mutex
	log   io.Writer

	// wake makes Run look at the schedule again.
	wake chan struct{}
	runs sync.WaitGroup

	// reloading keeps two reloads from applying their settings out of order.
	reloading sync.Mutex

	// mu guards the fields below. Events about a run are published under it, so
	// that they agree with Current and keep their order.
	mu      sync.Mutex
	started bool
	life    context.Context // what runs run under; nil unless Run is ready
	table   timetable
	tiers   map[model.Tier]*tierState
	skipped map[string]bool // unapproved subnets already logged
}

// tierState is the standing of one tier.
type tierState struct {
	next   time.Time // zero when only on request
	active *activeRun
}

var _ model.Scheduler = (*Scheduler)(nil)

// New returns a Scheduler. Subnets and Tiers work at once; Run starts the
// schedule and lets ScanNow work.
func New(options Options) (*Scheduler, error) {
	if options.Runner == nil || options.Subnets == nil || options.Settings == nil ||
		options.Store == nil || options.Events == nil {
		return nil, errIncomplete
	}
	if options.Log == nil {
		options.Log = io.Discard
	}
	tiers := make(map[model.Tier]*tierState, len(scheduledTiers))
	for _, tier := range scheduledTiers {
		tiers[tier] = &tierState{}
	}
	return &Scheduler{
		runner: options.Runner, source: options.Subnets, settings: options.Settings,
		store: options.Store, events: options.Events, log: options.Log,
		wake: make(chan struct{}, 1), tiers: tiers, skipped: make(map[string]bool),
	}, nil
}

// Run runs the tiers on schedule until ctx ends. It then cancels what is
// running and returns once the outcome is stored and published, so the Store
// can be closed. A tier that was due while the process was not running runs at
// once. A Scheduler runs once.
func (s *Scheduler) Run(ctx context.Context) error {
	if err := s.markStarted(); err != nil {
		return err
	}
	if err := s.prepare(ctx); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	defer s.stop()
	for {
		s.startDue()
		timer := time.NewTimer(s.untilNext())
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-s.wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (s *Scheduler) markStarted() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return errStarted
	}
	s.started = true
	return nil
}

// prepare reads the settings, closes the runs that an ended process left open
// and works out when each tier is due.
func (s *Scheduler) prepare(ctx context.Context) error {
	s.reloading.Lock()
	defer s.reloading.Unlock()
	table, err := s.readTimetable(ctx)
	if err != nil {
		return err
	}
	due := make(map[model.Tier]time.Time, len(scheduledTiers))
	for _, tier := range scheduledTiers {
		last, err := s.recover(ctx, tier)
		if err != nil {
			return fmt.Errorf("reading the earlier %s runs: %w", tier, err)
		}
		due[tier] = firstDue(table, tier, last, wallNow())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.table = table
	for tier, next := range due {
		s.tiers[tier].next = next
	}
	s.life = ctx
	return nil
}

// firstDue returns when a tier is due after a start, given when it last ran. A
// tier that never ran is due now.
func firstDue(table timetable, tier model.Tier, last, now time.Time) time.Time {
	next := table.after(tier, now)
	switch {
	case next.IsZero():
		return next
	case last.IsZero():
		return now
	default:
		return earlier(next, table.after(tier, last.In(now.Location())))
	}
}

func (s *Scheduler) stop() {
	s.mu.Lock()
	s.life = nil
	s.mu.Unlock()
	s.runs.Wait()
}

// startDue starts each tier whose time has come. A tier that is still running
// is left alone; finish moves its next run on.
func (s *Scheduler) startDue() {
	for _, tier := range scheduledTiers {
		if !s.isDue(tier) {
			continue
		}
		_, err := s.start(tier, model.TriggerSchedule)
		if err != nil && !errors.Is(err, model.ErrBusy) && !errors.Is(err, ErrNotRunning) {
			s.logf("starting the %s: %v", tier, err)
		}
	}
}

func (s *Scheduler) isDue(tier model.Tier) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, now := s.tiers[tier], wallNow()
	// When the clock was set back, the next run comes no later than one that
	// was planned now.
	state.next = earlier(state.next, s.table.after(tier, now))
	return state.active == nil && !state.next.IsZero() && !state.next.After(now)
}

// untilNext returns how long Run can wait. A running tier wakes it by itself.
func (s *Scheduler) untilNext() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	wait, now := maxWait, wallNow()
	for _, state := range s.tiers {
		if state.active == nil && !state.next.IsZero() {
			wait = min(wait, state.next.Sub(now))
		}
	}
	return max(wait, 0)
}

// Reload implements model.Scheduler. A tier whose schedule changed is next due
// counting from now. When the settings cannot be read or are not valid, the
// earlier schedule stays. Approved subnets need no Reload, since each run reads
// them.
func (s *Scheduler) Reload(ctx context.Context) error {
	s.reloading.Lock()
	defer s.reloading.Unlock()
	table, err := s.readTimetable(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.life == nil {
		return nil // Run reads the settings when it starts
	}
	now := wallNow()
	for _, tier := range scheduledTiers {
		if next := table.after(tier, now); !next.Equal(s.table.after(tier, now)) {
			s.tiers[tier].next = next
		}
	}
	s.table = table
	s.signal()
	return nil
}

func (s *Scheduler) readTimetable(ctx context.Context) (timetable, error) {
	settings, err := s.settings.Settings(ctx)
	if err != nil {
		return timetable{}, fmt.Errorf("reading the schedule settings: %w", err)
	}
	return newTimetable(settings.Schedule)
}

func (s *Scheduler) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Scheduler) logf(format string, arguments ...any) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	_, _ = fmt.Fprintf(s.log, "Scan schedule: "+format+"\n", arguments...)
}
