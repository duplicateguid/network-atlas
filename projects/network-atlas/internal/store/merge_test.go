package store

import (
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// mergeFixture stores a router, and a printer that has everything a device can
// have.
func mergeFixture(t *testing.T) *Store {
	t.Helper()
	s := openTest(t)
	apply(t, s, model.Update{
		Devices: []model.Device{router(), printer(stated(model.FieldModel, "left behind"))},
		Sightings: []model.Sighting{
			sightingOf(routerID, testNow), sightingOf(printerID, testNow), sightingOf(printerID, testNow.Add(-time.Hour)),
		},
		Changes: []model.Change{{At: testNow, Kind: model.ChangeJoined, DeviceID: printerID}},
		Evidence: map[string][]model.Evidence{printerID: {
			evidenceAt(testNow, "printer mdns"), {Source: model.SourceUPnP, ObservedAt: testNow, Text: "printer upnp"},
		}},
	})
	name, note, known := "Printer", "By the door", true
	_, err := s.EditDevice(t.Context(), printerID, model.DeviceEdit{Name: &name, Note: &note, Known: &known}, testNow)
	must(t, err)
	must(t, s.AddSuggestions(t.Context(), printerID,
		[]model.Fact{suggested(model.FieldType, "printer"), suggested(model.FieldModel, "LBP")}))
	must(t, s.SaveEnrichments(t.Context(),
		[]model.Enrichment{{DeviceID: printerID, EvidenceHash: "p", Status: model.EnrichmentSuggested}}))
	return s
}

func TestMergeMovesEverythingTheSurvivorLacks(t *testing.T) {
	s := mergeFixture(t)
	survivor := router()
	apply(t, s, model.Update{Devices: []model.Device{survivor}, Merged: map[string]string{printerID: routerID}})
	_, err := s.Device(t.Context(), printerID)
	wantError(t, err, model.ErrNotFound)

	got := deviceOf(t, s, routerID)
	if got.Name != "Printer" || got.Note != "By the door" || !got.Known || got.Model != "" ||
		got.Enrichment != model.EnrichmentSuggested {
		t.Errorf("survivor = %+v", got)
	}
	factOf(t, got, model.FieldType, model.LevelSuggested)
	factOf(t, got, model.FieldModel, model.LevelSuggested)
	if evidence := read(t, s.Evidence, routerID); len(evidence) != 2 {
		t.Errorf("evidence = %+v", evidence)
	}
	// The two sightings at testNow are the same one after the merge.
	if sightings := read(t, s.Sightings, model.SightingFilter{DeviceID: routerID}); len(sightings) != 2 {
		t.Errorf("sightings = %+v", sightings)
	}
	changes := read(t, s.Changes, model.ChangeFilter{})
	if len(changes) != 3 {
		t.Errorf("%d changes, want the join and two edits", len(changes))
	}
	for _, change := range changes {
		if change.DeviceID != routerID || change.DeviceName != "Printer" {
			t.Errorf("change = %+v", change)
		}
	}
}

func TestMergeLeavesWhatTheSurvivorHas(t *testing.T) {
	s := mergeFixture(t)
	name := "Gateway"
	_, err := s.EditDevice(t.Context(), routerID, model.DeviceEdit{Name: &name}, testNow)
	must(t, err)
	must(t, s.AddSuggestions(t.Context(), routerID, []model.Fact{suggested(model.FieldType, "router")}))
	must(t, s.SaveEnrichments(t.Context(),
		[]model.Enrichment{{DeviceID: routerID, EvidenceHash: "r", Status: model.EnrichmentQueued}}))
	apply(t, s, model.Update{
		Evidence: map[string][]model.Evidence{routerID: {evidenceAt(testNow.Add(-time.Hour), "router mdns")}},
	})
	apply(t, s, model.Update{Devices: []model.Device{router()}, Merged: map[string]string{printerID: routerID}})

	got := deviceOf(t, s, routerID)
	if got.Name != name || got.Note != "By the door" || !got.Known {
		t.Errorf("survivor = %+v", got)
	}
	if offer := factOf(t, got, model.FieldType, model.LevelSuggested); offer.Value != "router" {
		t.Errorf("suggestion = %+v", offer)
	}
	evidence := read(t, s.Evidence, routerID)
	if len(evidence) != 2 || evidence[0].Text != "router mdns" || evidence[1].Text != "printer upnp" {
		t.Errorf("evidence = %+v", evidence)
	}
	states, err := s.Enrichments(t.Context())
	must(t, err)
	if len(states) != 1 || states[0].EvidenceHash != "r" {
		t.Errorf("enrichments = %+v", states)
	}
}

// A device without a MAC is found, then matched to one that takes its MAC, and
// that one is merged on: rows naming any of them reach the last survivor.
func TestMergeChainRedirectsTheUpdate(t *testing.T) {
	s := mergeFixture(t)
	const middleID = "middle"
	middle := model.Device{ID: middleID, MAC: routerMAC}
	changes := apply(t, s, model.Update{
		Devices:   []model.Device{middle, router()},
		Merged:    map[string]string{printerID: middleID, middleID: routerID},
		Sightings: []model.Sighting{sightingOf(printerID, testNow.Add(time.Minute))},
		Changes:   []model.Change{{At: testNow, Kind: model.ChangeCameBack, DeviceID: middleID}},
		Evidence:  map[string][]model.Evidence{printerID: {evidenceAt(testNow.Add(time.Minute), "newest")}},
	})
	if len(changes) != 1 || changes[0].DeviceID != routerID {
		t.Errorf("changes = %+v", changes)
	}
	devices, err := s.Devices(t.Context())
	must(t, err)
	if len(devices) != 1 || devices[0].MAC != routerMAC {
		t.Errorf("devices = %+v", devices)
	}
	if got := read(t, s.Evidence, routerID); got[0].Text != "newest" {
		t.Errorf("evidence = %+v", got)
	}
	if got := read(t, s.Sightings, model.SightingFilter{Since: testNow.Add(time.Second)}); len(got) != 1 || got[0].DeviceID != routerID {
		t.Errorf("sightings = %+v", got)
	}
}

// Map order must not decide which evidence a merge keeps.
func TestMergeKeepsTheEvidenceOfTheSurvivor(t *testing.T) {
	const firstOld, lastOld = "a-old", "z-old"
	for range 20 {
		s := openTest(t)
		apply(t, s, model.Update{
			Devices: []model.Device{router(), {ID: firstOld}, {ID: lastOld}},
			Merged:  map[string]string{firstOld: routerID, lastOld: routerID},
			Evidence: map[string][]model.Evidence{
				lastOld:  {evidenceAt(testNow, "last old"), {Source: model.SourceUPnP, ObservedAt: testNow, Text: "last old"}},
				routerID: {evidenceAt(testNow, "survivor")},
				firstOld: {
					evidenceAt(testNow, "first old"), {Source: model.SourceUPnP, ObservedAt: testNow, Text: "first old"},
				},
			},
		})
		got := read(t, s.Evidence, routerID)
		if len(got) != 2 || got[0].Text != "survivor" || got[1].Text != "first old" {
			t.Fatalf("evidence = %+v", got)
		}
	}
}

// The survivor's evidence may have been stored before the merge is applied.
func TestLaterMergeKeepsTheStoredEvidenceOfTheSurvivor(t *testing.T) {
	const survivorText, oldText = "survivor", "old"
	for name, test := range map[string]struct {
		observed time.Time
		want     string
	}{
		"older":            {testNow.Add(-time.Minute), survivorText},
		"at the same time": {testNow, survivorText},
		"newer":            {testNow.Add(time.Minute), oldText},
	} {
		t.Run(name, func(t *testing.T) {
			s := openTest(t)
			apply(t, s, model.Update{
				Devices:  []model.Device{router(), printer()},
				Evidence: map[string][]model.Evidence{routerID: {evidenceAt(testNow, survivorText)}},
			})
			apply(t, s, model.Update{
				Merged:   map[string]string{printerID: routerID},
				Evidence: map[string][]model.Evidence{printerID: {evidenceAt(test.observed, oldText)}},
			})
			got := read(t, s.Evidence, routerID)
			if len(got) != 1 || got[0].Text != test.want {
				t.Errorf("evidence = %+v, want %q", got, test.want)
			}
		})
	}
}
