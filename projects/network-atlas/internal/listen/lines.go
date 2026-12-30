package listen

import "bytes"

// maxLine is the longest line that is read. It leaves room for the TXT records
// of the largest mDNS packet with every byte escaped.
const maxLine = 64 * 1024

// lineWriter passes on the lines written to it, without their ends. It skips a
// line longer than limit, and never passes on a last line that has no end,
// since half a record may look like a whole one.
type lineWriter struct {
	limit    int
	take     func(line string) error
	held     []byte
	skipping bool
}

func (w *lineWriter) Write(data []byte) (int, error) {
	rest := data
	for {
		part, after, ended := bytes.Cut(rest, []byte{'\n'})
		w.hold(part)
		if !ended {
			return len(data), nil
		}
		if err := w.finish(); err != nil {
			return len(data) - len(after), err
		}
		rest = after
	}
}

// hold keeps part of a line, or gives the line up when it gets too long.
func (w *lineWriter) hold(part []byte) {
	if w.skipping || len(w.held)+len(part) > w.limit {
		w.skipping, w.held = true, w.held[:0]
		return
	}
	w.held = append(w.held, part...)
}

func (w *lineWriter) finish() error {
	line, skipped := string(w.held), w.skipping
	w.held, w.skipping = w.held[:0], false
	if skipped {
		return nil
	}
	return w.take(line)
}
