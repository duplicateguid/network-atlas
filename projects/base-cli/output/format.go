package output

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// timeLayouts are the timestamp shapes KindTime accepts. APIs commonly
// document RFC 3339 but emit values without a zone or without the "T"; a
// value that fails to parse is shown verbatim rather than discarded.
var timeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05.000Z0700",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

// scalar renders a decoded JSON value as a plain string. Numbers decode as
// float64, so an integral one is printed without a spurious ".0".
func scalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return fmt.Sprintf("%v", typed)
	}
}

// sanitize makes a value safe for a terminal table: newlines and tabs, which
// would break the alignment, become spaces, and every other control character
// is dropped. A cell's text usually comes from a remote server, so an embedded
// escape sequence must never reach the terminal, where it could move the
// cursor, rewrite the screen or misalign every column.
func sanitize(s string) string {
	flattened := strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		default:
			return r
		}
	}, s)
	return strings.TrimSpace(flattened)
}

// truncate shortens s to max runes, appending an ellipsis. Wide output is
// never truncated: --wide exists precisely to see the whole value.
func truncate(s string, max int, wide bool) string {
	if wide || max <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return strings.TrimRight(string(runes[:max]), " ") + ellipsis
}

// shortenID abbreviates a resource id to its distinguishing tail. The
// full id is always available through --wide or --json, which is what a script
// should be consuming anyway.
func shortenID(id string, wide bool) string {
	if wide || len(id) <= shortIDLength {
		return id
	}
	return ellipsis + id[len(id)-shortIDLength:]
}

// formatTime renders an ISO 8601 timestamp as an age relative to now, or
// verbatim under --wide. An unparseable value is passed through unchanged:
// showing the source's own string is more useful than showing nothing.
func formatTime(value string, now time.Time, wide bool) string {
	if value == "" {
		return ""
	}
	if wide {
		return value
	}
	parsed, ok := parseTime(value)
	if !ok {
		return value
	}
	return RelativeAge(parsed, now)
}

// parseTime tries each known layout in turn.
func parseTime(value string) (time.Time, bool) {
	for _, layout := range timeLayouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

// RelativeAge renders how long ago ts was, in the coarsest unit that still
// says something useful: "12s ago", "4h ago", "3d ago". A timestamp in the
// future — clock skew between this machine and a server — reads "just now"
// rather than a nonsensical negative age.
func RelativeAge(ts, now time.Time) string {
	d := now.Sub(ts)
	if d < time.Second {
		return "just now"
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return fmt.Sprintf("%dy ago", int(d.Hours()/(24*365)))
	}
}

// formatList joins a decoded JSON array, eliding the tail in narrow output.
func formatList(value any, wide bool) string {
	items, ok := value.([]any)
	if !ok {
		return sanitize(scalar(value))
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, sanitize(scalar(item)))
	}
	if wide || len(parts) <= listPreviewLimit {
		return strings.Join(parts, ", ")
	}
	return fmt.Sprintf("%s, +%d more",
		strings.Join(parts[:listPreviewLimit], ", "), len(parts)-listPreviewLimit)
}

// formatBool renders a flag as yes/no, which reads better in a table than
// Go's true/false.
func formatBool(value any) string {
	flag, ok := value.(bool)
	if !ok {
		return sanitize(scalar(value))
	}
	if flag {
		return "yes"
	}
	return "no"
}

// splitCamel turns a JSON field name into spaced words, so "displayName"
// becomes a "DISPLAY NAME" heading without every column declaring one.
func splitCamel(field string) string {
	var b strings.Builder
	for i, r := range field {
		if i > 0 && unicode.IsUpper(r) {
			b.WriteRune(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}
