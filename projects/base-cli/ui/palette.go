package ui

import (
	"io"
	"os"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// Palette is the central style set a CLI renders tables, detail views and
// ad-hoc messages through. It names no domain concept — headers,
// de-emphasised text and semantic outcome colours only — so every
// base-cli-based CLI colours the same things the same way.
//
// Obtain one with PaletteFor rather than constructing it: that is what
// applies the NO_COLOR / non-TTY / machine-output rules in one place.
type Palette struct {
	enabled bool

	// Header styles a table's column headings or a detail view's field
	// labels.
	Header lipgloss.Style
	// Dim styles de-emphasised text: ids, timestamps.
	Dim lipgloss.Style
	// Success styles an affirmative outcome.
	Success lipgloss.Style
	// Warn styles a soft failure: refused, skipped.
	Warn lipgloss.Style
	// Fail styles a hard failure.
	Fail lipgloss.Style
	// Notice styles an informational aside printed outside a table, such as
	// a name-resolution notice.
	Notice lipgloss.Style
	// Accent styles a value the eye should land on: a type, a state.
	Accent lipgloss.Style
}

// ColorPalette is the styled Palette shown on an interactive terminal.
func ColorPalette() Palette {
	return Palette{
		enabled: true,
		Header:  lipgloss.NewStyle().Bold(true).Foreground(colorTitle),
		Dim:     lipgloss.NewStyle().Foreground(colorKey),
		Success: lipgloss.NewStyle().Foreground(colorSuccess),
		Warn:    lipgloss.NewStyle().Foreground(colorWarn),
		Fail:    lipgloss.NewStyle().Foreground(colorError),
		Notice:  lipgloss.NewStyle().Foreground(colorNotice),
		Accent:  lipgloss.NewStyle().Foreground(colorAccent),
	}
}

// PlainPalette is every style at its zero value, which lipgloss renders as
// plain, unstyled text.
func PlainPalette() Palette {
	return Palette{}
}

// PaletteFor picks ColorPalette when w is an interactive terminal that can
// render colour, $NO_COLOR is unset and machineOutput (typically --json) is
// false, and PlainPalette otherwise. Anything a command prints outside a
// renderer — a confirmation, a dry-run summary, a notice — should go through
// this so it follows the same rules as the tables.
func PaletteFor(w io.Writer, machineOutput bool) Palette {
	if machineOutput || NoColor() || !paletteIsTerminal(w) {
		return PlainPalette()
	}
	// IsTerminal only confirms w is a *os.File connected to a terminal; it
	// says nothing about whether that terminal can render colour at all.
	// colorprofile.Detect additionally treats TERM=dumb (and any other
	// terminal it cannot identify a colour capability for) as colour-free,
	// which matters because $NO_COLOR is opt-in and many colour-blind
	// terminals never set it.
	if colorprofile.Detect(w, os.Environ()) <= colorprofile.Ascii {
		return PlainPalette()
	}
	return ColorPalette()
}

// Enabled reports whether p renders colour at all. A caller that must choose
// between two whole, differently-worded strings — rather than styling one —
// checks this instead of comparing styles.
func (p Palette) Enabled() bool { return p.enabled }

// OutcomeClass buckets a value into a semantic outcome colour. Deciding which
// bucket a value belongs in is the calling CLI's domain knowledge; this
// package only defines the colours a classifier can choose between.
type OutcomeClass int

const (
	// OutcomeNeutral leaves the value unstyled: recognised as "not an
	// outcome to colour", not a failure to classify.
	OutcomeNeutral OutcomeClass = iota
	// OutcomeSuccess is an affirmative outcome.
	OutcomeSuccess
	// OutcomeWarn is a soft failure.
	OutcomeWarn
	// OutcomeFail is a hard failure.
	OutcomeFail
)

// Outcome returns the style p renders class with; OutcomeNeutral and any
// unknown value render unstyled.
func (p Palette) Outcome(class OutcomeClass) lipgloss.Style {
	switch class {
	case OutcomeSuccess:
		return p.Success
	case OutcomeWarn:
		return p.Warn
	case OutcomeFail:
		return p.Fail
	case OutcomeNeutral:
		return lipgloss.NewStyle()
	default:
		return lipgloss.NewStyle()
	}
}

// paletteIsTerminal is PaletteFor's terminal check, a seam so tests can reach
// the colour-profile branch without a real pseudo-terminal.
var paletteIsTerminal = func(w io.Writer) bool { return IsTerminal(w) }
