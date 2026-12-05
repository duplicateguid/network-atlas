package ui

import (
	"bytes"
	"testing"
)

func TestProgressLine(t *testing.T) {
	tests := []struct {
		name string
		tty  bool
		run  func(p *ProgressLine)
		want string
	}{
		{
			name: "terminal rewrites in place and clears before the summary",
			tty:  true,
			run: func(p *ProgressLine) {
				p.Update("a")
				p.Update("b")
				p.Done("done")
			},
			want: "\r\x1b[Ka\r\x1b[Kb\r\x1b[Kdone\n",
		},
		{
			name: "non-terminal writes one line per update",
			tty:  false,
			run: func(p *ProgressLine) {
				p.Update("a")
				p.Update("b")
				p.Done("done")
			},
			want: "a\nb\ndone\n",
		},
		{
			name: "clear erases only a dirty line, once",
			tty:  true,
			run: func(p *ProgressLine) {
				p.Clear()
				p.Update("a")
				p.Clear()
				p.Clear()
			},
			want: "\r\x1b[Ka\r\x1b[K",
		},
		{
			name: "done with nothing showing prints just the summary",
			tty:  true,
			run:  func(p *ProgressLine) { p.Done("done") },
			want: "done\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			p := NewProgressLine(&buf, tt.tty)
			if p.TTY() != tt.tty {
				t.Errorf("TTY() = %v, want %v", p.TTY(), tt.tty)
			}
			tt.run(p)
			if got := buf.String(); got != tt.want {
				t.Errorf("output = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestProgressLine_NilIsSilent(t *testing.T) {
	var p *ProgressLine
	p.Update("a")
	p.Done("b")
	p.Clear()
	if p.TTY() {
		t.Error("nil ProgressLine reports TTY")
	}
}

func TestProgressLineFor(t *testing.T) {
	tests := []struct {
		name    string
		quiet   bool
		wantNil bool
	}{
		{"quiet off a terminal is silent", true, true},
		{"not quiet off a terminal writes lines", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			p := ProgressLineFor(&buf, tt.quiet)
			if (p == nil) != tt.wantNil {
				t.Fatalf("ProgressLineFor(quiet=%v) nil = %v, want %v", tt.quiet, p == nil, tt.wantNil)
			}
			p.Update("x")
			want := "x\n"
			if tt.wantNil {
				want = ""
			}
			if buf.String() != want {
				t.Errorf("output = %q, want %q", buf.String(), want)
			}
		})
	}
}
