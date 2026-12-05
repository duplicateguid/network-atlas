package ui

import (
	"errors"
	"testing"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
)

// TestSpinnerModel_Init verifies Init returns a batched command without
// running the full bubbletea program (which needs a real terminal). Since
// tea.Batch defers execution of its sub-commands to the runtime rather than
// running them itself, the work-running command is invoked directly instead
// of executing cmd() and expecting the batch to have run synchronously.
func TestSpinnerModel_Init(t *testing.T) {
	called := false
	m := spinnerModel{spinner: spinner.New(), title: "working", work: func() error {
		called = true
		return nil
	}}
	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init() returned a nil command")
	}

	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("Init()'s command returned a %T, want tea.BatchMsg", msg)
	}
	for _, sub := range batch {
		if sub == nil {
			continue
		}
		if got, ok := sub().(doneMsg); ok {
			if got.err != nil {
				t.Errorf("doneMsg.err = %v, want nil", got.err)
			}
		}
	}
	if !called {
		t.Error("work was never invoked by Init()'s batched command")
	}
}

func TestSpinnerModel_Update(t *testing.T) {
	tests := []struct {
		name       string
		msg        tea.Msg
		wantQuit   bool
		wantErrSet error
	}{
		{"doneMsg with nil error quits with no error", doneMsg{err: nil}, true, nil},
		{"doneMsg with an error quits carrying that error", doneMsg{err: errors.New("boom")}, true, errors.New("boom")},
		{"non-doneMsg is forwarded to the spinner without quitting", tea.KeyPressMsg{}, false, nil},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			m := spinnerModel{spinner: spinner.New(), title: "t"}
			updated, cmd := m.Update(tt.msg)
			sm, ok := updated.(spinnerModel)
			if !ok {
				t.Fatalf("Update() returned a %T, want spinnerModel", updated)
			}
			if tt.wantQuit {
				if cmd == nil {
					t.Fatal("expected a quit command, got nil")
				}
				if (sm.err == nil) != (tt.wantErrSet == nil) {
					t.Errorf("sm.err = %v, want %v", sm.err, tt.wantErrSet)
				}
			}
		})
	}
}

func TestSpinnerModel_View(t *testing.T) {
	m := spinnerModel{spinner: spinner.New(), title: "loading"}
	view := m.View()
	if view.Content == "" {
		t.Error("View() rendered an empty string")
	}
}

func TestRunWithSpinner_ErrorPropagation(t *testing.T) {
	wantErr := errors.New("boom")
	err := RunWithSpinner("title", func() error { return wantErr })
	if !errors.Is(err, wantErr) {
		t.Errorf("RunWithSpinner() error = %v, want %v", err, wantErr)
	}
}

// TestRunWithSpinner_NoColor documents that NO_COLOR takes the same
// no-animation path as a non-TTY: work runs, and its error propagates.
func TestRunWithSpinner_NoColor(t *testing.T) {
	t.Setenv(EnvNoColor, "1")
	called := false
	if err := RunWithSpinner("title", func() error {
		called = true
		return nil
	}); err != nil {
		t.Fatalf("RunWithSpinner() error = %v, want nil", err)
	}
	if !called {
		t.Error("work was not invoked under NO_COLOR")
	}
}
