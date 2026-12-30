package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/server"
)

const testDeadline = time.Minute

// syncLog keeps what was logged, for a test to read while it is written.
type syncLog struct {
	writer syncWriter
	text   strings.Builder
}

func newSyncLog() *syncLog {
	log := &syncLog{}
	log.writer.writer = &log.text
	return log
}

func (l *syncLog) Write(data []byte) (int, error) { return l.writer.Write(data) }

func (l *syncLog) String() string {
	l.writer.mu.Lock()
	defer l.writer.mu.Unlock()
	return l.text.String()
}

var servingAt = regexp.MustCompile(`serving at (http://[^/]+)/`)

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.After(testDeadline)
	for !check() {
		select {
		case <-deadline:
			t.Fatalf("no %s", what)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func get[T any](t *testing.T, url string) T {
	t.Helper()
	var result T
	response, err := http.Get(url)
	must(t, err)
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("GET %s: %s: %s", url, response.Status, body)
	}
	must(t, json.NewDecoder(response.Body).Decode(&result))
	return result
}

// The whole daemon runs over fake tools: what they print reaches the API.
func TestServeFromCommandOutputToAPI(t *testing.T) {
	fakeTools(t, nil)
	upnp := &fakeProber{name: model.SourceUPnP, say: []model.Observation{named(printerIP, "Office printer")}}
	log := newSyncLog()
	app := openTest(t, log, []model.Prober{upnp}, homeSubnet)

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	published := app.bus.Subscribe(ctx)
	served := make(chan error, 1)
	go func() { served <- app.Serve(ctx, server.Options{ListenAddress: "127.0.0.1", DataRoot: app.root}) }()
	var address []string
	eventually(t, "server", func() bool {
		address = servingAt.FindStringSubmatch(log.String())
		return address != nil
	})
	api := address[1] + "/api/"

	expectDevices(t, api)
	expectScans(t, api)
	expectCollectors(t, api)
	snapshot := get[map[string]any](t, address[1]+"/network-data/latest.json")
	if nodes, _ := snapshot["nodes"].([]any); len(nodes) < 3 {
		t.Errorf("snapshot = %v", snapshot)
	}
	expectEvents(t, published)
	if asked := upnp.asked(); len(asked) == 0 || slices.ContainsFunc(asked, isOwn) {
		t.Errorf("probed %v", asked)
	}

	stop()
	expectStopped(t, app, served)
}

// expectDevices waits for the devices that the fake tools show: this machine,
// the printer of the sweep and the camera that only the listener hears.
func expectDevices(t *testing.T, api string) {
	t.Helper()
	var seen model.DevicesResponse
	eventually(t, "scanned devices", func() bool {
		seen = get[model.DevicesResponse](t, api+"devices")
		return slices.Contains(deviceNames(seen), "Office printer") && len(seen.Devices) == 3 &&
			slices.ContainsFunc(seen.Devices, hasAddress(cameraIP))
	})
	if seen.AI.Preview != nil {
		t.Error("the devices view carries the AI preview")
	}
}

func expectScans(t *testing.T, api string) {
	t.Helper()
	var scans model.ScansResponse
	eventually(t, "finished runs", func() bool {
		scans = get[model.ScansResponse](t, api+"scans")
		return len(scans.Runs) == 2 && !slices.ContainsFunc(scans.Runs, func(run model.ScanRun) bool {
			return run.Status != model.ScanOK
		})
	})
	if len(scans.Tiers) != 3 || !scans.Tiers[0].Running || len(scans.Subnets) != 1 || !scans.Subnets[0].Approved {
		t.Errorf("scans = %+v", scans)
	}
}

func expectCollectors(t *testing.T, api string) {
	t.Helper()
	collectors := get[model.CollectorsResponse](t, api+"collectors").Collectors
	for _, name := range []string{model.SourceNmap, model.SourceUPnP, model.SourceNeighbour, model.SourceMDNS} {
		if !slices.ContainsFunc(collectors, func(state model.CollectorState) bool { return state.Name == name }) {
			t.Errorf("no collector state %s", name)
		}
	}
}

// expectStopped waits for Serve to return, and checks that no listener is left
// showing as up.
func expectStopped(t *testing.T, app *App, served <-chan error) {
	t.Helper()
	select {
	case err := <-served:
		if err != nil {
			t.Errorf("Serve() = %v", err)
		}
	case <-time.After(testDeadline):
		t.Fatal("Serve did not return")
	}
	for _, name := range []string{model.SourceNeighbour, model.SourceMDNS} {
		if state := states(t, app)[name]; state.Status != model.CollectorNotApplicable {
			t.Errorf("after stopping, %s is %s", name, state.Status)
		}
	}
}

func hasAddress(address string) func(model.DeviceView) bool {
	return func(device model.DeviceView) bool {
		return slices.ContainsFunc(device.Addresses, func(held model.Address) bool { return held.IP == address })
	}
}

func deviceNames(response model.DevicesResponse) []string {
	var names []string
	for _, device := range response.Devices {
		names = append(names, device.Name)
	}
	return names
}

func expectEvents(t *testing.T, published <-chan model.Event) {
	t.Helper()
	wanted := map[model.EventType]bool{
		model.EventDeviceChanged: true, model.EventChangeRecorded: true, model.EventScanProgress: true,
	}
	for deadline := time.After(testDeadline); len(wanted) > 0; {
		select {
		case event := <-published:
			delete(wanted, event.Type)
		case <-deadline:
			t.Fatalf("not published: %v", wanted)
		}
	}
}

func TestServeFailsWhenItCannotListen(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil)
	err := app.Serve(t.Context(), server.Options{ListenAddress: "256.0.0.1", DataRoot: app.root})
	if err == nil {
		t.Fatal("Serve() listened on no address")
	}
}

// A second server leaves the store of the first as it is.
func TestOneServerForADataRoot(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil)
	release, err := lockFile(filepath.Join(app.root, serveLockName), syscall.LOCK_EX)
	must(t, err)
	defer release()
	listening := model.CollectorState{Name: model.SourceMDNS, Tier: model.TierListen, Status: model.CollectorRunning}
	must(t, app.store.SaveCollectorStates(t.Context(), []model.CollectorState{listening}))
	err = app.Serve(t.Context(), server.Options{ListenAddress: "127.0.0.1", DataRoot: app.root})
	if !errors.Is(err, errServed) {
		t.Errorf("Serve() = %v", err)
	}
	if state := states(t, app)[model.SourceMDNS]; state.Status != model.CollectorRunning {
		t.Errorf("state = %+v", state)
	}
	app.root = filepath.Join(app.root, "missing")
	if err := app.Serve(t.Context(), server.Options{}); err == nil || errors.Is(err, errServed) {
		t.Errorf("Serve() without a data root = %v", err)
	}
}

func TestTogetherStopsTheOthersOnlyForAFailure(t *testing.T) {
	failure := errors.New("broken")
	waits := func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	}
	done := func(context.Context) error { return nil }
	fails := func(context.Context) error { return failure }
	if err := together(t.Context(), []func(context.Context) error{waits, done, fails}); !errors.Is(err, failure) {
		t.Errorf("together() = %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := together(ctx, []func(context.Context) error{waits, done}); err != nil || ctx.Err() == nil {
		t.Errorf("together() = %v before the context ended", err)
	}
}
