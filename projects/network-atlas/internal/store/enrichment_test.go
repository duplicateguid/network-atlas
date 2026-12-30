package store

import (
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func TestAddSuggestionsReplacesByField(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router(stated(model.FieldName, "Gateway")))
	add := func(fact model.Fact) model.Fact {
		t.Helper()
		must(t, s.AddSuggestions(t.Context(), routerID, []model.Fact{fact}))
		device := deviceOf(t, s, routerID)
		if len(device.Facts) != 2 || device.Name != "Gateway" || device.Model != "" {
			t.Errorf("device = %+v", device)
		}
		return factOf(t, device, model.FieldModel, model.LevelSuggested)
	}
	misfiled := suggested(model.FieldModel, "Pro 6")
	misfiled.Level = model.LevelYours
	first := add(misfiled)
	want := suggested(model.FieldModel, "Pro 6")
	want.ID = first.ID
	wantEqual(t, "suggestion", first, want)

	repeated := suggested(model.FieldModel, "Pro 6")
	repeated.ObservedAt = testNow.Add(time.Hour)
	if again := add(repeated); again.ID != first.ID || !again.ObservedAt.Equal(repeated.ObservedAt) {
		t.Errorf("the same suggestion again: %+v", again)
	}
	second := add(suggested(model.FieldModel, "Pro 7"))
	if second.ID == first.ID {
		t.Error("a new value kept the ID")
	}
	if back := add(suggested(model.FieldModel, "Pro 6")); back.ID == first.ID || back.ID == second.ID {
		t.Error("an ID was used again")
	}
	_, err := s.ResolveSuggestion(t.Context(), routerID, first.ID, model.SuggestionAccept, testNow)
	wantError(t, err, model.ErrNotFound)
}

func TestAddSuggestionsFails(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router())
	good := suggested(model.FieldName, "Gateway")
	wantError(t, s.AddSuggestions(t.Context(), unknownID, []model.Fact{good}), model.ErrNotFound)
	for _, bad := range []model.Fact{suggested(model.FieldName, ""), suggested("", "value")} {
		wantError(t, s.AddSuggestions(t.Context(), routerID, []model.Fact{good, bad}), model.ErrInvalid)
	}
	if facts := deviceOf(t, s, routerID).Facts; len(facts) != 0 {
		t.Errorf("part of a refused call was kept: %+v", facts)
	}
}

func TestResolveSuggestion(t *testing.T) {
	for name, test := range map[string]struct {
		action model.SuggestionAction
		want   string
		edits  int
	}{
		"accept":  {model.SuggestionAccept, "Hallway", 1},
		"dismiss": {model.SuggestionDismiss, "Gateway", 0},
	} {
		t.Run(name, func(t *testing.T) {
			s := openTest(t)
			applyDevices(t, s, router(stated(model.FieldName, "Gateway")))
			must(t, s.AddSuggestions(t.Context(), routerID, []model.Fact{suggested(model.FieldName, "Hallway")}))
			must(t, s.SaveEnrichments(t.Context(),
				[]model.Enrichment{{DeviceID: routerID, Status: model.EnrichmentSuggested}}))
			offer := factOf(t, deviceOf(t, s, routerID), model.FieldName, model.LevelSuggested)
			got, err := s.ResolveSuggestion(t.Context(), routerID, offer.ID, test.action, testNow)
			must(t, err)
			wantEqual(t, "returned device", got, deviceOf(t, s, routerID))
			if got.Name != test.want || got.Enrichment != model.EnrichmentDone {
				t.Errorf("device = %+v", got)
			}
			changes := read(t, s.Changes, model.ChangeFilter{Kinds: []model.ChangeKind{model.ChangeEdited}})
			if len(changes) != test.edits {
				t.Fatalf("changes = %+v", changes)
			}
			if test.edits > 0 && (changes[0].From != "Gateway" || changes[0].To != test.want) {
				t.Errorf("change = %+v", changes[0])
			}
			_, err = s.ResolveSuggestion(t.Context(), routerID, offer.ID, test.action, testNow)
			wantError(t, err, model.ErrNotFound)
		})
	}
}

func TestResolveSuggestionFails(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router(stated(model.FieldName, "Gateway")), printer())
	must(t, s.AddSuggestions(t.Context(), routerID, []model.Fact{suggested(model.FieldModel, "Pro 6")}))
	device := deviceOf(t, s, routerID)
	offer := factOf(t, device, model.FieldModel, model.LevelSuggested).ID
	for name, test := range map[string]struct {
		device, fact string
		action       model.SuggestionAction
		want         error
	}{
		"unknown device":   {unknownID, offer, model.SuggestionAccept, model.ErrNotFound},
		"other device":     {printerID, offer, model.SuggestionAccept, model.ErrNotFound},
		"unknown fact":     {routerID, "x", model.SuggestionAccept, model.ErrNotFound},
		"not a suggestion": {routerID, factOf(t, device, model.FieldName, model.LevelStated).ID, model.SuggestionDismiss, model.ErrNotFound},
		"unknown action":   {routerID, offer, "ponder", model.ErrInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := s.ResolveSuggestion(t.Context(), test.device, test.fact, test.action, testNow)
			wantError(t, err, test.want)
		})
	}
	wantEqual(t, "device", deviceOf(t, s, routerID), device)
}

func TestClearSuggestions(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router(stated(model.FieldName, "Gateway")), printer())
	must(t, s.AddSuggestions(t.Context(), routerID,
		[]model.Fact{suggested(model.FieldModel, "a"), suggested(model.FieldType, "b")}))
	must(t, s.AddSuggestions(t.Context(), printerID, []model.Fact{suggested(model.FieldModel, "c")}))
	for _, want := range []int{3, 0} {
		count, err := s.ClearSuggestions(t.Context())
		must(t, err)
		if count != want {
			t.Errorf("cleared %d, want %d", count, want)
		}
	}
	if facts := deviceOf(t, s, routerID).Facts; len(facts) != 1 {
		t.Errorf("facts = %+v", facts)
	}
}

func TestEnrichments(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router(), printer())
	state := model.Enrichment{
		DeviceID: routerID, EvidenceHash: "hash", Status: model.EnrichmentFailed, UpdatedAt: testNow, Error: "exit 1",
	}
	other := model.Enrichment{DeviceID: printerID, Status: model.EnrichmentQueued}
	must(t, s.SaveEnrichments(t.Context(), []model.Enrichment{state, other}))
	state.Status, state.Error = model.EnrichmentAnalysing, ""
	must(t, s.SaveEnrichments(t.Context(), []model.Enrichment{state}))
	lost := model.Enrichment{DeviceID: unknownID}
	wantError(t, s.SaveEnrichments(t.Context(), []model.Enrichment{{DeviceID: routerID}, lost}), model.ErrNotFound)

	got, err := s.Enrichments(t.Context())
	must(t, err)
	wantEqual(t, "states", got, []model.Enrichment{other, state})
	if status := deviceOf(t, s, routerID).Enrichment; status != model.EnrichmentAnalysing {
		t.Errorf("status = %q", status)
	}
}

func TestSuggestedWithoutASuggestionIsDone(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router())
	must(t, s.SaveEnrichments(t.Context(), []model.Enrichment{{DeviceID: routerID, Status: model.EnrichmentSuggested}}))
	want := func(status model.EnrichmentStatus) {
		t.Helper()
		states, err := s.Enrichments(t.Context())
		must(t, err)
		if got := deviceOf(t, s, routerID).Enrichment; got != status || states[0].Status != status {
			t.Errorf("device says %q and the state %q, want %q", got, states[0].Status, status)
		}
	}
	want(model.EnrichmentDone)
	must(t, s.AddSuggestions(t.Context(), routerID, []model.Fact{suggested(model.FieldName, "Gateway")}))
	want(model.EnrichmentSuggested)
}

func TestAIRuns(t *testing.T) {
	s := openTest(t)
	wantError(t, s.SaveAIRun(t.Context(), model.AIRun{}), model.ErrInvalid)
	early := model.AIRun{ID: "early", SentAt: testNow.Add(-time.Hour), DeviceIDs: []string{}, Calls: 1}
	late := model.AIRun{ID: "late", SentAt: testNow, CLI: "claude", Model: "haiku", DeviceIDs: []string{routerID}, Calls: 1}
	must(t, s.SaveAIRun(t.Context(), late))
	must(t, s.SaveAIRun(t.Context(), early))
	late.FinishedAt, late.Calls, late.Error = testNow.Add(time.Second), 2, "exit 1"
	must(t, s.SaveAIRun(t.Context(), late))
	wantEqual(t, "every run", read(t, s.AIRuns, time.Time{}), []model.AIRun{late, early})
	wantEqual(t, "runs from a time on", read(t, s.AIRuns, testNow), []model.AIRun{late})
}
