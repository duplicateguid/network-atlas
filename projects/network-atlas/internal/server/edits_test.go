package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	editedPath     = "/api/devices/d3"
	suggestionPath = "/api/devices/d5/suggestions/f25"
	acceptBody     = `{"action":"accept"}`
)

// editing is a handler over the fixture, with the events that it publishes.
type editing struct {
	fakes
	h      *handler
	events <-chan model.Event
	log    *bytes.Buffer
}

func newEditing(t *testing.T) editing {
	t.Helper()
	data := loadFixture(t)
	fake := newFakes(data)
	h, log := newTestHandler(t, data, fake)
	return editing{fakes: fake, h: h, events: h.backend.Events.Subscribe(t.Context()), log: log}
}

// sendFor sends a request of the page and reads the answer.
func sendFor[T any](t *testing.T, e editing, method, target, body string) T {
	t.Helper()
	var answer T
	recorder := send(t, e.h, pageRequest(method, target, body), http.StatusOK)
	if err := json.Unmarshal(recorder.Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	return answer
}

// published takes the events so far. Publishing does not wait, so they are all
// there once a request is answered.
func (e editing) published() []model.Event {
	var result []model.Event
	for {
		select {
		case event := <-e.events:
			result = append(result, event)
		default:
			return result
		}
	}
}

func (e editing) expectEvents(t *testing.T, want ...model.EventType) []model.Event {
	t.Helper()
	events := e.published()
	var got []model.EventType
	for _, event := range events {
		got = append(got, event.Type)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("published %v, want %v", got, want)
	}
	return events
}

func TestEditDevice(t *testing.T) {
	e := newEditing(t)
	answer := sendFor[model.DeviceResponse](t, e, http.MethodPatch, editedPath,
		`{"name":" Study Desktop ","type":"computer","tags":["office"," desk","office"],"note":"","known":true}`)
	device := answer.Device
	if device.Name != "Study Desktop" || device.Type != model.TypeComputer || device.Note != "" || !device.Known || device.New {
		t.Errorf("answered %+v", device)
	}
	if want := []string{"office", "desk"}; !reflect.DeepEqual(device.Tags, want) {
		t.Errorf("tags %q", device.Tags)
	}
	if answer.Network.Host.Hostname == "" || len(answer.History) == 0 {
		t.Error("the answer is not a whole DeviceResponse")
	}
	events := e.expectEvents(t, model.EventDeviceChanged, model.EventChangeRecorded)
	if change := events[1].Change; events[1].DeviceID != "d3" || change.To != "Study Desktop" {
		t.Errorf("published %+v", change)
	}
	event := events[0]
	if event.DeviceID != "d3" || !reflect.DeepEqual(*event.Device, e.store.devices[2]) {
		t.Errorf("published %+v", event)
	}
}

func TestEditDeviceLeavesOutWhatIsNotSent(t *testing.T) {
	e := newEditing(t)
	sendFor[model.DeviceResponse](t, e, http.MethodPatch, editedPath, `{"known":false,"tags":[]}`)
	edit := e.store.edits[0]
	if edit.Name != nil || edit.Type != nil || edit.Note != nil || *edit.Known || edit.Tags == nil || len(*edit.Tags) != 0 {
		t.Errorf("stored %+v", edit)
	}
}

func TestEditDeviceModel(t *testing.T) {
	for name, test := range map[string]struct{ body, want string }{
		"trimmed": {`{"model":"  NUC 13 Pro "}`, "NUC 13 Pro"},
		"cleared": {`{"model":"   "}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEditing(t)
			answer := sendFor[model.DeviceResponse](t, e, http.MethodPatch, editedPath, test.body)
			if edit := e.store.edits[0]; edit.Model == nil || *edit.Model != test.want || answer.Device.Model != test.want {
				t.Errorf("stored %+v, answered model %q", edit, answer.Device.Model)
			}
		})
	}
}

func TestTagsThatCannotBeStored(t *testing.T) {
	for _, tags := range []string{`["a,b"]`, `[","]`, `["ok",""]`, `[" "]`} {
		e := newEditing(t)
		recorder := send(t, e.h, pageRequest(http.MethodPatch, editedPath, `{"tags":`+tags+`}`), http.StatusBadRequest)
		expectError(t, recorder, model.ErrInvalid)
		if len(e.store.edits) != 0 {
			t.Errorf("%s was stored", tags)
		}
	}
}

// The remover publishes the event itself, so the route must not. The fake one
// publishes nothing.
func TestForgetDevice(t *testing.T) {
	e := newEditing(t)
	if recorder := send(t, e.h, pageRequest(http.MethodDelete, editedPath, ""), http.StatusNoContent); recorder.Body.Len() != 0 {
		t.Errorf("answered %q", recorder.Body)
	}
	e.expectEvents(t)
	send(t, e.h, pageRequest(http.MethodGet, editedPath, ""), http.StatusNotFound)
}

func TestDecideSuggestion(t *testing.T) {
	for action, accepted := range map[model.SuggestionAction]bool{model.SuggestionAccept: true, model.SuggestionDismiss: false} {
		e := newEditing(t)
		answer := sendFor[model.DeviceResponse](t, e, http.MethodPost, suggestionPath, `{"action":"`+string(action)+`"}`)
		if (answer.Device.Name == "Intel NUC") != accepted {
			t.Errorf("%s: name %q", action, answer.Device.Name)
		}
		want := []model.EventType{model.EventDeviceChanged, model.EventAIStatus}
		if accepted {
			want = slices.Insert(want, 1, model.EventChangeRecorded)
		}
		events := e.expectEvents(t, want...)
		for _, fact := range events[0].Device.Facts {
			if isSuggested(fact) {
				t.Errorf("%s: published the suggestion %+v", action, fact)
			}
		}
		if status := events[len(events)-1].AI; status.CLI != nil || status.Preview != nil {
			t.Errorf("%s: published %+v", action, status)
		}
	}
}

func TestClearSuggestions(t *testing.T) {
	e := newEditing(t)
	if answer := sendFor[model.ClearedSuggestions](t, e, http.MethodDelete, "/api/suggestions", ""); answer.Cleared != 1 {
		t.Errorf("cleared %d", answer.Cleared)
	}
	if events := e.expectEvents(t, model.EventDeviceChanged, model.EventAIStatus); events[0].DeviceID != "d5" {
		t.Errorf("published %+v", events[0])
	}
}

func TestEditsThatFail(t *testing.T) {
	const secret = "disk I/O error at /home/demo"
	failure := errors.New(secret)
	fail := func(method string) func(editing) { return func(e editing) { e.store.failures[method] = failure } }
	for _, test := range []struct {
		name, method, target, body string
		prepare                    func(editing)
		status                     int
	}{
		{"unknown device", http.MethodPatch, "/api/devices/nope", `{}`, nil, http.StatusNotFound},
		{"unknown device to forget", http.MethodDelete, "/api/devices/nope", "", nil, http.StatusNotFound},
		{"unknown suggestion", http.MethodPost, "/api/devices/d5/suggestions/f1", acceptBody, nil, http.StatusNotFound},
		{"unknown action", http.MethodPost, suggestionPath, `{"action":"maybe"}`, nil, http.StatusBadRequest},
		{"edit", http.MethodPatch, editedPath, `{}`, fail("EditDevice"), http.StatusInternalServerError},
		{"forget", http.MethodDelete, editedPath, "", fail("DeleteDevice"), http.StatusInternalServerError},
		{"read before clearing", http.MethodDelete, "/api/suggestions", "", fail("Devices"), http.StatusInternalServerError},
		{"clear", http.MethodDelete, "/api/suggestions", "", fail("ClearSuggestions"), http.StatusInternalServerError},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := newEditing(t)
			if test.prepare != nil {
				test.prepare(e)
			}
			recorder := send(t, e.h, pageRequest(test.method, test.target, test.body), test.status)
			if strings.Contains(recorder.Body.String(), secret) {
				t.Errorf("sent %q", recorder.Body)
			}
			if (test.status == http.StatusInternalServerError) != strings.Contains(e.log.String(), secret) {
				t.Errorf("logged %q", e.log.String())
			}
			e.expectEvents(t)
		})
	}
}

// An edit is stored by the time that its event cannot be made.
func TestEventsThatCannotBeMade(t *testing.T) {
	e := newEditing(t)
	e.store.failures["Device"] = errors.New("locked")
	e.queue.failure = errors.New("no status")
	sendFor[model.ClearedSuggestions](t, e, http.MethodDelete, "/api/suggestions", "")
	e.expectEvents(t)
	if logged := e.log.String(); !strings.Contains(logged, "locked") || !strings.Contains(logged, "no status") {
		t.Errorf("logged %q", logged)
	}
}

// A device can be merged away between an edit and its event.
func TestADeviceThatIsGoneIsNotPublished(t *testing.T) {
	e := newEditing(t)
	e.h.publishDevice(t.Context(), "gone")
	e.expectEvents(t)
	if e.log.String() != "" {
		t.Errorf("logged %q", e.log.String())
	}
}

func TestOlderEditsAreNotPublishedAgain(t *testing.T) {
	e := newEditing(t)
	e.store.record("d3", e.h.now().Add(-time.Minute), "before")
	sendFor[model.DeviceResponse](t, e, http.MethodPatch, editedPath, `{"known":true}`)
	e.expectEvents(t, model.EventDeviceChanged)
}

// The edit is stored by then, so its events follow a client that has left.
func TestEventsOutliveTheClient(t *testing.T) {
	e := newEditing(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	at := e.h.now()
	e.store.record("d3", at, "Desk")
	e.h.publishDevice(ctx, "d3")
	e.h.publishEdits(ctx, "d3", at)
	e.expectEvents(t, model.EventDeviceChanged, model.EventChangeRecorded)
}

func TestChangesThatCannotBeRead(t *testing.T) {
	e := newEditing(t)
	e.store.failures["History"] = errors.New("locked")
	e.h.publishEdits(t.Context(), "d3", e.h.now())
	e.expectEvents(t)
	if !strings.Contains(e.log.String(), "locked") {
		t.Errorf("logged %q", e.log)
	}
}

// lockedBus fails a test that publishes without the editing lock.
type lockedBus struct {
	model.EventBus
	check func()
}

func (b lockedBus) Publish(event model.Event) {
	b.check()
	b.EventBus.Publish(event)
}

func TestEditRoutesHoldTheLock(t *testing.T) {
	for _, test := range []struct{ method, target, body string }{
		{http.MethodPatch, editedPath, `{"name":"Desk"}`},
		{http.MethodDelete, editedPath, ""},
		{http.MethodPost, suggestionPath, acceptBody},
		{http.MethodDelete, "/api/suggestions", ""},
	} {
		e := newEditing(t)
		writes := 0
		check := func() {
			if e.h.editing.TryLock() {
				e.h.editing.Unlock()
				t.Errorf("%s %s: not locked", test.method, test.target)
			}
		}
		e.store.onWrite = func() { writes++; check() }
		e.h.backend.Events = lockedBus{EventBus: e.h.backend.Events, check: check}
		recorder := httptest.NewRecorder()
		e.h.ServeHTTP(recorder, pageRequest(test.method, test.target, test.body))
		if recorder.Code >= http.StatusBadRequest || writes != 1 {
			t.Errorf("%s %s: status %d, %d writes", test.method, test.target, recorder.Code, writes)
		}
	}
}

func TestEditLimits(t *testing.T) {
	long := func(n int) string { return strings.Repeat("é", n) }
	tags := func(n int) []string {
		result := make([]string, n)
		for index := range result {
			result[index] = strconv.Itoa(index)
		}
		return result
	}
	for _, test := range []struct {
		name   string
		body   map[string]any
		status int
	}{
		{"longest", map[string]any{"name": long(maxLabel), "type": long(maxLabel), "note": long(maxNote), "tags": []string{long(maxLabel)}}, http.StatusOK},
		{"most tags", map[string]any{"tags": tags(model.MaxTags)}, http.StatusOK},
		{"lines in a note", map[string]any{"note": "a\r\n\tb"}, http.StatusOK},
		{"long name", map[string]any{"name": long(maxLabel + 1)}, http.StatusBadRequest},
		{"long type", map[string]any{"type": long(maxLabel + 1)}, http.StatusBadRequest},
		{"longest model", map[string]any{"model": long(maxLabel)}, http.StatusOK},
		{"long model", map[string]any{"model": long(maxLabel + 1)}, http.StatusBadRequest},
		{"tab in a model", map[string]any{"model": "a\tb"}, http.StatusBadRequest},
		{"long tag", map[string]any{"tags": []string{long(maxLabel + 1)}}, http.StatusBadRequest},
		{"long note", map[string]any{"note": long(maxNote + 1)}, http.StatusBadRequest},
		{"too many tags", map[string]any{"tags": tags(model.MaxTags + 1)}, http.StatusBadRequest},
		{"newline in a name", map[string]any{"name": "a\nb"}, http.StatusBadRequest},
		{"tab in a tag", map[string]any{"tags": []string{"a\tb"}}, http.StatusBadRequest},
		{"escape in a type", map[string]any{"type": "a\x1bb"}, http.StatusBadRequest},
		{"null in a note", map[string]any{"note": "a\x00b"}, http.StatusBadRequest},
		{"override in a name", map[string]any{"name": "a\u202eb"}, http.StatusBadRequest},
		{"isolate in a note", map[string]any{"note": "a\u2066b"}, http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := newEditing(t)
			body, err := json.Marshal(test.body)
			if err != nil {
				t.Fatal(err)
			}
			send(t, e.h, pageRequest(http.MethodPatch, editedPath, string(body)), test.status)
			if (test.status == http.StatusOK) != (len(e.store.edits) == 1) {
				t.Errorf("stored %d edits", len(e.store.edits))
			}
		})
	}
}
