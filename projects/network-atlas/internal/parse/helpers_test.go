package parse

import (
	"reflect"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	testMAC    = "ac:39:3d:c6:ad:d4"
	testVendor = "Test Vendor"
	routerIP   = "192.168.1.1"
	displayIP  = "192.168.1.4"
)

var testTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// testCapture knows the vendor of testMAC only.
func testCapture() Capture {
	return Capture{Tier: model.TierSweep, At: testTime, File: "capture.txt", Vendor: func(mac string) string {
		if mac == testMAC {
			return testVendor
		}
		return ""
	}}
}

func equal(t *testing.T, name string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %#v\nwant %#v", name, got, want)
	}
}

// one returns the only observation.
func one(t *testing.T, observations []model.Observation) model.Observation {
	t.Helper()
	if len(observations) != 1 {
		t.Fatalf("got %d observations, want 1: %+v", len(observations), observations)
	}
	return observations[0]
}

// factValue is the value of the first fact about a field.
func factValue(seen model.Observation, field model.Field) string {
	for _, fact := range seen.Facts {
		if fact.Field == field {
			return fact.Value
		}
	}
	return ""
}

// checkFacts checks what every fact of a parser must carry.
func checkFacts(t *testing.T, observations []model.Observation) {
	t.Helper()
	for _, seen := range observations {
		if seen.Source == "" || seen.Tier == "" || seen.ObservedAt.IsZero() {
			t.Errorf("incomplete observation %+v", seen)
		}
		for _, fact := range seen.Facts {
			if fact.Source == "" || fact.Level == "" || fact.Value == "" || fact.ObservedAt.IsZero() {
				t.Errorf("incomplete fact %+v", fact)
			}
		}
	}
}
