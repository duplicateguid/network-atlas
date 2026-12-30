package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"

	"udit.ca/network-atlas/internal/model"
)

// mergeLockName is the file in the data root whose lock a merge holds.
const mergeLockName = "atlas.merge.lock"

const lockFileMode = 0o600

// lockFile takes a lock on a file, as flock does with how, and returns what
// releases it. The kernel also releases it when the process ends.
func lockFile(path string, how int) (release func(), err error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, lockFileMode)
	if err != nil {
		return nil, fmt.Errorf("open the lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), how); err != nil {
		return nil, errors.Join(fmt.Errorf("lock %s: %w", path, err), file.Close())
	}
	// Closing the file releases the lock.
	return func() { _ = file.Close() }, nil
}

// deviceMerger is what internal/identity does.
type deviceMerger interface {
	model.Merger
	DeleteDevice(ctx context.Context, id string) error
}

// lockedMerger lets one process at a time merge into a data root. A merger only
// keeps its own rounds apart, and a collect or import can run beside the
// daemon.
type lockedMerger struct {
	merger deviceMerger
	path   string
}

var _ deviceMerger = (*lockedMerger)(nil)

// Observe implements model.Merger.
func (m *lockedMerger) Observe(ctx context.Context, observations []model.Observation) error {
	if len(observations) == 0 {
		return nil
	}
	return m.locked(func() error { return m.merger.Observe(ctx, observations) })
}

// FinishSweep implements model.Merger.
func (m *lockedMerger) FinishSweep(
	ctx context.Context, request model.ScanRequest, observations []model.Observation,
) error {
	return m.locked(func() error { return m.merger.FinishSweep(ctx, request, observations) })
}

// DeleteDevice forgets a device between two merges.
func (m *lockedMerger) DeleteDevice(ctx context.Context, id string) error {
	return m.locked(func() error { return m.merger.DeleteDevice(ctx, id) })
}

// locked runs work while holding the lock.
func (m *lockedMerger) locked(work func() error) error {
	release, err := lockFile(m.path, syscall.LOCK_EX)
	if err != nil {
		return err
	}
	defer release()
	return work()
}
