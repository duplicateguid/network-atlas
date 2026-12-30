package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"udit.ca/network-atlas/internal/export"
	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/schema"
)

func runsByTier(t *testing.T, app *App) map[model.Tier]model.ScanRun {
	t.Helper()
	runs, err := app.store.ScanRuns(t.Context(), model.ScanFilter{})
	must(t, err)
	result := map[model.Tier]model.ScanRun{}
	for _, run := range runs {
		result[run.Tier] = run
	}
	return result
}

func TestCollectAndExport(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil, homeSubnet)
	if _, err := app.Export(t.Context(), Snapshot); !errors.Is(err, export.ErrEmpty) {
		t.Fatalf("Export() of nothing = %v", err)
	}
	var out strings.Builder
	must(t, app.Collect(t.Context(), &out))
	if out.Len() != 0 {
		t.Errorf("notices for approved subnets: %s", out.String())
	}
	for _, tier := range []model.Tier{model.TierSweep, model.TierInventory} {
		if run := runsByTier(t, app)[tier]; run.Status != model.ScanOK || run.Trigger != model.TriggerManual || run.FinishedAt.IsZero() {
			t.Errorf("%s run = %+v", tier, run)
		}
	}
	paths, err := app.Export(t.Context(), Snapshot, LatestSnapshot)
	must(t, err)
	for _, path := range paths {
		if _, err := schema.ValidateFile(path); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	entries, err := filepath.Glob(filepath.Join(app.root, "*.json*"))
	must(t, err)
	if len(entries) != 2 {
		t.Errorf("files = %v", entries)
	}
	must(t, os.Mkdir(filepath.Join(app.root, "taken"), 0o700))
	must(t, os.Mkdir(filepath.Join(app.root, "taken", "inside"), 0o700))
	for _, name := range []string{"taken", filepath.Join("missing", Snapshot)} {
		if _, err := app.Export(t.Context(), name); err == nil {
			t.Errorf("wrote %s", name)
		}
	}
}

func TestCollectWithoutApproval(t *testing.T) {
	fakeTools(t, map[string]string{"nmap": "exit 1"})
	app := openTest(t, nil, nil)
	var out strings.Builder
	must(t, app.Collect(t.Context(), &out))
	if !strings.Contains(out.String(), "Not probing "+homeSubnet) || !strings.Contains(out.String(), app.configPath) {
		t.Errorf("notice = %q", out.String())
	}
	if state := states(t, app)[model.SourceNmap]; state.Status != model.CollectorNotApplicable {
		t.Errorf("nmap = %+v", state)
	}
}

func TestStoppedCollect(t *testing.T) {
	fakeTools(t, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	app := openTest(t, nil, []model.Prober{cancellingProber{cancel}}, homeSubnet)
	if err := app.Collect(ctx, &strings.Builder{}); !errors.Is(err, context.Canceled) {
		t.Errorf("Collect() = %v", err)
	}
	if run := runsByTier(t, app)[model.TierSweep]; run.Status != model.ScanCancelled {
		t.Errorf("run = %+v", run)
	}
}

func TestCollectThatFails(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil)
	// The raw captures cannot be written below a file.
	blocked := filepath.Join(t.TempDir(), "file")
	write(t, blocked, "")
	app.runner = collectorAt(blocked)
	if err := app.Collect(t.Context(), &strings.Builder{}); err == nil {
		t.Fatal("Collect() succeeded")
	}
	if run := runsByTier(t, app)[model.TierSweep]; run.Status != model.ScanFailed || run.Error == "" {
		t.Errorf("run = %+v", run)
	}
}
