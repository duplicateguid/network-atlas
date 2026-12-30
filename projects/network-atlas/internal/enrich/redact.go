package enrich

import (
	"errors"
	"net"
	"regexp"
	"strings"
	"unicode"

	"udit.ca/network-atlas/internal/model"
)

const (
	// redacted stands for what was taken out. It must be neither a letter nor a
	// digit, so that what is left on both sides cannot be read as one word.
	redacted = "*"
	// maxValueRunes bounds one string of a request.
	maxValueRunes = 200

	// The fullwidth forms of the ASCII signs, and how far they are from them.
	fullwidthFirst  = '！'
	fullwidthLast   = '～'
	fullwidthOffset = fullwidthFirst - '!'

	// usernameMask stands for the username while addresses are searched around
	// it. printable removes it from every text, so it cannot come from outside.
	usernameMask = "\x00"
	// usernameGap is what may stand where the username has a space or a sign.
	usernameGap = `[^\p{L}\p{N}]{0,3}`
	// marks are the accents that may follow a letter.
	marks = `\p{Mn}*`
)

// accented lists by base letter the Latin-1 letters that carry an accent, which
// another system may write as the base letter followed by the accent.
var accented = map[rune]string{
	'a': "àáâãäå", 'c': "ç", 'e': "èéêë", 'i': "ìíîï", 'n': "ñ", 'o': "òóôõö", 'u': "ùúûü", 'y': "ýÿ",
}

var errNoUsername = errors.New("enrich: the local username is needed to remove it from requests")

// redactor removes what must not leave the machine from the strings of a
// request.
type redactor struct {
	username *regexp.Regexp
	// parts find the device parts of the known MAC addresses, any of which
	// together with an EnrichDevice.MACPrefix may give a full address, and the
	// starts of those addresses that a cut name may hold.
	parts []macPart
}

func newRedactor(username string) (redactor, error) {
	// On Windows the account name follows the domain.
	username = strings.TrimSpace(printable(username[strings.LastIndex(username, `\`)+1:]))
	if username == "" {
		return redactor{}, errNoUsername
	}
	return redactor{username: usernamePattern(username)}, nil
}

// usernamePattern finds the username as it is written, also with its accents
// written apart and with other signs, or none, where it has a space or a sign.
func usernamePattern(username string) *regexp.Regexp {
	parts := strings.FieldsFunc(username, func(r rune) bool { return !isWordRune(r) && !unicode.Is(unicode.Mn, r) })
	literal := regexp.QuoteMeta(username)
	if len(parts) == 0 {
		return regexp.MustCompile(`(?i)` + literal)
	}
	for index, part := range parts {
		parts[index] = letterPattern(part)
	}
	return regexp.MustCompile(`(?i)` + strings.Join(parts, usernameGap) + `|` + literal)
}

func letterPattern(word string) string {
	var pattern strings.Builder
	for _, letter := range word {
		pattern.WriteString(oneLetter(letter))
		pattern.WriteString(marks)
	}
	return pattern.String()
}

// oneLetter matches a letter in either case, and its base letter when it
// carries an accent.
func oneLetter(letter rune) string {
	// Both cases are listed, as (?i) does not pair the dotted and dotless i of
	// Turkish with the plain one.
	lower := unicode.ToLower(letter)
	forms := string([]rune{letter, lower, unicode.ToUpper(letter)})
	for base, accents := range accented {
		if strings.ContainsRune(accents, lower) {
			forms += string(base)
		}
	}
	if lower == 'i' {
		forms += "İ"
	}
	return "[" + regexp.QuoteMeta(forms) + "]"
}

// forDevices returns a redactor that also removes the device parts and the
// starts of the MAC addresses of the devices.
func (r redactor) forDevices(devices []model.Device) redactor {
	tails, heads := map[string]bool{}, map[string]bool{}
	r.parts = nil
	for _, device := range devices {
		mac, err := net.ParseMAC(device.MAC)
		if err != nil || len(mac) != macOctets {
			continue
		}
		if tail := string(mac[vendorOctets:]); !tails[tail] {
			tails[tail] = true
			r.parts = append(r.parts, newMACTail(mac))
		}
		if head := string(mac); !heads[head] {
			heads[head] = true
			r.parts = append(r.parts, newMACHead(mac))
		}
	}
	return r
}

// clean returns text as it may be sent, or an empty string when nothing
// readable is left.
func (r redactor) clean(text string) string {
	// Cut last, since a cut address would no longer be recognised.
	text = truncate(r.remove(printable(text)), maxValueRunes)
	if !strings.ContainsFunc(text, isWordRune) {
		return ""
	}
	return text
}

// remove takes the username and the addresses out of a printable text. All are
// searched for in the same text, so that taking out one cannot hide another.
// The addresses are also searched for around the username, which may stand in
// the middle of one.
func (r redactor) remove(text string) string {
	covered := make([]bool, len(text))
	masked := []byte(text)
	for _, span := range r.username.FindAllStringIndex(text, -1) {
		cover(covered, span)
		copy(masked[span[0]:span[1]], strings.Repeat(usernameMask, span[1]-span[0]))
	}
	for _, searched := range []string{text, string(masked)} {
		for _, span := range r.addresses(searched) {
			cover(covered, span)
		}
	}
	return replaceCovered(text, covered)
}

func cover(covered []bool, span []int) {
	for index := span[0]; index < span[1]; index++ {
		covered[index] = true
	}
}

// replaceCovered puts one redacted sign for each covered stretch of text.
func replaceCovered(text string, covered []bool) string {
	var result strings.Builder
	for index := range len(text) {
		switch {
		case !covered[index]:
			result.WriteByte(text[index])
		case index == 0 || !covered[index-1]:
			result.WriteString(redacted)
		}
	}
	return result.String()
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// printable makes one line of text, turns fullwidth forms into ASCII and drops
// control and invisible signs, which could hide a name or an address from the
// patterns.
func printable(text string) string {
	text = strings.Join(strings.Fields(strings.ToValidUTF8(text, " ")), " ")
	return strings.Map(func(r rune) rune {
		switch {
		case isUnseen(r):
			return -1
		case r >= fullwidthFirst && r <= fullwidthLast:
			return r - fullwidthOffset
		}
		return r
	}, text)
}

func isHidden(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }

// isUnseen reports whether a sign shows nothing: a hidden one, a variation
// selector or one that is ignored by default, such as U+034F.
func isUnseen(r rune) bool {
	return isHidden(r) || unicode.In(r, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return strings.TrimSpace(string(runes[:limit]))
}
