package model

import (
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// declaredValues maps each named string type of the package to the values of
// its constants, read from the source so that a new constant needs no change
// here.
func declaredValues(t *testing.T) map[string][]string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	values := map[string][]string{}
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, declaration := range parsed.Decls {
			addConstants(t, values, declaration)
		}
	}
	return values
}

func addConstants(t *testing.T, values map[string][]string, declaration ast.Decl) {
	t.Helper()
	general, ok := declaration.(*ast.GenDecl)
	if !ok || general.Tok != token.CONST {
		return
	}
	for _, spec := range general.Specs {
		constant := spec.(*ast.ValueSpec)
		typeName, typed := constant.Type.(*ast.Ident)
		if !typed {
			continue
		}
		for _, value := range constant.Values {
			literal, ok := value.(*ast.BasicLit)
			if !ok {
				continue
			}
			text, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatal(err)
			}
			values[typeName.Name] = append(values[typeName.Name], text)
		}
	}
}

// undeclared lists the values of enum types under value that no constant of
// their type declares.
func undeclared(declared map[string][]string, value reflect.Value) []string {
	var result []string
	switch value.Kind() {
	case reflect.Pointer:
		if !value.IsNil() {
			return undeclared(declared, value.Elem())
		}
	case reflect.Slice:
		for index := range value.Len() {
			result = append(result, undeclared(declared, value.Index(index))...)
		}
	case reflect.Map:
		for _, key := range value.MapKeys() {
			result = append(result, undeclared(declared, value.MapIndex(key))...)
		}
	case reflect.Struct:
		for index := range value.NumField() {
			if value.Type().Field(index).IsExported() {
				result = append(result, undeclared(declared, value.Field(index))...)
			}
		}
	case reflect.String:
		allowed, enum := declared[value.Type().Name()]
		if enum && value.String() != "" && !slices.Contains(allowed, value.String()) {
			result = append(result, value.Type().Name()+" "+strconv.Quote(value.String()))
		}
	default:
	}
	return result
}

func TestFixtureUsesDeclaredEnumValues(t *testing.T) {
	declared := declaredValues(t)
	for _, found := range undeclared(declared, reflect.ValueOf(decodeFixture(t))) {
		t.Errorf("no constant declares %s", found)
	}
	if got := undeclared(declared, reflect.ValueOf(Change{Kind: "renamed"})); len(got) != 1 {
		t.Errorf("undeclared = %v, want the unknown kind", got)
	}
}

// presencePercent works out Presence.Percent from its blocks.
func presencePercent(presence Presence, firstSeen time.Time) int {
	length := time.Duration(presence.BlockHours) * time.Hour
	seen, total := 0, 0
	for index, block := range presence.Blocks {
		if !presence.Start.Add(length * time.Duration(index+1)).After(firstSeen) {
			continue
		}
		total++
		if block == '1' {
			seen++
		}
	}
	return int(math.Round(100 * float64(seen) / float64(total)))
}

func TestFixturePresencePercentFollowsBlocks(t *testing.T) {
	fixture := decodeFixture(t)
	detail := fixture.Device.Device
	for _, device := range append(slices.Clone(fixture.Devices.Devices), detail) {
		if want := presencePercent(device.Presence, device.FirstSeen); device.Presence.Percent != want {
			t.Errorf("%s: percent = %d, blocks give %d", device.ID, device.Presence.Percent, want)
		}
		if device.ID == detail.ID && !strings.HasSuffix(detail.Presence.Blocks, device.Presence.Blocks) {
			t.Errorf("%s: the two periods disagree", device.ID)
		}
	}
}

func TestFixtureFactsFollowFirstSeen(t *testing.T) {
	for _, device := range decodeFixture(t).Devices.Devices {
		for _, fact := range device.Facts {
			if fact.ObservedAt.Before(device.FirstSeen) {
				t.Errorf("%s: %s observed before the device was first seen", device.ID, fact.ID)
			}
		}
	}
}

func TestFixtureEnrichmentAgrees(t *testing.T) {
	fixture := decodeFixture(t)
	queued, enriched, failed := 0, 0, 0
	var analysing []string
	for _, device := range fixture.Devices.Devices {
		switch device.Enrichment {
		case EnrichmentQueued:
			queued++
		case EnrichmentAnalysing:
			analysing = append(analysing, device.ID)
		case EnrichmentSuggested, EnrichmentDone:
			enriched++
		case EnrichmentFailed:
			failed++
		}
	}
	status := fixture.Devices.AI
	if queued != status.Waiting || enriched != status.Enriched || len(fixture.Scans.AI.Preview.Devices) != queued+failed {
		t.Errorf("%d queued and %d enriched do not match the AI status", queued, enriched)
	}
	if status.Analysing == nil || !slices.Equal(status.Analysing.DeviceIDs, analysing) {
		t.Errorf("analysing = %+v, devices give %v", status.Analysing, analysing)
	}
	scans := fixture.Scans.AI
	scans.Preview = nil
	if !reflect.DeepEqual(status, scans) {
		t.Errorf("the devices and scans views disagree:\n%+v\n%+v", status, scans)
	}
}

func TestFixtureSendsNoProcessNamesOrOtherFacts(t *testing.T) {
	fixture := decodeFixture(t)
	var processes []string
	for _, device := range fixture.Devices.Devices {
		for _, service := range device.Services {
			if service.Source == SourceSockets {
				processes = append(processes, service.Name)
			}
		}
	}
	sent := []Field{FieldModel, FieldUPnPType, FieldSSHBanner, FieldHTTPTitle, FieldHTTPServer, FieldTLSSubject}
	for _, device := range fixture.Scans.AI.Preview.Devices {
		for _, name := range device.Services {
			if slices.Contains(processes, name) {
				t.Errorf("%s: %s is a process name", device.Key, name)
			}
		}
		for _, probe := range device.Probes {
			field, _, _ := strings.Cut(probe.Value, ":")
			if !slices.Contains(sent, Field(field)) {
				t.Errorf("%s: probe %q is not a field that may be sent", device.Key, probe.Value)
			}
		}
	}
}
