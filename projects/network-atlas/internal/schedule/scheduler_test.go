package schedule

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// These tests run in a synctest bubble: its clock is fake, and time.Sleep moves
// it on without waiting.

const interval = 15 * time.Minute

func TestNewNeedsItsParts(t *testing.T) {
	if _, err := New(Options{}); !errors.Is(err, errIncomplete) {
		t.Fatalf("got %v", err)
	}
	h := newHarness(t)
	if _, err := New(Options{Runner: h.runner, Subnets: h.subnets, Settings: h.settings, Store: h.store, Events: h.bus}); err != nil {
		t.Fatalf("without a log: %v", err)
	}
}

func TestSweepsOnAnInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		defer h.follow(t)()
		h.expectRuns(t, model.TierSweep, 1) // the first one runs at once
		pass(interval - time.Second)
		h.expectRuns(t, model.TierSweep, 1)
		pass(time.Second)
		h.expectRuns(t, model.TierSweep, 2)
		pass(4 * interval)
		h.expectRuns(t, model.TierSweep, 6)
		h.expectRuns(t, model.TierInventory, 0)
		if next := h.status(t, model.TierInventory).NextAt; !next.IsZero() {
			t.Fatalf("an inventory on request is next at %s", next)
		}
	})
}

func TestInventoryRunsDaily(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.settings.value = model.ScheduleSettings{InventoryAt: time.Now().Add(2 * time.Hour).Format("15:04")}
		start := time.Now()
		h.store.runs = []model.ScanRun{{ID: "a", Tier: model.TierInventory, Status: model.ScanOK, StartedAt: start.Add(-22 * time.Hour).UTC()}}
		defer h.follow(t)()
		h.expectRuns(t, model.TierInventory, 0)
		if next := h.status(t, model.TierInventory).NextAt; !next.Equal(start.Add(2 * time.Hour)) {
			t.Fatalf("next at %s", next)
		}
		pass(2 * time.Hour)
		h.expectRuns(t, model.TierInventory, 1)
		pass(24 * time.Hour)
		h.expectRuns(t, model.TierInventory, 2)
		h.expectRuns(t, model.TierSweep, 0)
	})
}

func TestStartTakesEarlierRunsIntoAccount(t *testing.T) {
	const ago = 10 * time.Minute
	for name, test := range map[string]struct {
		run  model.ScanRun
		want time.Duration // until the first sweep
	}{
		"recent":      {model.ScanRun{Status: model.ScanOK}, interval - ago},
		"failed":      {model.ScanRun{Status: model.ScanFailed}, interval - ago},
		"interrupted": {model.ScanRun{Status: model.ScanRunning}, interval - ago},
		"cancelled":   {model.ScanRun{Status: model.ScanCancelled}, 0},
		"imported":    {model.ScanRun{Status: model.ScanOK, Trigger: model.TriggerImport}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				test.run.ID, test.run.Tier, test.run.StartedAt = "earlier", model.TierSweep, time.Now().Add(-ago)
				h.store.runs = []model.ScanRun{test.run}
				defer h.follow(t)()
				if test.want > 0 {
					pass(test.want - time.Second)
					h.expectRuns(t, model.TierSweep, 0)
					pass(time.Second)
				}
				h.expectRuns(t, model.TierSweep, 1)
			})
		})
	}
}

func TestStartClosesInterruptedRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.store.runs = []model.ScanRun{{ID: "open", Tier: model.TierInventory, Status: model.ScanRunning, StartedAt: time.Now()}}
		h.follow(t)()
		runs, _ := h.store.ScanRuns(t.Context(), model.ScanFilter{Tier: model.TierInventory, Limit: 1})
		if runs[0].Status != model.ScanFailed || runs[0].Error != interruptedText || runs[0].FinishedAt.IsZero() {
			t.Fatalf("unexpected run: %+v", runs[0])
		}
	})
}

// A run whose outcome could not be stored is closed at the next start, however
// many runs came after it.
func TestStartClosesAnOldOpenRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		for index := range recentRuns + 1 {
			h.store.runs = append(h.store.runs, model.ScanRun{
				ID: strconv.Itoa(index), Tier: model.TierSweep, Status: model.ScanOK,
				StartedAt: time.Now().Add(-time.Duration(index) * time.Minute),
			})
		}
		h.store.runs = append(h.store.runs, model.ScanRun{
			ID: "open", Tier: model.TierSweep, Status: model.ScanRunning, StartedAt: time.Now().Add(-time.Hour),
		})
		h.follow(t)()
		runs, _ := h.store.ScanRuns(t.Context(), model.ScanFilter{Tier: model.TierSweep})
		if last := runs[len(runs)-1]; last.ID != "open" || last.Status != model.ScanFailed {
			t.Fatalf("unexpected run: %+v", last)
		}
	})
}

func TestRunReportsWhatKeepsItFromStarting(t *testing.T) {
	for name, breakIt := range map[string]func(*harness){
		"settings":         func(h *harness) { h.settings.err = errTest },
		"earlier runs":     func(h *harness) { h.store.readErr = errTest },
		"interrupted runs": func(h *harness) { h.store.saveErr = errTest },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.store.runs = []model.ScanRun{{ID: "open", Tier: model.TierSweep, Status: model.ScanRunning}}
			breakIt(h)
			if err := h.Run(t.Context()); !errors.Is(err, errTest) {
				t.Fatalf("Run = %v", err)
			}
			if err := h.Run(t.Context()); !errors.Is(err, errStarted) {
				t.Fatalf("second Run = %v", err)
			}
		})
	}
	h := newHarness(t)
	h.settings.err = errTest
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := h.Run(ctx); err != nil {
		t.Fatalf("Run after its context ended = %v", err)
	}
}

func TestLongRunIsNotFollowedAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.runner.work = takes(interval + 5*time.Minute)
		defer h.follow(t)()
		pass(interval + 5*time.Minute)
		h.expectRuns(t, model.TierSweep, 1)
		pass(interval - time.Second)
		h.expectRuns(t, model.TierSweep, 1)
		pass(time.Second)
		h.expectRuns(t, model.TierSweep, 2)
	})
}

func TestReload(t *testing.T) {
	for name, test := range map[string]struct {
		change model.ScheduleSettings
		want   time.Duration // from the reload to the next sweep; zero: none
	}{
		"unchanged": {model.ScheduleSettings{SweepIntervalMinutes: 15}, interval - time.Minute},
		"shorter":   {model.ScheduleSettings{SweepIntervalMinutes: 5}, 5 * time.Minute},
		"longer":    {model.ScheduleSettings{SweepIntervalMinutes: 60}, time.Hour},
		"off":       {model.ScheduleSettings{}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				defer h.follow(t)()
				pass(time.Minute)
				h.settings.set(func(s *fakeSettings) { s.value = test.change })
				if err := h.Reload(t.Context()); err != nil {
					t.Fatal(err)
				}
				if test.want == 0 {
					pass(48 * time.Hour)
					h.expectRuns(t, model.TierSweep, 1)
					return
				}
				pass(test.want - time.Second)
				h.expectRuns(t, model.TierSweep, 1)
				pass(time.Second)
				h.expectRuns(t, model.TierSweep, 2)
			})
		})
	}
}

func TestReloadKeepsTheScheduleOnAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		if err := h.Reload(t.Context()); err != nil {
			t.Fatalf("Reload before Run = %v", err)
		}
		defer h.follow(t)()
		h.settings.set(func(s *fakeSettings) { s.err = errTest })
		if err := h.Reload(t.Context()); !errors.Is(err, errTest) {
			t.Fatalf("Reload = %v", err)
		}
		h.settings.set(func(s *fakeSettings) { s.err, s.value.SweepIntervalMinutes = nil, -5 })
		if err := h.Reload(t.Context()); !errors.Is(err, model.ErrInvalid) {
			t.Fatalf("Reload = %v", err)
		}
		pass(interval)
		h.expectRuns(t, model.TierSweep, 2)
	})
}

func TestStopCancelsAndWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.runner.work = takes(time.Hour)
		stop := h.follow(t)
		if _, err := h.ScanNow(t.Context(), model.TierInventory); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		stop()
		// Run has returned, so both outcomes are stored and published.
		h.expectCancelled(t)
		if _, err := h.ScanNow(t.Context(), model.TierSweep); !errors.Is(err, ErrNotRunning) {
			t.Errorf("ScanNow after Run = %v", err)
		}
	})
}

// expectCancelled checks that the latest run of each tier was stored and
// published as cancelled.
func (h *harness) expectCancelled(t *testing.T) {
	t.Helper()
	for _, tier := range scheduledTiers {
		runs, _ := h.store.ScanRuns(t.Context(), model.ScanFilter{Tier: tier, Limit: 1})
		if runs[0].Status != model.ScanCancelled || runs[0].FinishedAt.IsZero() {
			t.Errorf("unexpected run: %+v", runs[0])
		}
	}
	ended := 0
	for _, run := range h.bus.published() {
		if run.Status == model.ScanCancelled {
			ended++
		}
	}
	if ended != 2 {
		t.Errorf("%d cancelled runs published, want 2", ended)
	}
}
