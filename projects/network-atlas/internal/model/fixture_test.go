package model

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// apiFixture is the layout of testdata/api-fixture.json: one example of what
// each API route answers with or accepts.
type apiFixture struct {
	Devices    DevicesResponse    `json:"devices"`    // GET /api/devices
	Device     DeviceResponse     `json:"device"`     // GET /api/devices/{id}
	Changes    ChangesResponse    `json:"changes"`    // GET /api/changes
	Scans      ScansResponse      `json:"scans"`      // GET /api/scans
	Collectors CollectorsResponse `json:"collectors"` // GET /api/collectors
	Settings   Settings           `json:"settings"`   // GET, PATCH /api/settings
	Models     ModelList          `json:"models"`     // GET /api/ai/models
	// FallbackModels is that route's answer when no list could ever be read.
	FallbackModels ModelList          `json:"fallbackModels"`
	Check          CLICheck           `json:"check"`  // POST /api/enrich, action "test"
	Events         []Event            `json:"events"` // GET /api/events
	Requests       apiRequests        `json:"requests"`
	Cleared        ClearedSuggestions `json:"cleared"` // DELETE /api/suggestions
	Error          ErrorResponse      `json:"error"`
}

type apiRequests struct {
	PatchDevice      DeviceEdit         `json:"patchDevice"`
	DecideSuggestion SuggestionDecision `json:"decideSuggestion"`
	ScanNow          ScanNow            `json:"scanNow"`
	ApproveSubnet    SubnetApproval     `json:"approveSubnet"`
	Enrich           EnrichCommand      `json:"enrich"`
	PatchSettings    SettingsPatch      `json:"patchSettings"`
}

func readFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "api-fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decodeFixture(t *testing.T) apiFixture {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(readFixture(t)))
	decoder.DisallowUnknownFields()
	var fixture apiFixture
	if err := decoder.Decode(&fixture); err != nil {
		t.Fatalf("fixture does not decode: %v", err)
	}
	return fixture
}

func generic(t *testing.T, data []byte) any {
	t.Helper()
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

// differences lists the paths at which two decoded JSON documents differ.
func differences(path string, want, got any) []string {
	switch wantValue := want.(type) {
	case map[string]any:
		if gotValue, ok := got.(map[string]any); ok {
			return objectDifferences(path, wantValue, gotValue)
		}
	case []any:
		if gotValue, ok := got.([]any); ok && len(gotValue) == len(wantValue) {
			var result []string
			for index := range wantValue {
				result = append(result, differences(path+"[]", wantValue[index], gotValue[index])...)
			}
			return result
		}
	}
	if reflect.DeepEqual(want, got) {
		return nil
	}
	return []string{path}
}

func objectDifferences(path string, want, got map[string]any) []string {
	var result []string
	for key, value := range want {
		other, found := got[key]
		if !found {
			result = append(result, path+"."+key+" is lost")
			continue
		}
		result = append(result, differences(path+"."+key, value, other)...)
	}
	for key := range got {
		if _, found := want[key]; !found {
			result = append(result, path+"."+key+" is added")
		}
	}
	return result
}

func TestFixtureRoundTripsWithoutUnknownOrLostFields(t *testing.T) {
	encoded, err := json.Marshal(decodeFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if diff := differences("$", generic(t, readFixture(t)), generic(t, encoded)); len(diff) > 0 {
		t.Fatalf("round trip changed the fixture:\n%s", strings.Join(diff, "\n"))
	}
}

func TestDifferencesReportsLostAddedAndChanged(t *testing.T) {
	cases := []struct {
		name, want, got string
		count           int
	}{
		{"same", `{"a":[1,{"b":2}]}`, `{"a":[1,{"b":2}]}`, 0},
		{"lost", `{"a":1}`, `{}`, 1},
		{"added", `{}`, `{"a":1}`, 1},
		{"changed", `{"a":[1]}`, `{"a":[2]}`, 1},
		{"shorter list", `{"a":[1,2]}`, `{"a":[1]}`, 1},
		{"null for list", `{"a":[]}`, `{"a":null}`, 1},
		{"list for object", `{"a":{}}`, `{"a":[]}`, 1},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := differences("$", generic(t, []byte(testCase.want)), generic(t, []byte(testCase.got)))
			if len(got) != testCase.count {
				t.Fatalf("differences = %v, want %d", got, testCase.count)
			}
		})
	}
}

// fieldUse records, for each JSON field of each type, whether any value in the
// fixture sets it.
type fieldUse map[string]bool

func (u fieldUse) visit(value reflect.Value) {
	switch value.Kind() {
	case reflect.Pointer:
		if !value.IsNil() {
			u.visit(value.Elem())
		}
	case reflect.Slice:
		for index := range value.Len() {
			u.visit(value.Index(index))
		}
	case reflect.Map:
		for _, key := range value.MapKeys() {
			u.visit(value.MapIndex(key))
		}
	case reflect.Struct:
		u.visitStruct(value)
	default:
	}
}

// isSet reports whether a field holds something. An empty list does not count.
func isSet(value reflect.Value) bool {
	switch value.Kind() {
	case reflect.Slice, reflect.Map:
		return value.Len() > 0
	default:
		return !value.IsZero()
	}
}

func (u fieldUse) visitStruct(value reflect.Value) {
	if value.Type() == reflect.TypeFor[time.Time]() {
		return
	}
	for index := range value.NumField() {
		field := value.Type().Field(index)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if !field.Anonymous {
			key := value.Type().Name() + "." + name
			u[key] = u[key] || isSet(value.Field(index))
		}
		u.visit(value.Field(index))
	}
}

func TestFixtureShowsEveryField(t *testing.T) {
	used := fieldUse{}
	used.visit(reflect.ValueOf(decodeFixture(t)))
	for name, set := range used {
		if !set {
			t.Errorf("no value in the fixture sets %s", name)
		}
	}
}

func deviceIDs(fixture apiFixture) map[string]bool {
	ids := map[string]bool{}
	for _, device := range fixture.Devices.Devices {
		ids[device.ID] = true
	}
	return ids
}

func referencedDevices(fixture apiFixture) []string {
	result := []string{fixture.Device.Device.ID}
	for _, change := range slices.Concat(fixture.Changes.Changes, fixture.Device.History) {
		result = append(result, change.DeviceID)
	}
	for _, attention := range fixture.Changes.Attention {
		result = append(result, attention.DeviceID)
	}
	if batch := fixture.Devices.AI.Analysing; batch != nil {
		result = append(result, batch.DeviceIDs...)
	}
	return result
}

func TestFixtureReferencesKnownDevices(t *testing.T) {
	fixture := decodeFixture(t)
	ids := deviceIDs(fixture)
	for _, id := range referencedDevices(fixture) {
		if !ids[id] {
			t.Errorf("unknown device %q", id)
		}
	}
}

func countDevices(devices []DeviceView) Counts {
	counts := Counts{Total: len(devices)}
	for _, device := range devices {
		if device.State == StateOnline {
			counts.Online++
		} else {
			counts.Away++
		}
		if device.New {
			counts.New++
		}
		if device.Type == "" || device.Type == TypeUnknown {
			counts.Unidentified++
		}
	}
	return counts
}

func TestFixtureCountsMatchDevices(t *testing.T) {
	devices := decodeFixture(t).Devices
	if got := countDevices(devices.Devices); got != devices.Counts {
		t.Fatalf("counts = %+v, devices give %+v", devices.Counts, got)
	}
}

// beats reports whether a fact is preferred to another of the same level.
func beats(fact, other Fact) bool {
	if other.Value == "" {
		return true
	}
	if rank, otherRank := sourceRank(fact.Source), sourceRank(other.Source); rank != otherRank {
		return rank < otherRank
	}
	if !fact.ObservedAt.Equal(other.ObservedAt) {
		return fact.ObservedAt.After(other.ObservedAt)
	}
	return fact.Port < other.Port
}

func sourceRank(source string) int {
	if index := slices.Index(SourcePrecedence, source); index >= 0 {
		return index
	}
	return len(SourcePrecedence)
}

// winner returns the value that LevelPrecedence picks for a field.
func winner(facts []Fact, field Field) string {
	for _, level := range LevelPrecedence {
		if level == LevelSuggested {
			break
		}
		var best Fact
		for _, fact := range facts {
			if fact.Field == field && fact.Level == level && beats(fact, best) {
				best = fact
			}
		}
		if best.Value != "" {
			return best.Value
		}
	}
	return ""
}

func resolved(device Device) map[Field]string {
	return map[Field]string{
		FieldName:     device.Name,
		FieldType:     string(device.Type),
		FieldModel:    device.Model,
		FieldVendor:   device.Vendor,
		FieldHostname: device.Hostname,
		FieldTags:     strings.Join(device.Tags, ","),
		FieldNote:     device.Note,
	}
}

func TestFixtureResolvedFieldsFollowFacts(t *testing.T) {
	fixture := decodeFixture(t)
	devices := append(slices.Clone(fixture.Devices.Devices), fixture.Device.Device)
	for _, device := range devices {
		for field, value := range resolved(device.Device) {
			if want := winner(device.Facts, field); value != want {
				t.Errorf("%s: %s = %q, facts give %q", device.ID, field, value, want)
			}
		}
	}
}

func TestFixturePresenceCoversItsPeriod(t *testing.T) {
	fixture := decodeFixture(t)
	cases := []struct {
		name    string
		devices []DeviceView
		days    int
	}{
		{"list", fixture.Devices.Devices, 7},
		{"one device", []DeviceView{fixture.Device.Device}, 30},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			for _, device := range testCase.devices {
				presence := device.Presence
				if len(presence.Blocks)*presence.BlockHours != testCase.days*24 || strings.Trim(presence.Blocks, "01") != "" {
					t.Errorf("%s: presence %+v does not cover %d days", device.ID, presence, testCase.days)
				}
			}
		})
	}
}

func TestFixtureHoldsOnlyFictionalAddresses(t *testing.T) {
	cases := []struct {
		name    string
		pattern string
		allowed []string
	}{
		{"IPv4", `\b(?:\d{1,3}\.){3}\d{1,3}\b`, []string{"192.168.50.", "192.168.60.", "127.0.0.", "0.0.0.0"}},
		// The documentation MAC block, with and without the private bit.
		{"MAC", `\b(?:[0-9a-f]{2}:){3,5}[0-9a-f]{2}\b`, []string{"00:00:5e", "02:00:5e"}},
	}
	text := string(readFixture(t))
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			for _, found := range regexp.MustCompile(testCase.pattern).FindAllString(text, -1) {
				if !slices.ContainsFunc(testCase.allowed, func(prefix string) bool { return strings.HasPrefix(found, prefix) }) {
					t.Errorf("%s is not a fictional address", found)
				}
			}
		})
	}
}

// fullMAC matches a whole MAC address wherever it sits in a string: separated
// by colons, hyphens or dots, or as 12 bare hex digits. A vendor prefix of
// three octets does not match.
var fullMAC = regexp.MustCompile(`(?i)(?:[0-9a-f]{2}[:-]){5}[0-9a-f]{2}|(?:[0-9a-f]{4}\.){2}[0-9a-f]{4}|[0-9a-f]{12}`)

func TestFullMACMatchesEverySpelling(t *testing.T) {
	cases := []struct {
		name, text string
		found      bool
	}{
		{"colons", "00:00:5e:00:53:01", true},
		{"hyphens in upper case", "00-00-5E-00-53-01", true},
		{"dots", "0000.5e00.5301", true},
		{"bare digits", "00005e005301", true},
		{"in a hostname", "speaker-00005E005301.local", true},
		{"in an advertised name", "Sensor [00:00:5e:00:53:01]", true},
		{"inside a longer identifier", "RINCON_00005E00530101400", true},
		{"vendor prefix", "00:00:5e", false},
		{"address and time", "192.168.50.21 at 13:19:00", false},
		{"short hex suffix", "nest-mini-5301.local", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := fullMAC.MatchString(testCase.text); got != testCase.found {
				t.Fatalf("MatchString(%q) = %v, want %v", testCase.text, got, testCase.found)
			}
		})
	}
}

func TestFixtureEnrichmentPayloadHoldsNoFullMAC(t *testing.T) {
	preview := decodeFixture(t).Scans.AI.Preview
	if preview == nil || len(preview.Devices) == 0 {
		t.Fatal("the fixture has no enrichment payload to check")
	}
	payload, err := json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	for _, found := range fullMAC.FindAllString(string(payload), -1) {
		t.Errorf("the enrichment payload holds the MAC address %s", found)
	}
}
