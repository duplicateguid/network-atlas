// Package ui holds the presentation primitives base-cli-based CLIs share: the
// central colour palette (Styles for base-cli's own messages, Palette for
// tables, detail views and outcome colouring) that degrades to plain text off
// a TTY or under NO_COLOR, a confirmation prompt, a spinner for long-running
// work, and a stderr progress line.
package ui

import (
	"io"
	"os"

	"charm.land/lipgloss/v2"
	"golang.org/x/term"
)

// Styles is the style set base-cli renders with.
type Styles struct {
	Title lipgloss.Style
	Key   lipgloss.Style
	Value lipgloss.Style
	Error lipgloss.Style
}

// Palette colours, kept together so a theme change is one edit. Styles and
// Palette both draw from this one set, so a base-cli message and a CLI's own
// table can never disagree about what "header" or "failure" looks like.
var (
	colorTitle   = lipgloss.Color("62")
	colorKey     = lipgloss.Color("244")
	colorError   = lipgloss.Color("203")
	colorSuccess = lipgloss.Color("35")
	colorWarn    = lipgloss.Color("214")
	colorNotice  = lipgloss.Color("39")
	colorAccent  = lipgloss.Color("135")
)

// DefaultStyles returns the coloured style set.
func DefaultStyles() Styles {
	return Styles{
		Title: lipgloss.NewStyle().Bold(true).Foreground(colorTitle),
		Key:   lipgloss.NewStyle().Foreground(colorKey),
		Value: lipgloss.NewStyle().Bold(true),
		Error: lipgloss.NewStyle().Foreground(colorError),
	}
}

// PlainStyles returns an unstyled set, so that redirected output stays free of
// escape sequences.
func PlainStyles() Styles {
	plain := lipgloss.NewStyle()
	return Styles{Title: plain, Key: plain, Value: plain, Error: plain}
}

// EnvNoColor is the environment variable defined by https://no-color.org.
// It is exported so a consumer's tests can set it (t.Setenv(ui.EnvNoColor, …))
// without repeating the literal.
const EnvNoColor = "NO_COLOR"

// NoColor reports whether colour output is disabled by the NO_COLOR
// environment variable. Per https://no-color.org any non-empty value disables
// colour, regardless of what that value is.
//
// This check is base-cli's own: lipgloss renders escape sequences from a
// lipgloss.Style unconditionally, and only strips them when output is written
// through one of its colour-profile writers, which base-cli's callers do not use.
func NoColor() bool {
	return os.Getenv(EnvNoColor) != ""
}

// Plain reports whether output to v must be plain text, which is the case when
// v is not an interactive terminal or when NO_COLOR is set.
func Plain(v any) bool {
	return NoColor() || !IsTerminal(v)
}

// StylesFor returns DefaultStyles when w is an interactive terminal and
// NO_COLOR is unset, and PlainStyles otherwise.
func StylesFor(w io.Writer) Styles {
	if Plain(w) {
		return PlainStyles()
	}
	return DefaultStyles()
}

// IsTerminal reports whether v is an interactive terminal. It accepts any
// stream — os.Stdin as readily as os.Stdout — and reports false for anything
// that is not an *os.File.
func IsTerminal(v any) bool {
	f, ok := v.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}
