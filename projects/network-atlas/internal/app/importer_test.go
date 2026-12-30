package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	firstRun  = "20261101-100000"
	secondRun = "20261102-100000"
)

var firstSeen = time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)

// oldRunAt writes a complete run as an earlier release left it.
func oldRunAt(t *testing.T, directory string, at time.Time, neighbours string) {
	t.Helper()
	for name, content := range map[string]string{
		"metadata.txt":           "Collected: " + at.Format(time.RFC3339) + "\nHostname: tower\nKernel: Linux 6.1\nUser: someone\n",
		"ipv4-routes.txt":        routes,
		"ip-addresses.txt":       addressShow,
		"ip-neighbors-after.txt": neighbours,
		completionFile:           completionPrefix + at.Add(time.Minute).Format(time.RFC3339) + "\nFiles: 4\n",
	} {
		write(t, filepath.Join(directory, name), content)
	}
}

func TestImportKeepsWhenDevicesWereFirstSeen(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil, homeSubnet)
	// The names sort the other way than the times that the runs record.
	oldRunAt(t, filepath.Join(app.root, secondRun), firstSeen, neighbourTable)
	oldRunAt(t, filepath.Join(app.root, firstRun), firstSeen.Add(24*time.Hour), neighbourTable)
	// A collector's own run, an unfinished one, a link and another directory.
	marked := filepath.Join(app.root, "20261103-100000")
	oldRunAt(t, marked, firstSeen, neighbourTable)
	write(t, filepath.Join(marked, ".network-atlas-run"), "2026-11-03T10:00:00Z\n")
	write(t, filepath.Join(app.root, "20261104-100000", "metadata.txt"), "")
	write(t, filepath.Join(app.root, "notes", "todo.txt"), "")
	outside := filepath.Join(t.TempDir(), "20261105-100000")
	oldRunAt(t, outside, firstSeen, neighbourTable)
	must(t, os.Symlink(outside, filepath.Join(app.root, "20261105-100000")))

	var out strings.Builder
	must(t, app.Import(t.Context(), "", &out))
	want := "Imported " + secondRun + ", collected " + firstSeen.Format(time.RFC3339) + "\n" +
		"Imported " + firstRun
	for _, text := range []string{want, "Runs imported: 2", "Skipped 20261103-100000: it was collected",
		"Skipped 20261104-100000: its collection did not finish"} {
		if !strings.Contains(out.String(), text) {
			t.Errorf("output lacks %q:\n%s", text, out.String())
		}
	}
	if strings.Contains(out.String(), "20261105") {
		t.Errorf("a link was followed:\n%s", out.String())
	}
	printer := devices(t, app)[printerIP]
	if !printer.FirstSeen.Equal(firstSeen) || printer.MAC != printerMAC {
		t.Errorf("printer first seen %s", printer.FirstSeen)
	}
	runs, err := app.store.ScanRuns(t.Context(), model.ScanFilter{})
	must(t, err)
	if len(runs) != 2 || runs[0].Trigger != model.TriggerImport || runs[0].DurationMS != time.Minute.Milliseconds() {
		t.Errorf("runs = %+v", runs)
	}
	host, err := app.store.Host(t.Context())
	must(t, err)
	if host.Hostname != "tower" || host.Interface != homeDevice {
		t.Errorf("host = %+v", host)
	}

	out.Reset()
	must(t, app.Import(t.Context(), "", &out))
	if !strings.Contains(out.String(), "Skipped "+firstRun+": it was imported before") ||
		!strings.Contains(out.String(), "Runs imported: 0") {
		t.Errorf("second import:\n%s", out.String())
	}
}

// An old run says less of this machine than the scans that the store holds.
func TestImportKeepsTheHostOfLaterScans(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil, homeSubnet)
	must(t, app.store.SaveHost(t.Context(), model.Host{Hostname: "renamed", Interface: homeDevice}))
	must(t, app.store.SaveScanRun(t.Context(), model.ScanRun{
		ID: "live", Tier: model.TierSweep, Trigger: model.TriggerSchedule, Status: model.ScanOK, StartedAt: time.Now(),
	}))
	run := filepath.Join(t.TempDir(), firstRun)
	oldRunAt(t, run, firstSeen, neighbourTable)
	// A run that is named is imported also when it is marked.
	write(t, filepath.Join(run, ".network-atlas-run"), "2026-11-01T10:00:00Z\n")
	must(t, app.Import(t.Context(), run, &strings.Builder{}))
	host, err := app.store.Host(t.Context())
	must(t, err)
	if host.Hostname != "renamed" {
		t.Errorf("host = %+v", host)
	}
	if _, found := devices(t, app)[printerIP]; !found {
		t.Error("the run was not merged")
	}
}

func TestImportErrors(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil)
	if err := app.Import(t.Context(), filepath.Join(app.root, "none"), &strings.Builder{}); err == nil {
		t.Error("imported a run that is not there")
	}
	// A run that cannot be read is reported, and the others are imported.
	write(t, filepath.Join(app.root, "undated", completionFile), "")
	oldRunAt(t, filepath.Join(app.root, firstRun), firstSeen, neighbourTable)
	var out strings.Builder
	err := app.Import(t.Context(), "", &out)
	if err == nil || !strings.Contains(err.Error(), "undated") || !strings.Contains(out.String(), "Runs imported: 1") {
		t.Errorf("Import() = %v\n%s", err, out.String())
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	oldRunAt(t, filepath.Join(app.root, secondRun), firstSeen, neighbourTable)
	if err := app.Import(ctx, "", &strings.Builder{}); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped Import() = %v", err)
	}
	app.merger.path = filepath.Join(app.root, "missing", mergeLockName)
	if err := app.Import(t.Context(), "", &strings.Builder{}); err == nil {
		t.Error("imported without the merge lock")
	}
}

func TestFinishedAt(t *testing.T) {
	later := firstSeen.Add(time.Hour)
	tests := map[string]struct {
		content string
		want    time.Time
	}{
		"written":            {completionPrefix + later.Format(time.RFC3339) + "\n", later},
		"before it started":  {completionPrefix + firstSeen.Add(-time.Hour).Format(time.RFC3339), firstSeen},
		"not a time":         {completionPrefix + "soon", firstSeen},
		"no line about it":   {"Files: 1\n", firstSeen},
		"no completion file": {"", firstSeen},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			if test.content != "" {
				write(t, filepath.Join(directory, completionFile), test.content)
			}
			if got := finishedAt(directory, firstSeen); !got.Equal(test.want) {
				t.Errorf("finishedAt() = %s", got)
			}
		})
	}
}

// The daemon scans as soon as it starts, so an import usually comes after it.
func TestImportAfterAScanStillMovesFirstSeenBack(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil, homeSubnet)
	must(t, app.Collect(t.Context(), &strings.Builder{}))
	before := devices(t, app)
	oldRunAt(t, filepath.Join(app.root, firstRun), firstSeen, neighbourTable)
	must(t, app.Import(t.Context(), "", &strings.Builder{}))
	after := devices(t, app)
	for _, address := range []string{printerIP, ownAddress} {
		if !after[address].FirstSeen.Equal(firstSeen) || after[address].ID != before[address].ID {
			t.Errorf("%s: first seen %s", address, after[address].FirstSeen)
		}
		if !after[address].LastSeen.Equal(before[address].LastSeen) || after[address].State != model.StateOnline {
			t.Errorf("%s: last seen %s, %s", address, after[address].LastSeen, after[address].State)
		}
	}
	if len(after) != len(before) {
		t.Errorf("devices %d, then %d", len(before), len(after))
	}
}
