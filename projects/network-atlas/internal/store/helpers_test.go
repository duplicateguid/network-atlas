package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	routerID  = "router"
	printerID = "printer"
	routerMAC = "00:00:5e:00:53:01"
	routerIP  = "192.168.50.1"
	unknownID = "nobody"
	probed    = "probed"
)

// testNow is the time the clock of a test store shows.
var testNow = time.Date(2026, 12, 29, 13, 30, 0, 123456789, time.UTC)

func testClock() time.Time { return testNow }

func openAt(t *testing.T, path string, options ...Option) *Store {
	t.Helper()
	s, err := Open(t.Context(), path, append([]Option{WithClock(testClock)}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func openTest(t *testing.T) *Store {
	t.Helper()
	return openAt(t, filepath.Join(t.TempDir(), FileName))
}

func stated(field model.Field, value string) model.Fact {
	return model.Fact{
		Field: field, Value: value, Source: model.SourceMDNS, Level: model.LevelStated, ObservedAt: testNow,
	}
}

func suggested(field model.Field, value string) model.Fact {
	return model.Fact{
		Field: field, Value: value, Source: model.SourceAI, Level: model.LevelSuggested, ObservedAt: testNow,
		Suggestion: &model.Suggestion{CLI: "claude", Model: "haiku", Confidence: model.ConfidenceMedium},
	}
}

func router(facts ...model.Fact) model.Device {
	return model.Device{
		ID: routerID, MAC: routerMAC, Gateway: true, State: model.StateOnline, Reach: model.ReachAnswered,
		FirstSeen: testNow.Add(-time.Hour), LastSeen: testNow, LastSeenBy: []string{model.SourceNmap},
		Addresses: []model.Address{
			{IP: "192.168.50.9", Family: model.FamilyIPv4},
			{IP: routerIP, Family: model.FamilyIPv4, Interface: "eth0", Current: true, LastSeen: testNow},
		},
		Facts: facts,
	}
}

func printer(facts ...model.Fact) model.Device {
	return model.Device{ID: printerID, State: model.StateOnline, FirstSeen: testNow, LastSeen: testNow, Facts: facts}
}

func sightingOf(id string, at time.Time) model.Sighting {
	return model.Sighting{
		DeviceID: id, At: at, Tier: model.TierSweep, Source: model.SourceNmap, Address: routerIP,
		Reach: model.ReachAnswered,
	}
}

func evidenceAt(at time.Time, text string) model.Evidence {
	return model.Evidence{Source: model.SourceMDNS, Tier: model.TierSweep, ObservedAt: at, Text: text}
}

func apply(t *testing.T, s *Store, update model.Update) []model.Change {
	t.Helper()
	changes, err := s.Apply(t.Context(), update)
	if err != nil {
		t.Fatal(err)
	}
	return changes
}

func applyDevices(t *testing.T, s *Store, devices ...model.Device) {
	t.Helper()
	apply(t, s, model.Update{Devices: devices})
}

func deviceOf(t *testing.T, s *Store, id string) model.Device {
	t.Helper()
	device, err := s.Device(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return device
}

// must runs a method that only returns an error.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// read calls a method that takes a filter.
func read[F, T any](t *testing.T, method func(context.Context, F) (T, error), filter F) T {
	t.Helper()
	result, err := method(t.Context(), filter)
	must(t, err)
	return result
}

func wantEqual(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %+v\nwant %+v", what, got, want)
	}
}

func wantError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("error = %v, want %v", got, want)
	}
}

func factOf(t *testing.T, device model.Device, field model.Field, level model.Level) model.Fact {
	t.Helper()
	for _, fact := range device.Facts {
		if fact.Field == field && fact.Level == level {
			return fact
		}
	}
	t.Fatalf("%s has no %s fact about %s: %+v", device.ID, level, field, device.Facts)
	return model.Fact{}
}
