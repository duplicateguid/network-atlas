package store

import (
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func TestScanRuns(t *testing.T) {
	s := openTest(t)
	wantError(t, s.SaveScanRun(t.Context(), model.ScanRun{}), model.ErrInvalid)
	inventory := model.ScanRun{ID: "i", Tier: model.TierInventory, Status: model.ScanOK, StartedAt: testNow.Add(-2 * time.Hour)}
	first := model.ScanRun{ID: "a", Tier: model.TierSweep, Status: model.ScanFailed, StartedAt: testNow.Add(-time.Hour), Error: "no route"}
	second := model.ScanRun{ID: "b", Tier: model.TierSweep, Trigger: model.TriggerManual, Status: model.ScanRunning, StartedAt: testNow}
	for _, run := range []model.ScanRun{second, inventory, first} {
		must(t, s.SaveScanRun(t.Context(), run))
	}
	second.Status, second.FinishedAt, second.DurationMS = model.ScanOK, testNow.Add(time.Second), 1000
	second.Progress = model.ScanProgress{Step: 2, Steps: 2, Done: 254, Total: 254, Target: routerIP, Answered: 9}
	must(t, s.SaveScanRun(t.Context(), second))
	for name, test := range map[string]struct {
		filter model.ScanFilter
		want   []model.ScanRun
	}{
		"all, newest first": {model.ScanFilter{}, []model.ScanRun{second, first, inventory}},
		"one tier":          {model.ScanFilter{Tier: model.TierInventory}, []model.ScanRun{inventory}},
		"since":             {model.ScanFilter{Since: first.StartedAt}, []model.ScanRun{second, first}},
		"limit":             {model.ScanFilter{Limit: 1}, []model.ScanRun{second}},
	} {
		t.Run(name, func(t *testing.T) {
			wantEqual(t, "runs", read(t, s.ScanRuns, test.filter), test.want)
		})
	}
}

func TestCollectorStates(t *testing.T) {
	s := openTest(t)
	code := 0
	nmap := model.CollectorState{
		Name: "nmap", Label: "Host sweep", Tier: model.TierSweep, Status: model.CollectorPaused, LastRunAt: testNow,
		DurationMS: 5, Summary: "backed off", ConsecutiveTimeouts: 3, RetryAfter: testNow.Add(time.Hour),
		SourceFile: "nmap.txt", ExitCode: &code,
	}
	avahi := model.CollectorState{Name: "avahi", Status: model.CollectorUnavailable}
	must(t, s.SaveCollectorStates(t.Context(), []model.CollectorState{nmap, avahi}))
	nmap.Status, nmap.ConsecutiveTimeouts, nmap.RetryAfter, nmap.ExitCode = model.CollectorOK, 0, time.Time{}, nil
	must(t, s.SaveCollectorStates(t.Context(), []model.CollectorState{nmap}))
	wantError(t, s.SaveCollectorStates(t.Context(), []model.CollectorState{{Name: "extra"}, {}}), model.ErrInvalid)
	got, err := s.CollectorStates(t.Context())
	must(t, err)
	wantEqual(t, "states", got, []model.CollectorState{avahi, nmap})
}
