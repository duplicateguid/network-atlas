package ui

import (
	"bytes"
	"os"
	"testing"
)

func TestIsTerminal(t *testing.T) {
	tests := []struct {
		name string
		v    any
		want bool
	}{
		{"non-file value is never a terminal", &bytes.Buffer{}, false},
		{"nil is never a terminal", nil, false},
		{"a regular *os.File (not a TTY) is not a terminal", mustTempFile(t), false},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := IsTerminal(tt.v); got != tt.want {
				t.Errorf("IsTerminal() = %v, want %v", got, tt.want)
			}
		})
	}
}

func mustTempFile(t *testing.T) *os.File {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "ui-test-*")
	if err != nil {
		t.Fatalf("creating temp file: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestStylesFor(t *testing.T) {
	// A *bytes.Buffer is never a terminal, so StylesFor must degrade to
	// PlainStyles for it.
	got := StylesFor(&bytes.Buffer{})
	want := PlainStyles()
	if got.Title.String() != want.Title.String() {
		t.Errorf("StylesFor(non-tty) did not degrade to PlainStyles")
	}
}

func TestNoColor(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  bool
	}{
		{"unset leaves colour enabled", "", false},
		{"NO_COLOR=1 disables colour", "1", true},
		{"NO_COLOR=0 still disables colour, per no-color.org", "0", true},
		{"any non-empty value disables colour", "yes", true},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(EnvNoColor, tt.value)
			if got := NoColor(); got != tt.want {
				t.Errorf("NoColor() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPlain(t *testing.T) {
	tests := []struct {
		name    string
		noColor string
		v       any
		want    bool
	}{
		{"non-terminal without NO_COLOR is plain", "", &bytes.Buffer{}, true},
		{"non-terminal with NO_COLOR is plain", "1", &bytes.Buffer{}, true},
		{"nil is plain", "", nil, true},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(EnvNoColor, tt.noColor)
			if got := Plain(tt.v); got != tt.want {
				t.Errorf("Plain() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestStylesFor_NoColor guards the fallback lipgloss itself does not provide:
// a lipgloss.Style renders escape sequences regardless of NO_COLOR, so
// StylesFor must select PlainStyles when the variable is set.
func TestStylesFor_NoColor(t *testing.T) {
	t.Setenv(EnvNoColor, "1")
	if got := StylesFor(&bytes.Buffer{}); got.Title.Render("x") != "x" {
		t.Errorf("StylesFor() under NO_COLOR rendered %q, want unstyled %q", got.Title.Render("x"), "x")
	}
	if got := DefaultStyles().Title.Render("x"); got == "x" {
		t.Error("DefaultStyles must remain coloured; NO_COLOR is handled by StylesFor, not lipgloss")
	}
}

func TestDefaultStylesAndPlainStyles(t *testing.T) {
	def := DefaultStyles()
	plain := PlainStyles()

	if def.Title.Render("x") == plain.Title.Render("x") {
		t.Error("DefaultStyles and PlainStyles should render distinctly for Title")
	}
	if plain.Title.Render("x") != "x" || plain.Key.Render("x") != "x" || plain.Value.Render("x") != "x" || plain.Error.Render("x") != "x" {
		t.Error("PlainStyles must render text unstyled")
	}
}
