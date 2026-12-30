package enrich

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const macDigits = "00005e005301"

// macSpellings are ways to write the address 00:00:5e:00:53:01.
var macSpellings = map[string]string{
	"colons":          "00:00:5e:00:53:01",
	"colons upper":    "00:00:5E:00:53:01",
	"hyphens":         "00-00-5e-00-53-01",
	"hyphens upper":   "00-00-5E-00-53-01",
	"dotted":          "0000.5e00.5301",
	"dotted upper":    "0000.5E00.5301",
	"bare":            "00005e005301",
	"bare upper":      "00005E005301",
	"longer run":      "00005E00530101400",
	"run on the left": "abc00005e005301",
	"halves":          "00005e-005301",
	"underscores":     "00_00_5e_00_53_01",
	"spaces":          "00 00 5e 00 53 01",
	"spaced colons":   "00 : 00 : 5e : 00 : 53 : 01",
	"percent encoded": "00%3A00%3A5E%3A00%3A53%3A01",
	"zero width":      "00:00:5e:\u200b00:53:01",
}

// macPlacements put an address into a longer text.
var macPlacements = map[string]string{
	"alone":          "%",
	"hostname":       "lamp-%.local",
	"letters around": "RINCON_%xyz",
	"no boundary":    "mac%end",
	"in a sentence":  "Lamp (%) in the hall",
	"at the cut":     strings.Repeat("y", maxValueRunes-5) + "%",
	"twice":          "%/%",
}

func testRedactor(t *testing.T, username string) redactor {
	t.Helper()
	redact, err := newRedactor(username)
	if err != nil {
		t.Fatal(err)
	}
	return redact
}

// marshalled returns the whole request in JSON.
func marshalled(t *testing.T, redact redactor, devices ...model.Device) string {
	t.Helper()
	var payload strings.Builder
	encoder := json.NewEncoder(&payload)
	encoder.SetEscapeHTML(false) // keep entities as the model would read them
	if err := encoder.Encode(buildRequest(devices, devices, model.AISend{Names: true, Services: true}, redact)); err != nil {
		t.Fatal(err)
	}
	return payload.String()
}

// deviceSaying puts text into every string a device has.
func deviceSaying(text string) model.Device {
	device := model.Device{
		ID: text, MAC: "00:00:5e:00:53:01", Name: text, Hostname: text, Vendor: text, Model: text, Note: text, Tags: []string{text},
		LastSeenBy: []string{text},
		Addresses:  []model.Address{{IP: text, Interface: text}},
		Services: []model.Service{
			{Name: text, Instance: text, Label: text, Process: text, Binds: []string{text}, Source: model.SourceMDNS},
			{Name: text, Source: model.SourceSockets},
		},
		Peripherals:  []model.Peripheral{{ID: text, Name: text, Subtitle: text}},
		EvidenceHash: text,
	}
	for _, field := range []model.Field{
		model.FieldName, model.FieldType, model.FieldModel, model.FieldVendor, model.FieldHostname, model.FieldTags,
		model.FieldNote, model.FieldPrivateMAC, model.FieldUPnPType, model.FieldSSHBanner, model.FieldHTTPTitle,
		model.FieldHTTPServer, model.FieldTLSSubject, model.FieldLatency, model.FieldDNS, model.FieldNeighbour,
	} {
		for _, level := range model.LevelPrecedence {
			device.Facts = append(device.Facts, model.Fact{Field: field, Value: text, Source: text, Level: level, Detail: text})
		}
	}
	return device
}

func TestRequestHoldsNoFullMAC(t *testing.T) {
	redact := testRedactor(t, testUser)
	for spelling, mac := range allSpellings() {
		for placement, pattern := range macPlacements {
			t.Run(spelling+"/"+placement, func(t *testing.T) {
				t.Parallel()
				device := deviceSaying(strings.ReplaceAll(pattern, "%", mac))
				// An address that is not the device's own is taken out as well.
				other := device
				other.MAC = "00:00:5e:00:53:99"
				if payload := marshalled(t, redact, device, other); leaks(payload) {
					t.Errorf("the request holds the address: %s", payload)
				}
			})
		}
	}
}

func TestRequestHoldsNoTailOfAKnownMAC(t *testing.T) {
	for _, name := range []string{"lamp-005301", "lamp-00-53-01", "LAMP_5E005301", "lamp-0-53-1", "lamp 0 53 01"} {
		payload := marshalled(t, testRedactor(t, testUser), deviceSaying(name))
		if digits := readDigits(payload); strings.Contains(digits, "005301") || strings.Contains(digits, "5301") {
			t.Errorf("%s: the request holds the rest of the address: %s", name, payload)
		}
	}
}

// The tail of an interface that is not recorded cannot be recognised, so nothing
// in the request may give the vendor prefix that completes it.
func TestRequestDoesNotCompleteTheTailOfAnUnrecordedMAC(t *testing.T) {
	const vendorPrefix, tail = "00005e", "005399" // of 00:00:5e:00:53:99
	const privatePrefix = "02005e"
	device := newDevice("d1")
	device.Facts = append(device.Facts, fact(model.FieldHostname, "printer-"+tail, model.SourceMDNS, model.LevelStated))
	private := device
	private.MAC, private.PrivateMAC = "02:00:5e:00:53:02", true
	payload := marshalled(t, testRedactor(t, testUser), device, private)
	digits := readDigits(payload)
	if !strings.Contains(digits, tail) {
		t.Fatalf("the tail is not in the request, so this checks nothing: %s", payload)
	}
	for _, prefix := range []string{vendorPrefix, privatePrefix} {
		if strings.Contains(digits, prefix) {
			t.Errorf("the request holds the vendor prefix %s: %s", prefix, payload)
		}
	}
}

// An advertised name may hold the prefix of a recorded device without the rest
// of its address, or with the rest of another one.
func TestRequestHoldsNoVendorPrefixOfAKnownMAC(t *testing.T) {
	const vendorPrefix = "00005e"
	for name, testCase := range map[string]struct {
		field       model.Field
		value, kept string
	}{
		"cut by NetBIOS":        {model.FieldHostname, "AXIS-00005E77334", "AXIS-"},
		"with part of the tail": {model.FieldHostname, "AXIS-00005E7733", "AXIS-"},
		"separated":             {model.FieldHostname, "cam 00:00:5e:77:33", "cam "},
		"alone in a hostname":   {model.FieldHostname, "AXIS-00005E", "AXIS-"},
		"in the vendor":         {model.FieldVendor, "Vendor 00:00:5E", "Vendor "},
	} {
		t.Run(name, func(t *testing.T) {
			device := newDevice("d1")
			device.Facts = []model.Fact{
				fact(testCase.field, testCase.value, model.SourceMDNS, model.LevelStated),
				fact(model.FieldModel, "axis-773344", model.SourceMDNS, model.LevelStated),
			}
			payload := marshalled(t, testRedactor(t, testUser), device)
			if !strings.Contains(payload, testCase.kept) {
				t.Fatalf("the value is not in the request, so this checks nothing: %s", payload)
			}
			if strings.Contains(readDigits(payload), vendorPrefix) {
				t.Errorf("the request holds the vendor prefix: %s", payload)
			}
		})
	}
}

func TestRequestHoldsNoUsername(t *testing.T) {
	for _, testCase := range []struct{ username, text string }{
		{"jdoe", "jdoe"},
		{"jdoe", "JDoe-laptop.local"},
		{"jdoe", "xxjdoexx"},
		{"jdoe", "/home/jdoe/files"},
		{"jdoe", "jd\u200boe"},
		{`OFFICE\jdoe`, "jdoe's laptop"},
		{"j.doe+x", "j.doe+x at home"},
	} {
		t.Run(testCase.username+" in "+testCase.text, func(t *testing.T) {
			payload := strings.ToLower(marshalled(t, testRedactor(t, testCase.username), deviceSaying(testCase.text)))
			if strings.Contains(payload, "doe") {
				t.Errorf("the request holds the username: %s", payload)
			}
		})
	}
}

func TestRemovingTheUsernameLeavesNoMAC(t *testing.T) {
	payload := marshalled(t, testRedactor(t, testUser), deviceSaying("00005e"+testUser+"005301"))
	if strings.Contains(payload, "00005e") {
		t.Errorf("the request holds the address: %s", payload)
	}
}

func TestNewRedactorNeedsUsername(t *testing.T) {
	for _, username := range []string{"", "  ", `OFFICE\`} {
		if _, err := newRedactor(username); err == nil {
			t.Errorf("newRedactor(%q) accepted no username", username)
		}
	}
}

func TestCleanKeepsOrdinaryText(t *testing.T) {
	redact := testRedactor(t, testUser)
	for text, want := range map[string]string{
		"_googlecast._tcp":                    "_googlecast._tcp",
		"SSH-2.0-OpenSSH_9.6p1 Ubuntu-3":      "SSH-2.0-OpenSSH_9.6p1 Ubuntu-3",
		"nginx/1.18.0 (Ubuntu)":               "nginx/1.18.0 (Ubuntu)",
		"nest-hub-21.local":                   "nest-hub-21.local",
		"HP OfficeJet Pro 9015e [A1B2C3]":     "HP OfficeJet Pro 9015e [A1B2C3]",
		"Deco BE65 BE11000":                   "Deco BE65 BE11000",
		"  Living\n\tRoom \x07TV ":            "Living Room TV",
		"lamp-00:00:5e:00:53:01.local":        "lamp-*.local",
		"00:00:5e:00:53:01":                   "",
		"":                                    "",
		"\xff":                                "",
		strings.Repeat("é", maxValueRunes+50): strings.Repeat("é", maxValueRunes),
	} {
		if got := redact.clean(text); got != want {
			t.Errorf("clean(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestDescribeSendsOnlyDiscoveredFacts(t *testing.T) {
	early := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	device := model.Device{
		ID: "d1", MAC: "00:00:5e:00:53:01", Name: "Secret name", Note: "Secret note",
		Services: []model.Service{
			{Name: "_ssh._tcp", Instance: "Secret instance", Source: model.SourceMDNS},
			{Name: "_airplay._tcp", Source: model.SourceMDNS},
			{Name: "_ssh._tcp", Port: 2222, Source: model.SourceMDNS},
			{Name: "secret-process", Source: model.SourceSockets},
		},
		Facts: []model.Fact{
			fact(model.FieldName, "Secret name", model.SourceUser, model.LevelYours),
			fact(model.FieldVendor, "Secret vendor", model.SourceUser, model.LevelYours),
			fact(model.FieldModel, "Secret model", model.SourceAI, model.LevelSuggested),
			fact(model.FieldLatency, "Secret latency", model.SourceNmap, model.LevelStated),
			fact(model.FieldType, "Secret type", model.SourceRules, model.LevelDerived),
			fact(model.FieldHostname, "tv.local", model.SourceMDNS, model.LevelStated),
			fact(model.FieldName, "Rule name", model.SourceRules, model.LevelDerived),
			fact(model.FieldName, "TV", model.SourceMDNS, model.LevelStated),
			{Field: model.FieldVendor, Value: "Old", Source: model.SourceMACPrefix, Level: model.LevelDerived, ObservedAt: early},
			{Field: model.FieldVendor, Value: "New", Source: model.SourceMACPrefix, Level: model.LevelDerived, ObservedAt: early.Add(time.Hour)},
			{Field: model.FieldHTTPTitle, Value: "Login", Source: model.SourceBanner, Level: model.LevelStated, Port: 443},
			{Field: model.FieldHTTPTitle, Value: "Login", Source: model.SourceBanner, Level: model.LevelStated, Port: 80},
			fact(model.FieldModel, "Model X", model.SourceUPnP, model.LevelStated),
			fact(model.FieldModel, "Odd", "elsewhere", model.LevelStated),
		},
	}
	want := model.EnrichDevice{
		Key: "a1", Vendor: "New",
		Names: []model.NamedValue{
			{Value: "TV", Source: model.SourceMDNS},
			{Value: "Rule name", Source: model.SourceRules},
			{Value: "tv.local", Source: model.SourceMDNS},
		},
		Services: []string{"_airplay._tcp", "_ssh._tcp"},
		Probes: []model.NamedValue{
			{Value: "model: Model X", Source: model.SourceUPnP},
			{Value: "model: Odd", Source: "elsewhere"},
			{Value: "http-title: Login", Source: model.SourceBanner},
		},
	}
	redact := testRedactor(t, testUser)
	if got := describe("a1", device, model.AISend{Names: true, Services: true}, redact); !reflect.DeepEqual(got, want) {
		t.Errorf("describe =\n%+v, want\n%+v", got, want)
	}

	empty := model.EnrichDevice{Key: "a1", Names: []model.NamedValue{}, Services: []string{}, Probes: []model.NamedValue{}}
	names, services := want, want
	names.Services, names.Probes = empty.Services, empty.Probes
	services.Vendor, services.Names = "", empty.Names
	for _, testCase := range []struct {
		send model.AISend
		want model.EnrichDevice
	}{
		{model.AISend{}, empty},
		{model.AISend{Names: true}, names},
		{model.AISend{Services: true}, services},
	} {
		if got := describe("a1", device, testCase.send, redact); !reflect.DeepEqual(got, testCase.want) {
			t.Errorf("%+v: describe =\n%+v, want\n%+v", testCase.send, got, testCase.want)
		}
	}
}

func TestDescribePrivateMAC(t *testing.T) {
	for _, testCase := range []struct {
		name, mac     string
		flag, private bool
	}{
		{"public", "00:00:5e:00:53:01", false, false},
		{"marked private", "00:00:5e:00:53:01", true, true},
		{"private by its bit", "02:00:5e:00:53:01", false, true},
		{"none", "", false, false},
		{"not an address", "lamp", false, false},
		{"EUI-64", "00:00:5e:ff:fe:00:53:01", false, false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			device := model.Device{MAC: testCase.mac, PrivateMAC: testCase.flag}
			got := describe("a1", device, model.AISend{}, testRedactor(t, testUser))
			if got.PrivateMAC != testCase.private {
				t.Errorf("private = %v, want %v", got.PrivateMAC, testCase.private)
			}
		})
	}
}

func TestRequestIsBounded(t *testing.T) {
	device := newDevice("d1")
	for index := range 500 {
		text := strings.Repeat("z", index+1)
		device.Facts = append(device.Facts,
			fact(model.FieldName, text, model.SourceMDNS, model.LevelStated),
			fact(model.FieldHTTPTitle, text, model.SourceBanner, model.LevelStated))
		device.Services = append(device.Services, model.Service{Name: text, Source: model.SourceMDNS})
	}
	got := describe("a1", device, model.AISend{Names: true, Services: true}, testRedactor(t, testUser))
	if len(got.Names) != maxListed || len(got.Services) != maxListed || len(got.Probes) != maxListed {
		t.Errorf("lists of %d, %d and %d", len(got.Names), len(got.Services), len(got.Probes))
	}
}

func TestRequestKeysAreDistinct(t *testing.T) {
	if first, last := requestKey(0), requestKey(27); first != "a1" || last != "b28" {
		t.Errorf("keys = %s, %s", first, last)
	}
}
