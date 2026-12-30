package probe

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// cleanText makes text from a device safe to store and show: valid UTF-8,
// printable characters only, and at most maxBytes long.
func cleanText(value string, maxBytes int) string {
	cleaned := strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(value, "")))
	if len(cleaned) <= maxBytes {
		return cleaned
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(cleaned[end]) {
		end--
	}
	return strings.TrimSpace(cleaned[:end])
}
