package enrich

import (
	"encoding/json"
	"maps"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"

	"udit.ca/network-atlas/internal/model"
)

// otherSpellings are further ways to write the address 00:00:5e:00:53:01, most
// of them without leading zeros or with unusual signs between the parts.
var otherSpellings = map[string]string{
	"unpadded underscores":   "0_0_5e_0_53_1",
	"unpadded spaces":        "0 0 5e 0 53 1",
	"unpadded spaced colons": "0 : 0 : 5e : 0 : 53 : 1",
	"unpadded colons":        "0:0:5e:0:53:1",
	"unpadded slashes":       "0/0/5e/0/53/1",
	"unpadded commas":        "0,0,5e,0,53,1",
	"unpadded semicolons":    "0;0;5e;0;53;1",
	"unpadded tabs":          "0\t0\t5e\t0\t53\t1",
	"unpadded double colons": "0::0::5e::0::53::1",
	"unpadded U+2010":        "0‐0‐5e‐0‐53‐1",
	"unpadded mixed":         "0:0-5e.0:53-1",
	"C style":                "0x00:0x00:0x5E:0x00:0x53:0x01",
	"C style list":           "0x00, 0x00, 0x5E, 0x00, 0x53, 0x01",
	"C style unpadded":       "0x0:0x0:0x5e:0x0:0x53:0x1",
	"C style whole":          "0x00005E005301",
	"arrows":                 "00 -> 00 -> 5e -> 00 -> 53 -> 01",
	"spaced double colons":   "00 :: 00 :: 5e :: 00 :: 53 :: 01",
	"long hyphens":           "00----00----5e----00----53----01",
	"escaped hex":            `00\x3a00\x3a5e\x3a00\x3a53\x3a01`,
	"escaped unicode":        `00\u003a00\u003a5e\u003a00\u003a53\u003a01`,
	"escaped decimal":        `00\05800\0585e\05800\05853\05801`,
	"named entity":           "00&colon;00&colon;5e&colon;00&colon;53&colon;01",
	"numbered entity":        "00&#58;00&#58;5e&#58;00&#58;53&#58;01",
	"encoded twice":          "00%253A00%253A5e%253A00%253A53%253A01",
	"fullwidth":              "００:００:５ｅ:００:５３:０１",
	"fullwidth colons":       "00：00：5e：00：53：01",
	"variation selector":     "00\ufe0f:00\ufe0f:5e:00:53:01",
	"grapheme joiner":        "00005e\u034f005301",
	"filler":                 "00005e\u3164005301",
}

var (
	escapes = regexp.MustCompile(`\\+(?:x[0-9a-f]{2}|u[0-9a-f]{4}|[0-9]{3})|&#?[0-9a-z]+;|%25[0-9a-f]{2}|%[0-9a-f]{2}|0x`)
	words   = regexp.MustCompile(`[0-9a-z]+`)
)

// readDigits reads text as someone after the address would: without escapes and
// with the leading zeros put back.
func readDigits(text string) string {
	text = escapes.ReplaceAllString(strings.ToLower(printable(text)), " ")
	var digits strings.Builder
	for _, word := range words.FindAllString(text, -1) {
		if len(word) == 1 {
			digits.WriteByte('0')
		}
		digits.WriteString(word)
	}
	return digits.String()
}

func leaks(text string) bool {
	digits := readDigits(text)
	return strings.Contains(digits, macDigits) || strings.Contains(digits, "5301")
}

func allSpellings() map[string]string {
	all := maps.Clone(macSpellings)
	maps.Copy(all, otherSpellings)
	return all
}

// The checks on requests are only worth as much as what leaks sees.
func TestLeaksSeesEverySpelling(t *testing.T) {
	for name, spelling := range allSpellings() {
		if !leaks("lamp " + spelling + " hall") {
			t.Errorf("%s: %q is not seen", name, spelling)
		}
	}
}

func TestCleanTakesOutEverySpelling(t *testing.T) {
	// An unknown address leaves only the patterns for full addresses.
	for _, redact := range []redactor{
		testRedactor(t, testUser),
		testRedactor(t, testUser).forDevices([]model.Device{newDevice("d1")}),
	} {
		for name, spelling := range allSpellings() {
			if got := redact.clean("lamp " + spelling + " hall"); leaks(got) || !strings.HasSuffix(got, " hall") {
				t.Errorf("%s: clean = %q", name, got)
			}
		}
	}
}

// Two interfaces of one box share the vendor part, and both may advertise the
// name made from the address of one of them.
func TestRequestDoesNotCompleteAnotherMACPrefix(t *testing.T) {
	for _, name := range []string{
		"printer-005301 printer-005302", "printer-0-53-1 printer-0-53-2", "lamp-00-53-01/00_53_02",
		"LAMP 0 : 53 : 1 and 0x00 0x53 0x02", "n005301x005302",
	} {
		first, second := deviceSaying(name), deviceSaying(name)
		second.MAC = "00:00:5e:00:53:02"
		both := []model.Device{first, second}
		for _, batch := range [][]model.Device{both, both[:1]} {
			payload, err := json.Marshal(buildRequest(batch, both, model.AISend{Names: true, Services: true}, testRedactor(t, testUser)))
			if err != nil {
				t.Fatal(err)
			}
			if digits := readDigits(string(payload)); strings.Contains(digits, "5301") || strings.Contains(digits, "5302") {
				t.Errorf("%s: the request holds the rest of an address: %s", name, payload)
			}
		}
	}
}

func TestQueueRemovesTheTailsOfDevicesNotSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		waiting, settled := newDevice("d1"), newDevice("d2")
		waiting.Facts = append(waiting.Facts, fact(model.FieldHostname, "printer-005302", model.SourceMDNS, model.LevelStated))
		settled.MAC = "00:00:5e:00:53:02"
		settled.Facts = append(settled.Facts,
			fact(model.FieldName, "Mine", model.SourceUser, model.LevelYours),
			fact(model.FieldType, "phone", model.SourceUser, model.LevelYours))
		h := newHarness(t, waiting, settled)
		preview := h.status(t).Preview
		h.runNow(t)
		h.expectRequests(t, 1)
		for _, request := range []model.EnrichRequest{*preview, h.enricher.Requests()[0]} {
			if got := request.Devices[0].Names; len(got) != 1 || got[0].Value != "printer-*" {
				t.Errorf("names = %+v", got)
			}
		}
	})
}

// A cut address is shorter than what the patterns look for.
func TestCleanRedactsBeforeItCuts(t *testing.T) {
	got := testRedactor(t, testUser).clean(strings.Repeat("y", maxValueRunes-11) + macDigits)
	if strings.Contains(got, macDigits[:11]) {
		t.Errorf("clean = %q", got)
	}
}

func TestCleanTakesOutUsernameVariants(t *testing.T) {
	for _, testCase := range []struct{ username, text, want string }{
		{"jdoe", "ｊｄｏｅ's", "*'s"},
		{"jdoe", "jd\ufe0foe's", "*'s"},
		{"jdoe", "jd\u034foe's", "*'s"},
		{"jdoe", "j\u0301doe's", "*'s"},
		{"josé", "jose\u0301-laptop", "*-laptop"},
		{"José", "JOSÉ-laptop", "*-laptop"},
		{"josé", "jose-laptop", "*-laptop"},
		{"jose\u0301", "jose\u0301-laptop", "*-laptop"},
		{"john smith", "john smith, john-smith, johnsmith here", "*, *, * here"},
		{"john.smith", "John_Smith's", "*'s"},
		{"ｊｄｏｅ", "jdoe's", "*'s"},
		{"$", "a$b", "a*b"},
		{"İpek", "İpek-laptop", "*-laptop"},
		{"İpek", "ipek and IPEK and İPEK", "* and * and *"},
		{"ipek", "İpek-laptop", "*-laptop"},
		{"ışık", "IŞIK-laptop", "*-laptop"},
		{"a²b", "a²b-laptop", "*-laptop"},
	} {
		if got := testRedactor(t, testCase.username).clean(testCase.text); got != testCase.want {
			t.Errorf("%q: clean(%q) = %q, want %q", testCase.username, testCase.text, got, testCase.want)
		}
	}
}

// A username that reads as hex digits must not break up an address, nor an
// address leave a part of the username.
func TestCleanWithAUsernameInAnAddress(t *testing.T) {
	for _, testCase := range []struct{ username, text string }{
		{"5e", "00:00:5e:00:53:01"},
		{"demo", "00005edemo005301"},
		{"a-rather-long-name", "00005ea-rather-long-name005301"},
		{"jdoe", "00jdoe005e005301"},
	} {
		if got := testRedactor(t, testCase.username).clean(testCase.text); strings.Trim(got, "j"+redacted) != "" {
			t.Errorf("%q: clean(%q) = %q", testCase.username, testCase.text, got)
		}
	}
}

// A name that was cut to fit holds the start of an address.
func TestCleanTakesOutCutAddresses(t *testing.T) {
	redact := testRedactor(t, testUser).forDevices([]model.Device{newDevice("d1")})
	for _, testCase := range []struct{ text, want string }{
		{"AXIS-00005E0053", "AXIS-*"},
		{"MYQ-00005E00530", "MYQ-*"},
		{"cam 00005e00", "cam *"},
		{"cam 00:00:5e:00:53 hall", "cam * hall"},
		{"cam 0-0-5e-0-53 hall", "cam * hall"},
		{"cam 00005E0054 hall", "cam * hall"},
		{"cam 00005E0 hall", "cam 00005E0 hall"},
	} {
		if got := redact.clean(testCase.text); got != testCase.want {
			t.Errorf("clean(%q) = %q, want %q", testCase.text, got, testCase.want)
		}
	}
	// With no device stored there is nothing to compare a cut address with.
	if got := testRedactor(t, testUser).clean("AXIS-00005E0053"); got != "AXIS-00005E0053" {
		t.Errorf("clean = %q", got)
	}
}
