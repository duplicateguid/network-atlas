package ui

import (
	"fmt"
	"io"
)

// ansiClearLine returns the cursor to column 0 and erases the line.
const ansiClearLine = "\r\x1b[K"

// ProgressLine is a single, advisory status line for long-running work — a
// cache fill, a paged fetch — written to stderr so stdout stays clean for
// the command's actual output.
//
// On a terminal each Update rewrites the line in place; anywhere else every
// Update is its own line, so a log or CI transcript still shows progress
// without carriage-return noise. Write errors are ignored: progress must
// never fail the command it decorates. A nil *ProgressLine is a valid,
// silent no-op, so a caller can switch progress off by passing nil.
type ProgressLine struct {
	w     io.Writer
	tty   bool
	dirty bool
}

// NewProgressLine reports to w, rewriting a single line when tty is true.
func NewProgressLine(w io.Writer, tty bool) *ProgressLine {
	return &ProgressLine{w: w, tty: tty}
}

// ProgressLineFor reports to w, rewriting in place when w is a terminal. When
// quiet is set (typically --json) and w is not a terminal it returns nil —
// silent — so machine-readable runs do not accumulate progress chatter in
// their captured stderr, while an interactive user still sees it.
func ProgressLineFor(w io.Writer, quiet bool) *ProgressLine {
	tty := IsTerminal(w)
	if quiet && !tty {
		return nil
	}
	return NewProgressLine(w, tty)
}

// TTY reports whether the line is rewritten in place. A caller throttling
// its own updates off a terminal (where each one is a new line) checks this.
func (p *ProgressLine) TTY() bool {
	return p != nil && p.tty
}

// Update shows msg: in place on a terminal, as its own line otherwise.
func (p *ProgressLine) Update(msg string) {
	if p == nil {
		return
	}
	if p.tty {
		_, _ = fmt.Fprint(p.w, ansiClearLine+msg)
		p.dirty = true
		return
	}
	_, _ = fmt.Fprintln(p.w, msg)
}

// Done replaces any in-place line with msg as a final, newline-terminated
// summary.
func (p *ProgressLine) Done(msg string) {
	if p == nil {
		return
	}
	p.Clear()
	_, _ = fmt.Fprintln(p.w, msg)
}

// Clear erases the in-place line, if one is showing, so whatever is printed
// next — typically an error — starts on a clean line.
func (p *ProgressLine) Clear() {
	if p == nil || !p.dirty {
		return
	}
	_, _ = fmt.Fprint(p.w, ansiClearLine)
	p.dirty = false
}
