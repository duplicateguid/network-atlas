package output

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestScalar(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  string
	}{
		{"nil", nil, ""},
		{"string", "s", "s"},
		{"bool", true, "true"},
		{"integral float", float64(12), "12"},
		{"fractional float", 1.25, "1.25"},
		{"other", []int{1}, "[1]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scalar(tt.value); got != tt.want {
				t.Errorf("scalar(%v) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		name string
		s    string
		max  int
		wide bool
		want string
	}{
		{"short enough", "abc", 5, false, "abc"},
		{"truncated and trimmed", "ab cdef", 3, false, "ab" + ellipsis},
		{"wide never truncates", "abcdef", 3, true, "abcdef"},
		{"non-positive max never truncates", "abcdef", 0, false, "abcdef"},
		{"counts runes, not bytes", "ééééé", 5, false, "ééééé"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := truncate(tt.s, tt.max, tt.wide); got != tt.want {
				t.Errorf("truncate() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatTime(t *testing.T) {
	tests := []struct {
		name  string
		value string
		wide  bool
		want  string
	}{
		{"empty", "", false, ""},
		{"wide is verbatim", "2026-09-28T11:00:00Z", true, "2026-09-28T11:00:00Z"},
		{"unparseable is verbatim", "yesterday", false, "yesterday"},
		{"zone-less layout", "2026-09-28T11:30:00", false, "30m ago"},
		{"space layout", "2026-09-28 11:59:30", false, "30s ago"},
		{"date only", "2026-09-26", false, "2d ago"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatTime(tt.value, fixedNow, tt.wide); got != tt.want {
				t.Errorf("formatTime(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestRelativeAge(t *testing.T) {
	tests := []struct {
		name string
		ago  time.Duration
		want string
	}{
		{"future is just now", -time.Hour, "just now"},
		{"sub-second is just now", 500 * time.Millisecond, "just now"},
		{"seconds", 12 * time.Second, "12s ago"},
		{"minutes", 5 * time.Minute, "5m ago"},
		{"hours", 4 * time.Hour, "4h ago"},
		{"days", 3 * 24 * time.Hour, "3d ago"},
		{"years", 800 * 24 * time.Hour, "2y ago"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RelativeAge(fixedNow.Add(-tt.ago), fixedNow); got != tt.want {
				t.Errorf("RelativeAge(-%v) = %q, want %q", tt.ago, got, tt.want)
			}
		})
	}
}

func TestFormatList(t *testing.T) {
	tests := []struct {
		name  string
		value any
		wide  bool
		want  string
	}{
		{"short list", []any{"a", "b"}, false, "a, b"},
		{"long list elides", []any{"a", "b", "c", "d", "e"}, false, "a, b, c, +2 more"},
		{"wide shows everything", []any{"a", "b", "c", "d"}, true, "a, b, c, d"},
		{"non-list", "x\ny", false, "x y"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatList(tt.value, tt.wide); got != tt.want {
				t.Errorf("formatList() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestShortenIDAndHeadings(t *testing.T) {
	if got := shortenID(longID, false); got != shortenedLongID {
		t.Errorf("shortenID() = %q, want %q", got, shortenedLongID)
	}
	if got := shortenID(longID, true); got != longID {
		t.Errorf("shortenID(wide) = %q, want %q", got, longID)
	}
	tests := []struct {
		col  Column
		want string
	}{
		{Column{Field: "displayName"}, "DISPLAY NAME"},
		{Column{Field: "id"}, "ID"},
		{Column{Field: "x", Header: "Custom"}, "CUSTOM"},
	}
	for _, tt := range tests {
		if got := tt.col.heading(); got != tt.want {
			t.Errorf("heading(%+v) = %q, want %q", tt.col, got, tt.want)
		}
	}
	if got := formatBool(true); got != "yes" {
		t.Errorf("formatBool(true) = %q, want yes", got)
	}
	if got := maxRuneLen([]string{"ab", "éééé", "c"}); got != 4 {
		t.Errorf("maxRuneLen() = %d, want 4", got)
	}
}

func TestSanitize(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain text is unchanged", "Engineering standup", "Engineering standup"},
		{"newlines and tabs become spaces", "a\nb\tc", "a b c"},
		{"carriage return is dropped", "a\r\nb", "a b"},
		{"escape sequences cannot reach the terminal", "a\x1b[31mb\x1b[0m", "a[31mb[0m"},
		{"C1 controls are dropped", "a\u009bb", "ab"},
		{"surrounding space is trimmed", "  x  ", "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sanitize(tt.in); got != tt.want {
				t.Errorf("sanitize(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestRender_SanitizesEveryKind(t *testing.T) {
	var buf bytes.Buffer
	r := &Renderer{Out: &buf, Wide: true}
	value := map[string]any{"id": "id\x1b[2J1", "name": "n\x07ame"}
	if err := r.Render([]any{value}, []Column{{Field: "id", Kind: KindID}, {Field: "name"}}); err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	if strings.ContainsRune(buf.String(), '\x1b') || strings.ContainsRune(buf.String(), '\a') {
		t.Errorf("table contains control characters: %q", buf.String())
	}
}
