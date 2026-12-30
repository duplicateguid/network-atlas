package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"udit.ca/network-atlas/internal/export"
	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/schedule"
)

// The snapshot files in the data root.
const (
	LatestSnapshot = "latest.json"
	Snapshot       = "snapshot.json"
)

// Collect runs one sweep and one inventory into the store. It probes only the
// approved subnets, and says which connected ones are not.
func (a *App) Collect(ctx context.Context, out io.Writer) error {
	approved, err := a.notifySubnets(ctx, out)
	if err != nil {
		return err
	}
	for _, tier := range []model.Tier{model.TierSweep, model.TierInventory} {
		if err := a.scan(ctx, tier, approved); err != nil {
			return fmt.Errorf("%s: %w", tier, err)
		}
	}
	return nil
}

func (a *App) notifySubnets(ctx context.Context, out io.Writer) ([]model.Subnet, error) {
	subnets, err := a.scheduler.Subnets(ctx)
	if err != nil {
		return nil, err
	}
	var approved []model.Subnet
	for _, subnet := range subnets {
		if subnet.Approved {
			approved = append(approved, subnet)
			continue
		}
		_, _ = fmt.Fprintf(out, "Not probing %s on %s until it is approved: add it to scan.approved_subnets in %s\n",
			subnet.CIDR, subnet.Interface, a.configPath)
	}
	return approved, nil
}

// scan runs a tier and records the run.
func (a *App) scan(ctx context.Context, tier model.Tier, subnets []model.Subnet) error {
	started := a.now()
	run := model.ScanRun{
		ID: schedule.NewRunID(started), Tier: tier, Trigger: model.TriggerManual,
		Status: model.ScanRunning, StartedAt: started,
	}
	if err := a.store.SaveScanRun(ctx, run); err != nil {
		return err
	}
	failure := a.RunTier(ctx, model.ScanRequest{RunID: run.ID, Tier: tier, Subnets: subnets},
		func(progress model.ScanProgress) { run.Progress = progress })
	run.FinishedAt = a.now()
	run.DurationMS = run.FinishedAt.Sub(started).Milliseconds()
	switch {
	case failure == nil:
		run.Status = model.ScanOK
	case errors.Is(failure, context.Canceled):
		run.Status = model.ScanCancelled
	default:
		run.Status, run.Error = model.ScanFailed, failure.Error()
	}
	return errors.Join(failure, a.store.SaveScanRun(context.WithoutCancel(ctx), run))
}

// Export writes a snapshot of the store to each of the named files in the data
// root, and returns their paths. It returns export.ErrEmpty while nothing is
// stored.
func (a *App) Export(ctx context.Context, names ...string) ([]string, error) {
	snapshot, err := export.Snapshot(ctx, a.store, a.now())
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(names))
	for index, name := range names {
		paths[index] = filepath.Join(a.root, name)
		if err := writeJSON(paths[index], snapshot); err != nil {
			return nil, err
		}
	}
	return paths, nil
}

// writeJSON replaces a file in one step, so that a reader never sees a part.
func writeJSON(path string, value any) error {
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	// After a rename there is nothing left to remove.
	defer func() { _ = os.Remove(file.Name()) }()
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	if err := errors.Join(encoder.Encode(value), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
