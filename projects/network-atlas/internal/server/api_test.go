package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/schedule"
	"udit.ca/network-atlas/internal/schema"
)

// newTestHandler serves the fakes at the time the fixture was made.
func newTestHandler(t *testing.T, data fixture, fake fakes) (*handler, *bytes.Buffer) {
	t.Helper()
	log := &bytes.Buffer{}
	h := newHandler(Options{DataRoot: t.TempDir(), Version: "test", Log: log, Backend: fake.backend()})
	h.now = func() time.Time { return data.Devices.Network.GeneratedAt }
	return h, log
}

// serve sends a request as the page of the server would.
func serve(handler http.Handler, method, target string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, pageRequest(method, target, ""))
	return recorder
}

func decoded(t *testing.T, data []byte) any {
	t.Helper()
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return value
}

// sameJSON fails unless the answer holds exactly what the fixture does under
// name, apart from the keys to leave out.
func sameJSON(t *testing.T, name string, answer []byte, without ...string) {
	t.Helper()
	want := decoded(t, fixtureData(t)).(map[string]any)[name].(map[string]any)
	got := decoded(t, answer).(map[string]any)
	for _, key := range without {
		delete(want, key)
		delete(got, key)
	}
	for key := range want {
		if !reflect.DeepEqual(want[key], got[key]) {
			t.Errorf("%s.%s:\ngot  %v\nwant %v", name, key, got[key], want[key])
		}
	}
	if len(got) != len(want) {
		t.Errorf("%s has %d fields, the fixture has %d", name, len(got), len(want))
	}
}

func get(t *testing.T, h *handler, target string) []byte {
	t.Helper()
	recorder := serve(h, http.MethodGet, target)
	if recorder.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", target, recorder.Code, recorder.Body)
	}
	if got := recorder.Header().Get(contentTypeHeader); got != jsonType {
		t.Errorf("%s: content type %q", target, got)
	}
	return recorder.Body.Bytes()
}

// listenSightings are what the listeners noticed today. A cached reach does
// not add to presence.
func listenSightings(count int, last time.Time) []model.Sighting {
	var result []model.Sighting
	for index := range count {
		at := last.Add(-time.Duration(index) * time.Second)
		result = append(result, model.Sighting{DeviceID: "d1", At: at, Tier: model.TierListen, Source: model.SourceNeighbour, Reach: model.ReachCached})
	}
	return result
}

func TestDevicesAnswersTheFixture(t *testing.T) {
	data := loadFixture(t)
	h, _ := newTestHandler(t, data, newFakes(data))
	sameJSON(t, "devices", get(t, h, "/api/devices"))
}

func TestDeviceAnswersTheFixture(t *testing.T) {
	data := loadFixture(t)
	h, _ := newTestHandler(t, data, newFakes(data))
	sameJSON(t, "device", get(t, h, "/api/devices/"+data.Device.Device.ID))
}

// quarterHours are successful sweeps every 15 minutes up to last, and one that
// failed.
func quarterHours(count int, last time.Time) []model.ScanRun {
	runs := []model.ScanRun{{Tier: model.TierSweep, Status: model.ScanFailed, StartedAt: last, FinishedAt: last.Add(time.Minute)}}
	for index := range count {
		at := last.Add(-time.Duration(index) * 15 * time.Minute)
		runs = append(runs, model.ScanRun{Tier: model.TierSweep, Status: model.ScanOK, StartedAt: at, FinishedAt: at})
	}
	return runs
}

func TestChangesAnswersTheFixture(t *testing.T) {
	data := loadFixture(t)
	fake := newFakes(data)
	fake.store.runs = quarterHours(200, data.Changes.Comparison.To)
	h, _ := newTestHandler(t, data, fake)
	// The fixture's online counts are not made from its sightings.
	sameJSON(t, "changes", get(t, h, "/api/changes"), "online")
}

func TestChangesRanges(t *testing.T) {
	data := loadFixture(t)
	now := data.Devices.Network.GeneratedAt
	old := model.Change{ID: "old", Kind: model.ChangeJoined, DeviceID: "d1", At: now.Add(-6 * 24 * time.Hour)}
	edited := model.Change{ID: "edit", Kind: model.ChangeEdited, DeviceID: "d1", At: now.Add(-time.Hour)}
	for _, test := range []struct {
		query   string
		status  int
		changes int
	}{
		{"", http.StatusOK, 7},
		{"?range=24h", http.StatusOK, 7},
		{"?range=7d", http.StatusOK, 8},
		{"?range=30d", http.StatusOK, 8},
		{"?range=1y", http.StatusBadRequest, 0},
	} {
		t.Run(test.query, func(t *testing.T) {
			fake := newFakes(data)
			fake.store.changes = append(append([]model.Change{edited}, data.Changes.Changes...), old)
			h, _ := newTestHandler(t, data, fake)
			recorder := serve(h, http.MethodGet, "/api/changes"+test.query)
			var response model.ChangesResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if recorder.Code != test.status || len(response.Changes) != test.changes {
				t.Fatalf("status %d with %d changes: %s", recorder.Code, len(response.Changes), recorder.Body)
			}
		})
	}
}

func TestChangesComparisonEndsAtTheLastSweep(t *testing.T) {
	data := loadFixture(t)
	now := data.Devices.Network.GeneratedAt
	lastSweep := now.Add(-20 * time.Hour)
	for _, test := range []struct {
		name string
		runs []model.ScanRun
		to   time.Time
	}{
		{"no sweeps", nil, now},
		{"an old sweep", quarterHours(3, lastSweep), lastSweep},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newFakes(data)
			fake.store.runs = test.runs
			// Before the feed's range, but inside the comparison's.
			early := model.Change{Kind: model.ChangeJoined, At: now.Add(-30 * time.Hour)}
			fake.store.changes = []model.Change{early}
			h, _ := newTestHandler(t, data, fake)
			var response model.ChangesResponse
			if err := json.Unmarshal(get(t, h, "/api/changes"), &response); err != nil {
				t.Fatal(err)
			}
			if !response.Comparison.To.Equal(test.to) || !response.Comparison.From.Equal(test.to.Add(-24*time.Hour)) {
				t.Errorf("comparison %+v", response.Comparison)
			}
			if len(response.Changes) != 0 {
				t.Errorf("feed holds changes before its range: %+v", response.Changes)
			}
			if want := map[bool]int{true: 1, false: 0}[test.runs != nil]; response.Comparison.Changes != want {
				t.Errorf("comparison counts %d changes, want %d", response.Comparison.Changes, want)
			}
		})
	}
}

// The comparison covers the whole of its range however long ago the last sweep
// was.
func TestChangesComparisonOfStaleSweeps(t *testing.T) {
	data := loadFixture(t)
	now := data.Devices.Network.GeneratedAt
	const day = 24 * time.Hour
	for _, test := range []struct {
		query  string
		age    time.Duration
		length time.Duration
		sweeps int
	}{
		{"", 30 * time.Hour, day, 96},
		{"?range=7d", 3 * day, 7 * day, 7 * 96},
		// More failures than the newest runs that are looked at first.
		{"?range=24h", 10 * day, day, 96},
	} {
		t.Run(test.query+" "+test.age.String(), func(t *testing.T) {
			last := now.Add(-test.age)
			fake := newFakes(data)
			failed := slices.Repeat([]model.ScanRun{{Tier: model.TierSweep, Status: model.ScanFailed, StartedAt: now}}, 25)
			fake.store.runs = append(failed, quarterHours(test.sweeps+200, last)...)
			fake.store.changes = []model.Change{
				{Kind: model.ChangeJoined, At: last},
				{Kind: model.ChangeJoined, At: last.Add(-test.length + time.Hour)},
			}
			h, _ := newTestHandler(t, data, fake)
			var response model.ChangesResponse
			if err := json.Unmarshal(get(t, h, "/api/changes"+test.query), &response); err != nil {
				t.Fatal(err)
			}
			got := response.Comparison
			if !got.To.Equal(last) || got.Sweeps != test.sweeps || got.SweepsWithChanges != 2 {
				t.Errorf("comparison %+v", got)
			}
		})
	}
}

func TestDeviceHistoryIsCapped(t *testing.T) {
	data := loadFixture(t)
	fake := newFakes(data)
	fake.store.history = make([]model.Change, historyLimit+1)
	h, _ := newTestHandler(t, data, fake)
	var response model.DeviceResponse
	if err := json.Unmarshal(get(t, h, "/api/devices/"+data.Device.Device.ID), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.History) != historyLimit {
		t.Errorf("%d changes", len(response.History))
	}
}

func TestModelErrorsSendAFixedMessage(t *testing.T) {
	data := loadFixture(t)
	for _, test := range []struct {
		err    error
		status int
	}{
		{model.ErrNotFound, http.StatusNotFound},
		{model.ErrInvalid, http.StatusBadRequest},
		{model.ErrBusy, http.StatusConflict},
		{model.ErrDisabled, http.StatusConflict},
		{model.ErrDailyLimit, http.StatusTooManyRequests},
		{model.ErrNotEligible, http.StatusUnprocessableEntity},
		{schedule.ErrNotRunning, http.StatusServiceUnavailable},
	} {
		fake := newFakes(data)
		fake.store.failures["Devices"] = fmt.Errorf("sql: no rows in atlas.db: %w", test.err)
		h, _ := newTestHandler(t, data, fake)
		recorder := serve(h, http.MethodGet, "/api/devices")
		var response model.ErrorResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != test.status || response.Error != test.err.Error() {
			t.Errorf("status %d: %q", recorder.Code, response.Error)
		}
	}
}

func TestAbandonedRequestIsNotAFault(t *testing.T) {
	data := loadFixture(t)
	fake := newFakes(data)
	fake.store.failures["Devices"] = context.Canceled
	h, log := newTestHandler(t, data, fake)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, pageRequest(http.MethodGet, "/api/devices", "").WithContext(ctx))
	if recorder.Body.Len() != 0 || log.Len() != 0 {
		t.Errorf("answer %q, log %q", recorder.Body, log)
	}
}

// writeRawCapture makes a run directory holding size bytes.
func writeRawCapture(t *testing.T, root string, size int64) {
	t.Helper()
	run := filepath.Join(root, "20261229-060000")
	if err := os.MkdirAll(run, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(run, "mdns-services.txt")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
}

func TestScansAnswersTheFixture(t *testing.T) {
	data := loadFixture(t)
	fake := newFakes(data)
	fake.scheduler.current = data.Scans.Network.Current
	listen := data.Scans.Tiers[0]
	fake.store.sightings = append(fake.store.sightings, listenSightings(listen.EventsToday, listen.LastAt)...)
	h, _ := newTestHandler(t, data, fake)
	writeRawCapture(t, h.dataRoot, data.Scans.Storage.RawCaptureBytes)
	sameJSON(t, "scans", get(t, h, "/api/scans"))
}

func TestCollectorsAnswersTheFixture(t *testing.T) {
	data := loadFixture(t)
	h, _ := newTestHandler(t, data, newFakes(data))
	sameJSON(t, "collectors", get(t, h, "/api/collectors"))
}

func TestEmptyStoreSendsEmptyLists(t *testing.T) {
	data := loadFixture(t)
	fake := newFakes(data)
	fake.store = &fakeStore{failures: map[string]error{}}
	fake.scheduler = &fakeScheduler{}
	h, _ := newTestHandler(t, data, fake)
	for target, lists := range map[string][]string{
		"/api/devices":    {`"devices":[]`, `"subnets":[]`},
		"/api/changes":    {`"changes":[]`, `"attention":[]`},
		"/api/scans":      {`"runs":[]`, `"subnets":[]`},
		"/api/collectors": {`"collectors":[]`},
	} {
		body := string(get(t, h, target))
		for _, list := range lists {
			if !strings.Contains(body, list) {
				t.Errorf("%s: no %s in %s", target, list, body)
			}
		}
	}
}

func TestStoreFailuresAreLoggedAndNotSent(t *testing.T) {
	data := loadFixture(t)
	const secret = "disk I/O error at /home/demo"
	for _, test := range []struct{ target, method string }{
		{"/api/devices", "Devices"},
		{"/api/devices", "Sightings"},
		{"/api/devices", "Host"},
		{"/api/devices", "Changes"},
		{"/api/devices/d3", "Device"},
		{"/api/devices/d3", "Sightings"},
		{"/api/devices/d3", "Evidence"},
		{"/api/devices/d3", "History"},
		{"/api/changes", "ScanRuns"},
		{"/api/changes", "Changes"},
		{"/api/changes", "Devices"},
		{"/api/changes", "Sightings"},
		{"/api/scans", "Sightings"},
		{"/api/scans", "ScanRuns"},
		{"/api/scans", "Stats"},
		{"/api/scans", "CollectorStates"},
		{"/api/collectors", "CollectorStates"},
		{"/network-data/latest.json", "Devices"},
	} {
		t.Run(test.target+" "+test.method, func(t *testing.T) {
			fake := newFakes(data)
			fake.store.failures[test.method] = errors.New(secret)
			h, log := newTestHandler(t, data, fake)
			recorder := serve(h, http.MethodGet, test.target)
			assertFault(t, recorder, log, secret)
		})
	}
}

func assertFault(t *testing.T, recorder *httptest.ResponseRecorder, log *bytes.Buffer, secret string) {
	t.Helper()
	if recorder.Code != http.StatusInternalServerError || strings.Contains(recorder.Body.String(), secret) {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	if !strings.Contains(log.String(), secret) {
		t.Errorf("the failure is not logged: %q", log)
	}
}

func TestOtherFailures(t *testing.T) {
	data := loadFixture(t)
	const secret = "not reachable"
	failure := errors.New(secret)
	for _, test := range []struct {
		target string
		fail   func(fakes)
	}{
		{"/api/devices", func(f fakes) { f.queue.failure = failure }},
		{"/api/devices", func(f fakes) { f.scheduler.failure["Tiers"] = failure }},
		{"/api/devices", func(f fakes) { f.scheduler.failure["Subnets"] = failure }},
		{"/api/scans", func(f fakes) { f.queue.failure = failure }},
		{"/api/scans", func(f fakes) { f.scheduler.failure["Tiers"] = failure }},
		{"/api/scans", func(f fakes) { f.scheduler.failure["Subnets"] = failure }},
	} {
		fake := newFakes(data)
		test.fail(fake)
		h, log := newTestHandler(t, data, fake)
		assertFault(t, serve(h, http.MethodGet, test.target), log, secret)
	}
}

func TestAPIRouting(t *testing.T) {
	data := loadFixture(t)
	h, _ := newTestHandler(t, data, newFakes(data))
	bare := newHandler(Options{DataRoot: t.TempDir()})
	for _, test := range []struct {
		name    string
		handler http.Handler
		method  string
		target  string
		status  int
		allow   string
	}{
		{"unknown device", h, http.MethodGet, "/api/devices/nope", http.StatusNotFound, ""},
		{"unknown route", h, http.MethodGet, "/api/nope", http.StatusNotFound, ""},
		{"trailing slash", h, http.MethodGet, "/api/devices/", http.StatusNotFound, ""},
		{"wrong method", h, http.MethodPost, "/api/devices", http.StatusMethodNotAllowed, "GET, HEAD"},
		{"health is read only", h, http.MethodDelete, "/api/health", http.StatusMethodNotAllowed, "GET, HEAD"},
		{"no store", bare, http.MethodGet, "/api/devices", http.StatusNotFound, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := serve(test.handler, test.method, test.target)
			var response model.ErrorResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || response.Error == "" {
				t.Fatalf("not an ErrorResponse: %q", recorder.Body)
			}
			if recorder.Code != test.status || recorder.Header().Get("Allow") != test.allow {
				t.Fatalf("status %d, Allow %q", recorder.Code, recorder.Header().Get("Allow"))
			}
			assertSecurityHeaders(t, recorder)
		})
	}
}

func assertSecurityHeaders(t *testing.T, recorder *httptest.ResponseRecorder) {
	t.Helper()
	for name, want := range securityHeaders {
		if got := recorder.Header().Get(name); got != want {
			t.Errorf("%s=%q, want %q", name, got, want)
		}
	}
}

func TestAPIHeadHasNoBody(t *testing.T) {
	data := loadFixture(t)
	h, _ := newTestHandler(t, data, newFakes(data))
	recorder := serve(h, http.MethodHead, "/api/devices")
	if recorder.Code != http.StatusOK || recorder.Body.Len() != 0 || recorder.Header().Get("Content-Length") == "0" {
		t.Fatalf("status %d, %d bytes", recorder.Code, recorder.Body.Len())
	}
	assertSecurityHeaders(t, recorder)
}

func TestAnswerThatCannotBeEncoded(t *testing.T) {
	h, log := newTestHandler(t, loadFixture(t), newFakes(loadFixture(t)))
	recorder := httptest.NewRecorder()
	h.writeJSON(recorder, httptest.NewRequest(http.MethodGet, "/api/devices", nil), http.StatusOK, func() {})
	if recorder.Code != http.StatusInternalServerError || log.Len() == 0 {
		t.Fatalf("status %d, log %q", recorder.Code, log)
	}
}

// A route that streams has to outlive the server's write timeout.
func TestRoutesCanLiftTheWriteTimeout(t *testing.T) {
	h := newHandler(Options{DataRoot: t.TempDir()})
	h.api.HandleFunc("GET /api/stream", func(w http.ResponseWriter, _ *http.Request) {
		if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	server := httptest.NewServer(h)
	defer server.Close()
	response, err := http.Get(server.URL + "/api/stream")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %s", response.Status)
	}
}

func TestSnapshotFromTheStore(t *testing.T) {
	data := loadFixture(t)
	h, _ := newTestHandler(t, data, newFakes(data))
	// The published file is ignored when there is a store.
	if err := os.WriteFile(filepath.Join(h.dataRoot, latestFile), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var snapshot schema.Snapshot
	body := get(t, h, snapshotPath)
	if err := json.Unmarshal(body, &snapshot); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(decoded(t, body)); err != nil {
		t.Fatal(err)
	}
	if snapshot.Host.Hostname != data.Devices.Network.Host.Hostname {
		t.Errorf("host %+v", snapshot.Host)
	}
}

func TestSnapshotOfAnEmptyStore(t *testing.T) {
	data := loadFixture(t)
	fake := newFakes(data)
	fake.store.devices = nil
	h, _ := newTestHandler(t, data, fake)
	if recorder := serve(h, http.MethodGet, snapshotPath); recorder.Code != http.StatusNotFound {
		t.Fatalf("status %d", recorder.Code)
	}
}

func TestNewHandlerServesTheBackend(t *testing.T) {
	data := loadFixture(t)
	handler := NewHandler(Options{DataRoot: t.TempDir(), Backend: newFakes(data).backend()})
	if recorder := serve(handler, http.MethodGet, "/api/collectors"); recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
}
