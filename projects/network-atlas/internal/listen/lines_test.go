package listen

import (
	"errors"
	"strings"
	"testing"

	"udit.ca/network-atlas/internal/model"
)

func TestLineWriter(t *testing.T) {
	for _, test := range []struct {
		name   string
		writes []string
		want   []string
	}{
		{"several in one write", []string{"a\nb\n"}, []string{"a", "b"}},
		{"one in several writes", []string{"a", "b", "c\n"}, []string{"abc"}},
		{"empty line", []string{"\na\n"}, []string{"", "a"}},
		{"no end", []string{"a\nhalf"}, []string{"a"}},
		{"at the limit", []string{"12345678\n"}, []string{"12345678"}},
		{"over the limit", []string{"123456789\na\n"}, []string{"a"}},
		{"over the limit in parts", []string{"12345", "6789", "0", "\na", "\n"}, []string{"a"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var got []string
			writer := &lineWriter{limit: 8, take: func(line string) error {
				got = append(got, line)
				return nil
			}}
			for _, data := range test.writes {
				if n, err := writer.Write([]byte(data)); n != len(data) || err != nil {
					t.Fatalf("Write(%q) = %d, %v", data, n, err)
				}
			}
			wantStrings(t, "lines", got, test.want)
		})
	}
}

func TestLineWriterStopsOnAnError(t *testing.T) {
	writer := &lineWriter{limit: 8, take: func(string) error { return errSink }}
	if n, err := writer.Write([]byte("a\nb\n")); n != 2 || !errors.Is(err, errSink) {
		t.Errorf("Write = %d, %v", n, err)
	}
}

func TestTailLastLine(t *testing.T) {
	for _, test := range []struct{ name, text, want string }{
		{"nothing", "", ""},
		{"blank lines", "\n \n", ""},
		{"last of several", "first\nsecond\n\n", "second"},
		{"control characters", "a\x1b[31mb\xff\n", "a[31mb"},
		{"long", strings.Repeat("é", maxReason+50), strings.Repeat("é", maxReason)},
		{"beyond the limit", strings.Repeat("x\n", maxErrorText) + "end", "end"},
	} {
		t.Run(test.name, func(t *testing.T) {
			writer := &tail{limit: maxErrorText}
			if n, err := writer.Write([]byte(test.text)); n != len(test.text) || err != nil {
				t.Fatalf("Write = %d, %v", n, err)
			}
			if got := writer.lastLine(); got != test.want {
				t.Errorf("lastLine() = %q, want %q", got, test.want)
			}
			if len(writer.held) > maxErrorText {
				t.Errorf("%d bytes are held", len(writer.held))
			}
		})
	}
}

func TestBatches(t *testing.T) {
	const (
		one, two   = "192.0.2.1", "192.0.2.2"
		macA, macB = "00:00:5e:00:53:01", "00:00:5e:00:53:02"
	)
	answered := seenAt(one, macA, model.ReachAnswered)
	for _, test := range []struct {
		name string
		next model.Observation
		want int
	}{
		{"same again", answered, 1},
		{"another device", seenAt(two, macB, model.ReachAnswered), 1},
		{"left", seenAt(one, macA, model.ReachLost), 2},
		{"left without a MAC", seenAt(one, "", model.ReachLost), 2},
		{"moved", seenAt(two, macA, model.ReachAnswered), 2},
		{"address taken over", seenAt(one, macB, model.ReachAnswered), 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := batches([]model.Observation{answered, test.next}); len(got) != test.want {
				t.Errorf("%d batches, want %d: %+v", len(got), test.want, got)
			}
		})
	}
	advertised := func(address string) model.Observation { return seenAt(address, "", model.ReachAdvertised) }
	services := []model.Observation{advertised(one), advertised(one), advertised(two)}
	if got := batches(services); len(got) != 1 {
		t.Errorf("services without a MAC make %d batches, want 1", len(got))
	}
}

func TestWaitingIsBounded(t *testing.T) {
	seen := make(chan model.Observation, 2*maxBatch)
	for range 2*maxBatch - 1 {
		seen <- model.Observation{}
	}
	close(seen)
	if got := len(waiting(model.Observation{}, seen)); got != maxBatch {
		t.Errorf("took %d, want %d", got, maxBatch)
	}
	if got := len(waiting(model.Observation{}, seen)); got != maxBatch {
		t.Errorf("took %d after the channel closed, want %d", got, maxBatch)
	}
}
