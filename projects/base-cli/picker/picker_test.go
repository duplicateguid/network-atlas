package picker

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"testing"

	"charm.land/huh/v2"
	"github.com/spf13/cobra"

	"github.com/duplicateguid/network-atlas/projects/base-cli/ui"
)

var sampleItems = []Item{
	{Label: "alpha", Value: "id-a"},
	{Label: "beta", Description: "second", Value: "id-b"},
	{Label: "gamma", Value: "id-c"},
}

// lineReader yields one line per Read, because huh's accessible prompts
// wrap the reader in a fresh bufio.Scanner per prompt and would otherwise
// swallow every later answer on the first read.
type lineReader struct{ lines []string }

func (r *lineReader) Read(p []byte) (int, error) {
	if len(r.lines) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.lines[0]+"\n")
	r.lines = r.lines[1:]
	return n, nil
}

// withInput runs the pickers in huh's accessible (line-based) mode, answering
// each prompt with the next of lines, for the duration of the test.
func withInput(t *testing.T, lines ...string) {
	t.Helper()
	stubRunForm(t, func(form *huh.Form) error {
		return form.WithAccessible(true).WithInput(&lineReader{lines: lines}).WithOutput(io.Discard).Run()
	})
}

func stubRunForm(t *testing.T, fn func(*huh.Form) error) {
	t.Helper()
	orig := runForm
	t.Cleanup(func() { runForm = orig })
	runForm = fn
}

func TestItemDisplay(t *testing.T) {
	tests := []struct {
		item Item
		want string
	}{
		{Item{Label: "a"}, "a"},
		{Item{Label: "a", Description: "b"}, "a  (b)"},
	}
	for _, tt := range tests {
		if got := tt.item.display(); got != tt.want {
			t.Errorf("display() = %q, want %q", got, tt.want)
		}
	}
}

func TestSelect(t *testing.T) {
	tests := []struct {
		name    string
		items   []Item
		input   []string
		want    string
		wantErr error
	}{
		{"picks the chosen item's value", sampleItems, []string{"2"}, "id-b", nil},
		{"no candidates", nil, nil, "", ErrNoCandidates},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withInput(t, tt.input...)
			got, err := Select("Pick", tt.items)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Select() error = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("Select() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMultiSelect(t *testing.T) {
	tests := []struct {
		name    string
		items   []Item
		input   []string
		want    []string
		wantErr error
	}{
		{"picks the toggled items", sampleItems, []string{"1", "3", "0"}, []string{"id-a", "id-c"}, nil},
		{"no candidates", nil, nil, nil, ErrNoCandidates},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withInput(t, tt.input...)
			got, err := MultiSelect("Pick", tt.items)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("MultiSelect() error = %v, want %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MultiSelect() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestRunField_Errors(t *testing.T) {
	errBoom := errors.New("boom")
	tests := []struct {
		name    string
		noColor string
		runErr  error
		wantErr error
	}{
		{"user abort is ErrCancelled", "", huh.ErrUserAborted, ErrCancelled},
		{"wrapped abort is ErrCancelled", "1", fmt.Errorf("wrapped: %w", huh.ErrUserAborted), ErrCancelled},
		{"other errors pass through", "", errBoom, errBoom},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(ui.EnvNoColor, tt.noColor)
			stubRunForm(t, func(*huh.Form) error { return tt.runErr })
			if _, err := Select("Pick", sampleItems); !errors.Is(err, tt.wantErr) {
				t.Errorf("Select() error = %v, want %v", err, tt.wantErr)
			}
			if _, err := MultiSelect("Pick", sampleItems); !errors.Is(err, tt.wantErr) {
				t.Errorf("MultiSelect() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestAvailable(t *testing.T) {
	yes := func() bool { return true }
	no := func() bool { return false }
	tests := []struct {
		name    string
		noInput bool
		stdin   func() bool
		want    bool
	}{
		{"--no-input always refuses", true, yes, false},
		{"stdin not a terminal", false, no, false},
		// Under `go test` stdout is never a terminal.
		{"stdout not a terminal", false, yes, false},
		{"nil seam checks os.Stdin", false, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Available(tt.noInput, tt.stdin); got != tt.want {
				t.Errorf("Available() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNoInputFlag(t *testing.T) {
	tests := []struct {
		name     string
		register bool
		args     []string
		want     bool
	}{
		{"set", true, []string{"--" + FlagNoInput}, true},
		{"unset", true, nil, false},
		{"unregistered", false, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "x"}
			if tt.register {
				RegisterNoInputFlag(cmd.Flags())
			}
			if err := cmd.ParseFlags(tt.args); err != nil {
				t.Fatalf("ParseFlags() error = %v", err)
			}
			if got := NoInput(cmd); got != tt.want {
				t.Errorf("NoInput() = %v, want %v", got, tt.want)
			}
			stdinCalled := false
			AvailableFor(cmd, func() bool { stdinCalled = true; return false })
			if stdinCalled == tt.want {
				t.Errorf("AvailableFor consulted stdin = %v with --no-input = %v", stdinCalled, tt.want)
			}
		})
	}
}
