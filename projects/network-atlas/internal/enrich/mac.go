package enrich

import (
	"encoding/hex"
	"regexp"
	"strings"
	"sync"
)

const (
	// macOctets is the length of a MAC address, vendorOctets of its vendor part.
	macOctets    = 6
	vendorOctets = 3

	// headOctets is how much of the start of a known address is taken out. A
	// name that was cut to fit, as NetBIOS does at 15 characters, may hold all
	// but the end of one.
	headOctets = 4

	// hexDigit is one digit of an address.
	hexDigit = `[0-9a-f]`
	// gapSign is one thing that may stand between two digits of an address: a
	// sign that is neither letter nor digit, an escaped one, the 0x of the next
	// number, or the masked username.
	gapSign = `(?:\\(?:x[0-9a-f]{2}|u[0-9a-f]{4}|[0-9]{3})|&#?[0-9a-z]{1,8};|%(?:25)?[0-9a-f]{2}|0x|\x00+|[^0-9a-z\x00])`
	// digitGap may stand between any two digits, octetGap stands between two
	// octets that are written without leading zeros.
	digitGap = gapSign + `{0,8}`
	octetGap = gapSign + `{1,8}`
	anyCase  = `(?i)`
)

var (
	// longHex finds twelve or more hex digits with little between them. That is
	// every full spelling of a MAC address with leading zeros, wherever it
	// stands, and all of the longer run it may be part of. It also takes out
	// some serial numbers and dates, which is the safe direction.
	longHex = regexp.MustCompile(anyCase + hexDigit + `(?:` + digitGap + hexDigit + `){11,}`)
	// shortOctets finds a MAC address written without leading zeros.
	shortOctets = regexp.MustCompile(anyCase + hexDigit + `{1,2}(?:` + octetGap + hexDigit + `{1,2}){5,}`)
)

// macPart finds a part of one known MAC address.
type macPart struct {
	// required are the digits other than zero that every match holds in this
	// order. A text without them needs no search.
	required string
	// patterns are compiled when first needed.
	patterns func() []*regexp.Regexp
}

// newMACTail finds the device part of an address.
func newMACTail(mac []byte) macPart {
	return newMACPart(mac[vendorOctets:], macOctets-vendorOctets, "")
}

// newMACHead finds an address that was cut off after headOctets or more, with
// all the hex digits that directly follow it.
func newMACHead(mac []byte) macPart {
	return newMACPart(mac, headOctets, hexDigit+`*`)
}

// newMACPart finds the first least octets, and as many of the further ones as
// follow them, then what suffix matches.
func newMACPart(octets []byte, least int, suffix string) macPart {
	digits := hex.EncodeToString(octets)
	return macPart{
		required: strings.ReplaceAll(digits[:2*least], "0", ""),
		patterns: sync.OnceValue(func() []*regexp.Regexp { return partPatterns(digits, least, suffix) }),
	}
}

// partPatterns matches the digits with anything of a gap between them, and the
// octets without their leading zeros.
func partPatterns(digits string, least int, suffix string) []*regexp.Regexp {
	var padded, short []string
	for index := 0; index < len(digits); index += 2 {
		high, low := string(digits[index]), string(digits[index+1])
		padded = append(padded, high, low)
		if high == "0" {
			high += "?"
		}
		short = append(short, high+low)
	}
	return []*regexp.Regexp{
		regexp.MustCompile(anyCase + sequence(padded, 2*least, digitGap) + suffix),
		regexp.MustCompile(anyCase + sequence(short, least, octetGap) + suffix),
	}
}

// sequence matches the parts with a gap between them. Those after the first
// least may be missing from the end.
func sequence(parts []string, least int, gap string) string {
	optional := ""
	for index := len(parts) - 1; index >= least; index-- {
		optional = `(?:` + gap + parts[index] + optional + `)?`
	}
	return strings.Join(parts[:least], gap) + optional
}

// mayHold reports whether the digits of required occur in text in their order.
func mayHold(text, required string) bool {
	for _, digit := range required {
		index := strings.IndexRune(text, digit)
		if index < 0 {
			return false
		}
		text = text[index+1:]
	}
	return true
}

// addresses returns where text holds a MAC address, the device part of a known
// one or the start of one.
func (r redactor) addresses(text string) [][]int {
	spans := append(longHex.FindAllStringIndex(text, -1), shortOctets.FindAllStringIndex(text, -1)...)
	lower := strings.ToLower(text)
	for _, part := range r.parts {
		if !mayHold(lower, part.required) {
			continue
		}
		for _, pattern := range part.patterns() {
			spans = append(spans, pattern.FindAllStringIndex(text, -1)...)
		}
	}
	return spans
}
