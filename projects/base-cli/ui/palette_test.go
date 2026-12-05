package ui

import (
	"bytes"
	"io"
	"testing"
)

func TestPaletteFor_PlainWhenNotColourable(t *testing.T) {
	tests := []struct {
		name          string
		noColor       string
		machineOutput bool
	}{
		{"non-terminal writer", "", false},
		{"machine output requested", "", true},
		{"NO_COLOR set", "1", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(EnvNoColor, tt.noColor)
			p := PaletteFor(&bytes.Buffer{}, tt.machineOutput)
			if p.Enabled() {
				t.Fatalf("PaletteFor() enabled colour for %s", tt.name)
			}
			if got := p.Header.Render("x"); got != "x" {
				t.Errorf("plain Header.Render = %q, want %q", got, "x")
			}
		})
	}
}

func TestPaletteFor_ColourProfile(t *testing.T) {
	orig := paletteIsTerminal
	t.Cleanup(func() { paletteIsTerminal = orig })
	paletteIsTerminal = func(io.Writer) bool { return true }
	t.Setenv(EnvNoColor, "")

	tests := []struct {
		name        string
		env         map[string]string
		wantEnabled bool
	}{
		{"dumb terminal stays plain", map[string]string{"TERM": "dumb", "CLICOLOR_FORCE": ""}, false},
		{"colour-capable terminal is styled", map[string]string{"TERM": "xterm-256color", "CLICOLOR_FORCE": "1"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if got := PaletteFor(mustTempFile(t), false).Enabled(); got != tt.wantEnabled {
				t.Errorf("PaletteFor().Enabled() = %v, want %v", got, tt.wantEnabled)
			}
		})
	}
}

func TestColorPalette_Enabled(t *testing.T) {
	if !ColorPalette().Enabled() {
		t.Error("ColorPalette().Enabled() = false, want true")
	}
	if PlainPalette().Enabled() {
		t.Error("PlainPalette().Enabled() = true, want false")
	}
}

func TestPalette_Outcome(t *testing.T) {
	p := ColorPalette()
	tests := []struct {
		name  string
		class OutcomeClass
		want  string
	}{
		{"success", OutcomeSuccess, p.Success.Render("v")},
		{"warn", OutcomeWarn, p.Warn.Render("v")},
		{"fail", OutcomeFail, p.Fail.Render("v")},
		{"neutral is unstyled", OutcomeNeutral, "v"},
		{"unknown is unstyled", OutcomeClass(99), "v"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := p.Outcome(tt.class).Render("v"); got != tt.want {
				t.Errorf("Outcome(%d).Render = %q, want %q", tt.class, got, tt.want)
			}
		})
	}
	if p.Success.Render("v") == "v" {
		t.Error("ColorPalette().Success renders unstyled; colours must be set")
	}
}
