package schedule

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func TestScanNow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.ScanNow(t.Context(), model.TierSweep); !errors.Is(err, ErrNotRunning) {
			t.Fatalf("before Run: %v", err)
		}
		defer h.followManual(t)()
		sweep := h.scanNow(t, t.Context(), model.TierSweep)
		if sweep.Status != model.ScanRunning || sweep.Trigger != model.TriggerManual || sweep.ID == "" || !sweep.StartedAt.Equal(time.Now()) {
			t.Fatalf("unexpected run: %+v", sweep)
		}
		if _, err := h.ScanNow(t.Context(), model.TierSweep); !errors.Is(err, model.ErrBusy) {
			t.Fatalf("a second sweep: %v", err)
		}
	})
}

// A manual run goes on after its request ends, and the latest to start is the
// current one.
func TestScanNowIsTheCurrentRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		defer h.followManual(t)()
		request, cancel := context.WithCancel(t.Context())
		sweep := h.scanNow(t, request, model.TierSweep)
		cancel() // the run goes on
		pass(time.Second)
		inventory := h.scanNow(t, t.Context(), model.TierInventory) // another tier
		if current, running := h.Current(); !running || current.ID != inventory.ID {
			t.Fatalf("current = %+v, %v", current, running)
		}
		pass(59 * time.Second)
		if current, _ := h.Current(); current.ID != inventory.ID || current.DurationMS != 59_000 {
			t.Fatalf("current = %+v", current)
		}
		if status := h.status(t, model.TierSweep); status.Running || !status.LastAt.Equal(sweep.StartedAt) || status.LastDurationMS != 60_000 {
			t.Fatalf("status = %+v", status)
		}
		pass(time.Second)
		if current, running := h.Current(); running {
			t.Fatalf("still running: %+v", current)
		}
	})
}

func TestScanNowLeavesTheSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		defer h.followManual(t)()
		h.scanNow(t, t.Context(), model.TierSweep)
		pass(time.Second)
		h.scanNow(t, t.Context(), model.TierInventory)
		pass(interval - 5*time.Minute - 2*time.Second)
		h.expectRuns(t, model.TierSweep, 2)
		pass(time.Second)
		h.expectRuns(t, model.TierSweep, 3)
	})
}

// followManual follows the schedule until five minutes after its first sweep,
// after which each run lasts a minute.
func (h *harness) followManual(t *testing.T) func() {
	t.Helper()
	stop := h.follow(t)
	h.runner.work = takes(time.Minute)
	pass(5 * time.Minute)
	return stop
}

func (h *harness) scanNow(t *testing.T, ctx context.Context, tier model.Tier) model.ScanRun {
	t.Helper()
	run, err := h.ScanNow(ctx, tier)
	if err != nil {
		t.Fatalf("scanning %s now: %v", tier, err)
	}
	return run
}

func TestScanNowRefuses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		defer h.follow(t)()
		for _, tier := range []model.Tier{model.TierListen, "other"} {
			if _, err := h.ScanNow(t.Context(), tier); !errors.Is(err, model.ErrInvalid) {
				t.Errorf("%s: %v", tier, err)
			}
		}
		ended, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := h.ScanNow(ended, model.TierSweep); !errors.Is(err, context.Canceled) {
			t.Errorf("ended context: %v", err)
		}
		h.store.fail(errTest, nil)
		if _, err := h.ScanNow(t.Context(), model.TierSweep); !errors.Is(err, errTest) {
			t.Errorf("store failure: %v", err)
		}
		h.store.fail(nil, nil)
		if _, err := h.ScanNow(t.Context(), model.TierSweep); err != nil {
			t.Errorf("after a store failure: %v", err)
		}
	})
}

func TestScheduledRunThatCannotBeStoredIsTriedAtTheNextInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.store.fail(errTest, nil)
		defer h.follow(t)()
		h.expectRuns(t, model.TierSweep, 0)
		if got := strings.Count(h.log.String(), errTest.Error()); got != 1 {
			t.Fatalf("logged %d failures: %s", got, h.log)
		}
		h.store.fail(nil, nil)
		pass(interval)
		h.expectRuns(t, model.TierSweep, 1)
	})
}

func TestProgressIsPublished(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		var late func(model.ScanProgress)
		h.runner.work = func(_ context.Context, _ model.ScanRequest, progress func(model.ScanProgress)) error {
			late = progress
			progress(model.ScanProgress{Step: 1, Steps: 2, Total: 9})
			for done := 1; done <= 4; done++ {
				time.Sleep(progressEvery / 2)
				progress(model.ScanProgress{Step: 1, Steps: 2, Done: done, Total: 9})
			}
			progress(model.ScanProgress{Step: 2, Steps: 2, Done: 5, Total: 9})
			progress(model.ScanProgress{Step: 2, Steps: 2, Done: 9, Total: 9, Answered: 3})
			return nil
		}
		defer h.follow(t)()
		pass(time.Second)
		late(model.ScanProgress{Step: 3})

		var done []int
		events := h.bus.published()
		for _, run := range events {
			done = append(done, run.Progress.Done)
		}
		// The start, each step, every second update, and the end.
		if !slices.Equal(done, []int{0, 0, 2, 4, 5, 9}) {
			t.Fatalf("published progress %v", done)
		}
		last := events[len(events)-1]
		if last.Status != model.ScanOK || last.Progress.Answered != 3 || last.DurationMS != 400 || last.FinishedAt.IsZero() {
			t.Fatalf("unexpected end: %+v", last)
		}
		expectRunning(t, events[:len(events)-1], last.ID)
	})
}

// expectRunning checks that every event is of the run while it was under way.
func expectRunning(t *testing.T, events []model.ScanRun, id string) {
	t.Helper()
	for _, run := range events {
		if run.Status != model.ScanRunning || run.ID != id {
			t.Fatalf("unexpected event: %+v", run)
		}
	}
}

// The enrichment queue starts from the final event, so by then the runner must
// have returned and the outcome must be stored.
func TestFinalEventComesLast(t *testing.T) {
	for name, test := range map[string]struct {
		want    model.ScanStatus
		failure error
	}{
		"ok":        {want: model.ScanOK},
		"failed":    {want: model.ScanFailed, failure: errTest},
		"cancelled": {want: model.ScanCancelled, failure: context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { checkFinalEvent(t, test.want, test.failure) })
		})
	}
}

// checkFinalEvent follows one run whose runner spends a while merging what it
// found, which for a cancelled run is after the Scheduler was told to stop.
func checkFinalEvent(t *testing.T, want model.ScanStatus, failure error) {
	h := newHarness(t)
	merged := false
	h.runner.work = func(ctx context.Context, _ model.ScanRequest, _ func(model.ScanProgress)) error {
		if want == model.ScanCancelled {
			<-ctx.Done()
		}
		time.Sleep(time.Second)
		merged = true
		return failure
	}
	final := 0
	h.bus.notify = func(run model.ScanRun) {
		if run.Status == model.ScanRunning {
			return
		}
		final++
		// t.Context is still live while Run stops.
		stored, _ := h.store.ScanRuns(t.Context(), model.ScanFilter{Tier: run.Tier, Limit: 1})
		if !merged || run.Status != want || stored[0].Status != want {
			t.Errorf("unexpected end: merged %v, published %+v, stored %+v", merged, run, stored[0])
		}
	}
	stop := h.follow(t)
	if want != model.ScanCancelled {
		pass(time.Second)
	}
	stop()
	if final != 1 {
		t.Fatalf("%d final events", final)
	}
}

func TestFailedRuns(t *testing.T) {
	long := errors.New(strings.Repeat("é", maxErrorRunes+1))
	for name, test := range map[string]struct {
		breakIt func(*harness)
		want    string
	}{
		"runner":     {func(h *harness) { h.runner.work = failWith(errTest) }, errTest.Error()},
		"long error": {func(h *harness) { h.runner.work = failWith(long) }, strings.Repeat("é", maxErrorRunes) + "…"},
		"subnets":    {func(h *harness) { h.subnets.err = errTest }, "listing the connected subnets: test failure"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				test.breakIt(h)
				defer h.follow(t)()
				events := h.bus.published()
				last := events[len(events)-1]
				if last.Status != model.ScanFailed || last.Error != test.want {
					t.Fatalf("unexpected end: %+v", last)
				}
			})
		})
	}
}

func failWith(err error) func(context.Context, model.ScanRequest, func(model.ScanProgress)) error {
	return func(context.Context, model.ScanRequest, func(model.ScanProgress)) error { return err }
}

func TestOutcomeThatCannotBeStoredIsStillPublished(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.runner.work = func(context.Context, model.ScanRequest, func(model.ScanProgress)) error {
			h.store.fail(errTest, nil)
			return nil
		}
		defer h.follow(t)()
		events := h.bus.published()
		if last := events[len(events)-1]; last.Status != model.ScanOK {
			t.Fatalf("unexpected end: %+v", last)
		}
		if !strings.Contains(h.log.String(), errTest.Error()) {
			t.Fatalf("log: %s", h.log)
		}
	})
}
