package schedule

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	// progressEvery is the shortest time between two progress events of one
	// step, so that a sweep does not outrun slow subscribers.
	progressEvery = 200 * time.Millisecond

	runIDLayout   = "20060102-150405"
	runIDSuffix   = 6
	maxErrorRunes = 300

	interruptedText = "interrupted before it finished"
)

// activeRun is a run on its way. Scheduler.mu guards it.
type activeRun struct {
	run       model.ScanRun
	began     time.Time // with its monotonic reading, to measure the duration
	published time.Time
	ended     bool // the TierRunner has returned
}

// snapshot returns the run with the time it has taken so far.
func (a *activeRun) snapshot() model.ScanRun {
	run := a.run
	run.DurationMS = time.Since(a.began).Milliseconds()
	return run
}

// ScanNow implements model.Scheduler. The run outlives ctx and ends with Run.
// It does not move the next scheduled run. A tier that is not scheduled is
// ErrInvalid.
func (s *Scheduler) ScanNow(ctx context.Context, tier model.Tier) (model.ScanRun, error) {
	if err := ctx.Err(); err != nil {
		return model.ScanRun{}, err
	}
	if _, known := s.tiers[tier]; !known {
		return model.ScanRun{}, fmt.Errorf("%w: the tier %q cannot be started", model.ErrInvalid, tier)
	}
	return s.start(tier, model.TriggerManual)
}

// start stores and publishes a new run and lets it work in the background.
func (s *Scheduler) start(tier model.Tier, trigger model.ScanTrigger) (model.ScanRun, error) {
	life, active, err := s.reserve(tier, trigger)
	if err != nil {
		return model.ScanRun{}, err
	}
	run := active.run // only the goroutine below changes it from here on
	if err := s.store.SaveScanRun(life, run); err != nil {
		s.release(tier)
		return model.ScanRun{}, fmt.Errorf("storing the run: %w", err)
	}
	s.mu.Lock()
	s.publish(active)
	s.mu.Unlock()
	go func() {
		defer s.runs.Done()
		s.finish(life, active, s.work(life, active))
	}()
	return run, nil
}

// reserve marks a tier as running and counts the run in s.runs.
func (s *Scheduler) reserve(tier model.Tier, trigger model.ScanTrigger) (context.Context, *activeRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.life == nil || s.life.Err() != nil {
		return nil, nil, ErrNotRunning
	}
	state := s.tiers[tier]
	if state.active != nil {
		return nil, nil, model.ErrBusy
	}
	began := time.Now()
	now := began.Round(0)
	state.active = &activeRun{began: began, run: model.ScanRun{
		ID: NewRunID(now), Tier: tier, Trigger: trigger, Status: model.ScanRunning, StartedAt: now,
	}}
	if trigger == model.TriggerSchedule {
		state.next = s.table.after(tier, now)
	}
	s.runs.Add(1)
	return s.life, state.active, nil
}

// NewRunID returns the ID of a scan run that starts at a time. It sorts by time
// and is safe as a file name.
func NewRunID(at time.Time) string {
	return at.UTC().Format(runIDLayout) + "-" + strings.ToLower(rand.Text()[:runIDSuffix])
}

// release gives up a run that could not be stored.
func (s *Scheduler) release(tier model.Tier) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tiers[tier].active = nil
	s.signal()
	s.runs.Done()
}

// free marks a tier as no longer running. A scheduled run that came due in the
// meantime is skipped, rather than started right after this one. It needs s.mu.
func (s *Scheduler) free(tier model.Tier) {
	state, now := s.tiers[tier], wallNow()
	state.active = nil
	if !state.next.IsZero() && !state.next.After(now) {
		state.next = s.table.after(tier, now)
	}
	s.signal()
}

// work runs the tier on the approved subnets. Without any, the tier still runs
// and has nothing to probe.
func (s *Scheduler) work(ctx context.Context, active *activeRun) error {
	subnets, err := s.Subnets(ctx)
	if err != nil {
		return err
	}
	request := model.ScanRequest{RunID: active.run.ID, Tier: active.run.Tier, Subnets: s.approved(subnets)}
	return s.runner.RunTier(ctx, request, func(progress model.ScanProgress) { s.advance(active, progress) })
}

// advance records progress, and publishes it when a step begins or the last
// event is a while ago.
func (s *Scheduler) advance(active *activeRun, progress model.ScanProgress) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if active.ended {
		return
	}
	sameStep := progress.Step == active.run.Progress.Step
	active.run.Progress = progress
	if !sameStep || time.Since(active.published) >= progressEvery {
		s.publish(active)
	}
}

// finish stores the outcome of a run, also while the Scheduler is stopping, and
// then publishes it. The TierRunner has stored what it found by now, which is
// what the enrichment queue waits for.
func (s *Scheduler) finish(life context.Context, active *activeRun, failure error) {
	s.mu.Lock()
	active.ended = true
	run := closeRun(active.snapshot(), failure, life.Err() != nil)
	s.mu.Unlock()
	if err := s.store.SaveScanRun(context.WithoutCancel(life), run); err != nil {
		s.logf("storing the outcome of the %s: %v", run.Tier, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.free(run.Tier)
	s.publishRun(run)
}

func closeRun(run model.ScanRun, failure error, stopping bool) model.ScanRun {
	run.FinishedAt = wallNow()
	switch {
	case failure == nil:
		run.Status = model.ScanOK
	case stopping:
		run.Status, run.Error = model.ScanCancelled, interruptedText
	default:
		run.Status, run.Error = model.ScanFailed, truncate(failure.Error())
	}
	return run
}

func truncate(text string) string {
	if runes := []rune(text); len(runes) > maxErrorRunes {
		return string(runes[:maxErrorRunes]) + "…"
	}
	return text
}

// publish needs s.mu.
func (s *Scheduler) publish(active *activeRun) {
	active.published = time.Now()
	s.publishRun(active.snapshot())
}

// publishRun takes a copy, since an event is read-only once published.
func (s *Scheduler) publishRun(run model.ScanRun) {
	s.events.Publish(model.Event{Type: model.EventScanProgress, At: wallNow(), Scan: &run})
}
