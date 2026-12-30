package enrich

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func TestStatusEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		release := h.holdAnswers()
		h.runNow(t)
		first := h.bus.events(model.EventAIStatus)[0].AI
		if first.Analysing == nil || !slices.Equal(first.Analysing.DeviceIDs, []string{"d1"}) || first.CallsToday != 1 {
			t.Errorf("status = %+v", first)
		}
		release()
		synctest.Wait()
		var statuses []model.EnrichmentStatus
		for _, event := range h.bus.events(model.EventDeviceChanged) {
			if event.DeviceID != "d1" {
				t.Errorf("event = %+v", event)
			}
			statuses = append(statuses, event.Device.Enrichment)
		}
		want := []model.EnrichmentStatus{model.EnrichmentQueued, model.EnrichmentAnalysing, model.EnrichmentSuggested}
		if !slices.Equal(statuses, want) {
			t.Errorf("device events = %v, want %v", statuses, want)
		}
		events := h.bus.events(model.EventAIStatus)
		last := events[len(events)-1].AI
		if last.Analysing != nil || last.Enriched != 1 || last.CLI != nil {
			t.Errorf("status = %+v", last)
		}
		for _, event := range events {
			if event.AI.Preview != nil {
				t.Error("a status event holds the preview")
			}
		}
	})
}

func TestTurningEnrichmentOffEmptiesTheQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		defer h.follow(t)()
		h.settings.set(func(s *fakeSettings) { s.value.Enabled = false })
		h.scanEnds()
		time.Sleep(DefaultSettle)
		synctest.Wait()
		h.expectStatus(t, "d1", "")
		h.expectRequests(t, 0)
		if got := h.status(t); got.Enabled || got.Waiting != 0 || got.Preview == nil {
			t.Errorf("status = %+v", got)
		}
	})
}

func TestStatusReportsFailures(t *testing.T) {
	for _, method := range []string{"Devices", "Enrichments", "AIRuns"} {
		h := newHarness(t)
		h.store.fail(method, errTest)
		if _, err := h.Status(t.Context()); !errors.Is(err, errTest) {
			t.Errorf("%s: err = %v", method, err)
		}
	}
	h := newHarness(t)
	h.settings.set(func(s *fakeSettings) { s.err = errTest })
	if _, err := h.Status(t.Context()); !errors.Is(err, errTest) {
		t.Errorf("err = %v", err)
	}
	if err := h.RunNow(t.Context()); !errors.Is(err, errTest) {
		t.Errorf("RunNow = %v", err)
	}
}

func TestStatusBetweenRuns(t *testing.T) {
	settled := []model.Fact{
		fact(model.FieldName, "TV", model.SourceMDNS, model.LevelStated),
		fact(model.FieldType, "tv", model.SourceUser, model.LevelYours),
	}
	suggested := append(slices.Clone(settled), fact(model.FieldModel, "X", model.SourceAI, model.LevelSuggested))
	for _, testCase := range []struct {
		name    string
		facts   []model.Fact
		state   model.Enrichment
		enabled bool
		want    model.EnrichmentStatus
	}{
		{"new", nil, model.Enrichment{}, true, model.EnrichmentQueued},
		{"stated name only", settled[:1], model.Enrichment{}, true, model.EnrichmentQueued},
		{"stated name and your type", settled, model.Enrichment{}, true, ""},
		{"changed", nil, model.Enrichment{EvidenceHash: "old", Status: model.EnrichmentDone}, true, model.EnrichmentQueued},
		{"answered", nil, model.Enrichment{EvidenceHash: "now", Status: model.EnrichmentDone}, true, model.EnrichmentDone},
		{"failed", nil, model.Enrichment{Status: model.EnrichmentFailed}, true, model.EnrichmentFailed},
		{"failed and settled since", settled, model.Enrichment{Status: model.EnrichmentFailed}, true, ""},
		{"left analysing", nil, model.Enrichment{Status: model.EnrichmentAnalysing}, true, model.EnrichmentQueued},
		{"queued and settled since", settled, model.Enrichment{EvidenceHash: "old", Status: model.EnrichmentQueued}, true, model.EnrichmentDone},
		{"queued with a suggestion", suggested, model.Enrichment{EvidenceHash: "old", Status: model.EnrichmentQueued}, true, model.EnrichmentSuggested},
		{"new while off", nil, model.Enrichment{}, false, ""},
		{"suggested while off", nil, model.Enrichment{EvidenceHash: "old", Status: model.EnrichmentSuggested}, false, model.EnrichmentSuggested},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			device := model.Device{EvidenceHash: "now", Facts: testCase.facts}
			if got := statusBetweenRuns(device, testCase.state, testCase.enabled); got != testCase.want {
				t.Errorf("status = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestNextDevicesOrder(t *testing.T) {
	at := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	devices := []model.Device{newDevice("new"), newDevice("late"), newDevice("early"), newDevice("failed"), newDevice("out")}
	known := states{
		"late":   {Status: model.EnrichmentQueued, UpdatedAt: at.Add(time.Hour)},
		"early":  {Status: model.EnrichmentQueued, UpdatedAt: at},
		"failed": {Status: model.EnrichmentFailed, UpdatedAt: at.Add(2 * time.Hour)},
	}
	var got []string
	for _, device := range nextDevices(devices, known, []string{"out"}) {
		got = append(got, device.ID)
	}
	if want := []string{"early", "late", "failed", "new"}; !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

// TestPreviewMatchesTheFixture builds the request of the API fixture from the
// fixture's own devices.
func TestPreviewMatchesTheFixture(t *testing.T) {
	raw, err := os.ReadFile("../model/testdata/api-fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Devices struct{ Devices []model.Device }
		Scans   struct{ AI model.AIStatus }
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, fixture.Devices.Devices...)
	for index := range h.store.devices {
		device := &h.store.devices[index]
		device.EvidenceHash = "now"
		state := model.Enrichment{DeviceID: device.ID, EvidenceHash: "now", Status: device.Enrichment, ProposedNames: []string{"Earlier"}}
		if device.Enrichment == model.EnrichmentQueued || device.Enrichment == model.EnrichmentFailed {
			state.EvidenceHash = ""
		}
		h.store.states[device.ID] = state
	}
	got, want := h.status(t), fixture.Scans.AI
	if got.Waiting != want.Waiting || got.Enriched != want.Enriched || got.SuggestionsWaiting != want.SuggestionsWaiting {
		t.Errorf("status = %+v, want %+v", got, want)
	}
	// The fixture shows every field. A preview never carries the rejected names.
	for index := range want.Preview.Devices {
		want.Preview.Devices[index].RejectedNames = nil
	}
	if first, second := withoutKeys(got.Preview), withoutKeys(want.Preview); !reflect.DeepEqual(first, second) {
		t.Errorf("preview =\n%+v, want\n%+v", first, second)
	}
}

// withoutKeys indexes the devices of a request by their first name.
func withoutKeys(request *model.EnrichRequest) map[string]model.EnrichDevice {
	result := map[string]model.EnrichDevice{}
	for _, device := range request.Devices {
		device.Key = ""
		result[device.Names[0].Value] = device
	}
	return result
}
