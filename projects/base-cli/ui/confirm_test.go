package ui

import (
	"errors"
	"os"
	"testing"
)

// TestConfirm_NonInteractive exercises the non-TTY path: in a test process
// stdin is never a terminal, so Confirm must refuse to prompt and return
// defaultValue with ErrNotInteractive rather than blocking.
func TestConfirm_NonInteractive(t *testing.T) {
	tests := []struct {
		name         string
		defaultValue bool
	}{
		{"default true is returned unprompted", true},
		{"default false is returned unprompted", false},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			got, err := Confirm("proceed?", tt.defaultValue)
			if !errors.Is(err, ErrNotInteractive) {
				t.Fatalf("err = %v, want ErrNotInteractive", err)
			}
			if got != tt.defaultValue {
				t.Errorf("Confirm() = %v, want %v", got, tt.defaultValue)
			}
		})
	}
}

func TestRunWithSpinner_NonInteractive(t *testing.T) {
	// os.Stdout in a test process is not a TTY, so RunWithSpinner must run
	// work directly without attempting to render a spinner program.
	tests := []struct {
		name    string
		workErr error
	}{
		{"work succeeds", nil},
		{"work error propagates", errors.New("boom")},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			called := false
			err := RunWithSpinner("doing work", func() error {
				called = true
				return tt.workErr
			})
			if !called {
				t.Fatal("work was not invoked")
			}
			if !errors.Is(err, tt.workErr) && err != tt.workErr {
				t.Errorf("RunWithSpinner() error = %v, want %v", err, tt.workErr)
			}
		})
	}
}

// TestIsTerminal_Stdout documents that the real os.Stdout is exercised by the
// non-interactive RunWithSpinner path above via IsTerminal; this test only
// guards that calling it directly on stdout does not panic.
func TestIsTerminal_Stdout(t *testing.T) {
	_ = IsTerminal(os.Stdout)
}
