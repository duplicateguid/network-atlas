package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

type fakeMerger struct{ calls chan string }

func (m fakeMerger) Observe(context.Context, []model.Observation) error {
	m.calls <- "observe"
	return nil
}

func (m fakeMerger) FinishSweep(context.Context, model.ScanRequest, []model.Observation) error {
	m.calls <- "sweep"
	return nil
}

func (m fakeMerger) DeleteDevice(context.Context, string) error {
	m.calls <- "delete"
	return nil
}

// Two mergers over one data root stand for two processes.
func TestOneMergeAtATime(t *testing.T) {
	path := filepath.Join(t.TempDir(), mergeLockName)
	calls := make(chan string, 8)
	first := &lockedMerger{merger: fakeMerger{calls}, path: path}
	second := &lockedMerger{merger: fakeMerger{calls}, path: path}
	held, release := make(chan struct{}), make(chan struct{})
	go func() {
		_ = first.locked(func() error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	done := make(chan error, 1)
	go func() {
		done <- errors.Join(
			second.Observe(t.Context(), []model.Observation{{}}),
			second.FinishSweep(t.Context(), model.ScanRequest{}, nil),
			second.DeleteDevice(t.Context(), "gone"),
		)
	}()
	select {
	case call := <-calls:
		t.Fatalf("%s ran while another merge held the lock", call)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	must(t, <-done)
	for _, want := range []string{"observe", "sweep", "delete"} {
		if call := <-calls; call != want {
			t.Errorf("call = %s, want %s", call, want)
		}
	}
}

func TestMergeWithoutALock(t *testing.T) {
	merger := &lockedMerger{path: filepath.Join(t.TempDir(), "missing", mergeLockName)}
	if err := merger.DeleteDevice(t.Context(), "gone"); err == nil {
		t.Error("merged without the lock")
	}
	// Nothing to merge needs no lock.
	must(t, merger.Observe(t.Context(), nil))
}
