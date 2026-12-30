package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/collector"
	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/parse"
)

const (
	completionFile   = "collection-complete.txt"
	completionPrefix = "Collection finished: "
)

var runName = regexp.MustCompile(`^\d{8}-\d{6}(-\d+)?$`)

// oldRun is a run directory that is being imported.
type oldRun struct {
	id        string
	directory string
	parsed    parse.Result
}

// Import merges run directories into the store, the oldest first, so that
// devices keep when they were first seen. A run that was imported before is
// left out. With an empty name it takes every complete run of the data root
// that this collector did not make, which are in the store already. It sends
// nothing to the network.
func (a *App) Import(ctx context.Context, name string, out io.Writer) error {
	directories, err := a.runsToImport(name, out)
	if err != nil {
		return err
	}
	imported, live, err := a.history(ctx)
	if err != nil {
		return err
	}
	runs, failures := readRuns(directories, imported, out)
	count := 0
	for _, run := range runs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := a.importRun(ctx, run, live); err != nil {
			return fmt.Errorf("import %s: %w", run.id, err)
		}
		count++
		_, _ = fmt.Fprintf(out, "Imported %s, collected %s\n", run.id, run.parsed.At.Format(time.RFC3339))
	}
	_, _ = fmt.Fprintf(out, "Runs imported: %d\n", count)
	return failures
}

// namedRun is the run that was named, which has to be complete.
func namedRun(name string) ([]string, error) {
	directory, err := filepath.Abs(name)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(directory, completionFile)); err != nil {
		return nil, fmt.Errorf("%s is not a complete run: %w", directory, err)
	}
	return []string{directory}, nil
}

// runsToImport is the directory that was named, or the runs of the data root.
func (a *App) runsToImport(name string, out io.Writer) ([]string, error) {
	if name != "" {
		return namedRun(name)
	}
	entries, err := os.ReadDir(a.root)
	if err != nil {
		return nil, err
	}
	var directories []string
	for _, entry := range entries {
		// A symlink is not followed.
		if !entry.IsDir() {
			continue
		}
		directory := filepath.Join(a.root, entry.Name())
		_, err := os.Stat(filepath.Join(directory, completionFile))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if runName.MatchString(entry.Name()) {
				_, _ = fmt.Fprintf(out, "Skipped %s: its collection did not finish\n", entry.Name())
			}
		case err != nil:
			return nil, err
		case collector.Marked(directory):
			_, _ = fmt.Fprintf(out, "Skipped %s: it was collected into the store; name it to import it anyway\n",
				entry.Name())
		default:
			directories = append(directories, directory)
		}
	}
	return directories, nil
}

// history says which runs were imported, and whether the store holds scans of
// its own, which then know this machine better than an old run does.
func (a *App) history(ctx context.Context) (imported map[string]bool, live bool, err error) {
	runs, err := a.store.ScanRuns(ctx, model.ScanFilter{})
	if err != nil {
		return nil, false, err
	}
	imported = map[string]bool{}
	for _, run := range runs {
		if run.Trigger != model.TriggerImport {
			live = true
		} else if run.Status == model.ScanOK {
			imported[run.ID] = true
		}
	}
	return imported, live, nil
}

// readRuns parses the runs that were not imported yet, and sorts them by when
// they were collected. A run that cannot be read is reported and left out.
func readRuns(directories []string, imported map[string]bool, out io.Writer) ([]oldRun, error) {
	var runs []oldRun
	var failures []error
	for _, directory := range directories {
		id := filepath.Base(directory)
		if imported[id] {
			_, _ = fmt.Fprintf(out, "Skipped %s: it was imported before\n", id)
			continue
		}
		// An old run holds what both tiers collect now.
		parsed, err := parse.Run(directory, model.TierInventory)
		if err != nil {
			failures = append(failures, fmt.Errorf("read %s: %w", id, err))
			continue
		}
		runs = append(runs, oldRun{id: id, directory: directory, parsed: parsed})
	}
	slices.SortStableFunc(runs, func(a, b oldRun) int { return a.parsed.At.Compare(b.parsed.At) })
	return runs, errors.Join(failures...)
}

// importRun merges one run and records that it was imported.
func (a *App) importRun(ctx context.Context, run oldRun, live bool) error {
	host, err := a.store.Host(ctx)
	if err != nil {
		return err
	}
	if !live || host.Hostname == "" {
		if err := a.saveHost(ctx, run.parsed.Host); err != nil {
			return err
		}
	}
	if err := a.merger.Observe(ctx, a.dropBridged(ctx, run.parsed.Observations)); err != nil {
		return err
	}
	finished := finishedAt(run.directory, run.parsed.At)
	return a.store.SaveScanRun(ctx, model.ScanRun{
		ID: run.id, Tier: model.TierInventory, Trigger: model.TriggerImport, Status: model.ScanOK,
		StartedAt: run.parsed.At, FinishedAt: finished, DurationMS: finished.Sub(run.parsed.At).Milliseconds(),
	})
}

// finishedAt is when the run says that it finished, else when it started.
func finishedAt(directory string, started time.Time) time.Time {
	data, err := os.ReadFile(filepath.Join(directory, completionFile))
	if err != nil {
		return started
	}
	for line := range strings.Lines(string(data)) {
		written, found := strings.CutPrefix(strings.TrimSpace(line), completionPrefix)
		if !found {
			continue
		}
		if at, err := time.Parse(time.RFC3339, written); err == nil && !at.Before(started) {
			return at
		}
	}
	return started
}
