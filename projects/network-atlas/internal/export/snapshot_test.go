package export

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/schema"
)

var testNow = time.Date(2026, 12, 29, 13, 32, 0, 0, time.UTC)

type fakeSource struct {
	devices  []model.Device
	evidence map[string][]model.Evidence
	host     model.Host
	states   []model.CollectorState
	runs     []model.ScanRun
	failures map[string]error
	// forgotten are devices that are listed but gone when asked about.
	forgotten []string
}

func (s fakeSource) Devices(context.Context) ([]model.Device, error) {
	return s.devices, s.failures["Devices"]
}

func (s fakeSource) Evidence(_ context.Context, id string) ([]model.Evidence, error) {
	if slices.Contains(s.forgotten, id) {
		return nil, model.ErrNotFound
	}
	return s.evidence[id], s.failures["Evidence"]
}

func (s fakeSource) Host(context.Context) (model.Host, error) { return s.host, s.failures["Host"] }

func (s fakeSource) CollectorStates(context.Context) ([]model.CollectorState, error) {
	return s.states, s.failures["CollectorStates"]
}

func (s fakeSource) ScanRuns(_ context.Context, filter model.ScanFilter) ([]model.ScanRun, error) {
	var result []model.ScanRun
	for _, run := range s.runs {
		if (filter.Tier == "" || run.Tier == filter.Tier) && !run.StartedAt.Before(filter.Since) {
			result = append(result, run)
		}
	}
	if filter.Limit > 0 && len(result) > filter.Limit {
		result = result[:filter.Limit]
	}
	return result, s.failures["ScanRuns"]
}

// fixtureSource holds the devices and collectors of the API fixture.
func fixtureSource(t *testing.T) fakeSource {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "model", "testdata", "api-fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Devices    model.DevicesResponse    `json:"devices"`
		Scans      model.ScansResponse      `json:"scans"`
		Collectors model.CollectorsResponse `json:"collectors"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	source := fakeSource{
		host: fixture.Devices.Network.Host, states: fixture.Collectors.Collectors, runs: fixture.Scans.Runs,
		evidence: map[string][]model.Evidence{
			"d2": {{Source: model.SourceSockets, SourceFile: "local-sockets.txt"}, {Source: model.SourceIP}},
			"d3": {{Source: model.SourceMDNS, SourceFile: "mdns-services.txt", Text: "raw text"}},
		},
	}
	for _, view := range fixture.Devices.Devices {
		source.devices = append(source.devices, view.Device)
	}
	return source
}

func exported(t *testing.T, source Source) schema.Snapshot {
	t.Helper()
	snapshot, err := Snapshot(t.Context(), source, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func node(t *testing.T, snapshot schema.Snapshot, id string) schema.Node {
	t.Helper()
	index := slices.IndexFunc(snapshot.Nodes, func(node schema.Node) bool { return node.ID == id })
	if index < 0 {
		t.Fatalf("no node %s", id)
	}
	return snapshot.Nodes[index]
}

func TestSnapshotFromTheFixtureFollowsTheSchema(t *testing.T) {
	snapshot := exported(t, fixtureSource(t))
	if err := schema.Validate(snapshot); err != nil {
		t.Fatal(err)
	}
	// Validate leaves these rules of the schema unchecked.
	identifier := regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
	for _, node := range snapshot.Nodes {
		if !identifier.MatchString(node.ID) {
			t.Errorf("node id %q", node.ID)
		}
		assertServices(t, node)
	}
	for _, collector := range snapshot.Collectors {
		if !slices.Contains([]string{"ok", "failed", "timeout", "unavailable", "missing"}, collector.Status) || collector.SourceFile == "" {
			t.Errorf("collector %+v", collector)
		}
	}
	if snapshot.SnapshotID != "20261229-133000" || snapshot.CollectedAt != "2026-12-29T13:30:14Z" ||
		snapshot.GeneratedAt != "2026-12-29T13:32:00Z" || snapshot.Status != statusPartial {
		t.Errorf("header %s %s %s %s", snapshot.SnapshotID, snapshot.CollectedAt, snapshot.GeneratedAt, snapshot.Status)
	}
}

func assertServices(t *testing.T, node schema.Node) {
	t.Helper()
	for _, service := range node.Services {
		if !slices.Contains([]string{"tcp", "udp", "unknown"}, service.Protocol) ||
			!slices.Contains([]string{scopeNetwork, scopeLoopback, unknown}, service.Scope) {
			t.Errorf("%s: service %+v", node.ID, service)
		}
	}
}

func TestSnapshotNodes(t *testing.T) {
	snapshot := exported(t, fixtureSource(t))
	if snapshot.Nodes[0].ID != hostID || snapshot.Nodes[1].ID != "net-d1" {
		t.Fatalf("order starts %s, %s", snapshot.Nodes[0].ID, snapshot.Nodes[1].ID)
	}
	host := node(t, snapshot, hostID)
	if host.Facts["Gateway"] != "192.168.50.1" || host.Facts["DNS"] != "192.168.50.1" || host.Facts["Interface"] != "eth0" {
		t.Errorf("host facts %v", host.Facts)
	}
	if len(host.Services) != 0 {
		t.Errorf("listening sockets on the host node: %+v", host.Services)
	}
	display := node(t, snapshot, "net-d3")
	if display.Title != "Living Room Display" || display.Kind != "display" || display.Status != statusOnline ||
		!slices.Equal(display.Addresses.IPv4, []string{"192.168.50.21"}) || display.Evidence[0].SourceFile != "mdns-services.txt" {
		t.Errorf("network node %+v", display)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil || strings.Contains(string(encoded), "raw text") {
		t.Errorf("raw evidence text is exported: %v", err)
	}
}

func TestSnapshotLocalNodes(t *testing.T) {
	snapshot := exported(t, fixtureSource(t))
	sockets := node(t, snapshot, "svc-jellyfin")
	if sockets.Category != categoryService || sockets.Address != "TCP 8096" || sockets.StatusLabel != exposureNetwork ||
		sockets.Facts["Sockets"] != "0.0.0.0:8096" || sockets.Evidence[0].SourceFile != "local-sockets.txt" {
		t.Errorf("service node %+v", sockets)
	}
	if cups := node(t, snapshot, "svc-cupsd"); cups.StatusLabel != exposureLoopback {
		t.Errorf("loopback node %+v", cups)
	}
	camera := node(t, snapshot, "usb-001-002")
	if camera.Category != "usb" || camera.Facts["USB ID"] != "046d:08e5" || camera.Evidence[0].SourceFile != "usb-devices.txt" {
		t.Errorf("peripheral %+v", camera)
	}
	if chip := node(t, snapshot, "pci-04-00-0"); chip.StatusLabel != "Present" {
		t.Errorf("internal peripheral %+v", chip)
	}
}

func TestSnapshotOfASparseDevice(t *testing.T) {
	source := fakeSource{
		devices: []model.Device{
			{ID: "A B", Addresses: []model.Address{{IP: "fe80::1", Family: model.FamilyIPv6}}, Services: []model.Service{{}}},
			{ID: "a-b", Reach: model.ReachCached, Facts: []model.Fact{{Field: model.FieldNeighbour, Value: "STALE"}}},
		},
		evidence: map[string][]model.Evidence{"A B": {{}}},
		runs:     []model.ScanRun{{ID: "x", Status: model.ScanFailed}},
	}
	snapshot := exported(t, source)
	if snapshot.Status != statusComplete || snapshot.SnapshotID != "20261229-133200" {
		t.Errorf("header %+v", snapshot)
	}
	first := node(t, snapshot, "net-a-b-2")
	if first.Title != "fe80::1" || first.Kind != "unknown" || !slices.Equal(first.Addresses.IPv6, []string{"fe80::1"}) {
		t.Errorf("node %+v", first)
	}
	if first.Evidence[0] != (schema.Evidence{Collector: unknown, SourceFile: "unknown.txt"}) {
		t.Errorf("evidence %+v", first.Evidence)
	}
	if second := node(t, snapshot, "net-a-b"); second.Title != "Unnamed device" || second.Facts["Neighbor state"] != "STALE" {
		t.Errorf("node %+v", second)
	}
}

func TestSnapshotFailures(t *testing.T) {
	for _, method := range []string{"Devices", "Evidence", "Host", "CollectorStates", "ScanRuns"} {
		t.Run(method, func(t *testing.T) {
			source := fixtureSource(t)
			failure := errors.New(method)
			source.failures = map[string]error{method: failure}
			if _, err := Snapshot(t.Context(), source, testNow); !errors.Is(err, failure) {
				t.Fatalf("err = %v", err)
			}
		})
	}
	if _, err := Snapshot(t.Context(), fakeSource{}, testNow); !errors.Is(err, ErrEmpty) {
		t.Errorf("empty store: %v", err)
	}
	invalid := fakeSource{devices: []model.Device{{ID: "d", ThisMachine: true, Peripherals: []model.Peripheral{{ID: "p", Category: "nope"}}}}}
	if _, err := Snapshot(t.Context(), invalid, testNow); err == nil {
		t.Error("an invalid snapshot was returned")
	}
}

func TestCollectorsOf(t *testing.T) {
	code := 124
	for _, test := range []struct {
		status  model.CollectorStatus
		want    string
		warning string
	}{
		{model.CollectorOK, collectorOK, ""},
		{model.CollectorRunning, collectorOK, ""},
		{model.CollectorFailed, collectorFailed, "c.txt: failed (exit 124)"},
		{model.CollectorTimeout, collectorTimeout, "c.txt: timeout (exit 124)"},
		{model.CollectorPaused, collectorTimeout, "c.txt: timeout (exit 124)"},
		{model.CollectorUnavailable, collectorUnavailable, "c.txt: unavailable (exit 124)"},
		{model.CollectorNotApplicable, "", ""},
		{"surprise", collectorFailed, "c.txt: failed (exit 124)"},
	} {
		t.Run(string(test.status), func(t *testing.T) {
			collectors, warnings := collectorsOf([]model.CollectorState{{Name: "c", Status: test.status, ExitCode: &code}})
			got, warning := "", ""
			if len(collectors) == 1 {
				got = collectors[0].Status
			}
			if len(warnings) == 1 {
				warning = warnings[0].Message
			}
			if got != test.want || warning != test.warning {
				t.Fatalf("status %q, warning %q", got, warning)
			}
		})
	}
}

func TestMappings(t *testing.T) {
	for reach, want := range map[model.Reach]string{
		model.ReachAnswered: statusOnline, model.ReachAdvertised: statusAdvertised,
		model.ReachCached: statusCached, model.ReachLost: unknown, "": unknown,
	} {
		if got, _ := reachStatus(model.Device{Reach: reach}); got != want {
			t.Errorf("reach %q = %q", reach, got)
		}
	}
	if status, label := reachStatus(model.Device{State: model.StateAway, Reach: model.ReachAnswered}); status != unknown || label != "Away" {
		t.Errorf("away = %q %q", status, label)
	}
	for exposure, want := range map[model.Exposure]string{
		model.ExposureLoopback: scopeLoopback, model.ExposureNetwork: scopeNetwork,
		model.ExposureUnknown: unknown, "": unknown,
	} {
		if got := scopeOf(exposure); got != want {
			t.Errorf("exposure %q = %q", exposure, got)
		}
	}
	if got := exposureOf([]model.Service{{Exposure: model.ExposureUnknown}, {Exposure: model.ExposureLoopback}}); got != exposureUnknown {
		t.Errorf("exposure = %q", got)
	}
	if got := graphLabel("a title much longer than a label"); got != "a title much longer…" {
		t.Errorf("graph label = %q", got)
	}
	used := ids{}
	if first, second := used.take("..."), used.take(""); first != "node" || second != "node-2" {
		t.Errorf("ids = %q, %q", first, second)
	}
}

func TestSnapshotTakesItsTimeFromTheNewestSuccess(t *testing.T) {
	seen := testNow.Add(-48 * time.Hour)
	failed := slices.Repeat([]model.ScanRun{{ID: "bad", Status: model.ScanFailed}}, 25)
	for _, test := range []struct {
		name string
		runs []model.ScanRun
		id   string
	}{
		{"a success behind many failures", append(slices.Clone(failed), model.ScanRun{ID: "good", Status: model.ScanOK, FinishedAt: seen}), "good"},
		{"no success", failed, "20261227-133200"},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := fakeSource{
				devices: []model.Device{{ID: "a", LastSeen: seen.Add(-time.Hour)}, {ID: "b", LastSeen: seen}},
				runs:    test.runs,
			}
			snapshot := exported(t, source)
			if snapshot.SnapshotID != test.id || snapshot.CollectedAt != seen.Format(time.RFC3339) {
				t.Errorf("header %s %s", snapshot.SnapshotID, snapshot.CollectedAt)
			}
		})
	}
}

func TestSnapshotSkipsDevicesForgottenWhileExporting(t *testing.T) {
	source := fakeSource{devices: []model.Device{{ID: "a"}, {ID: "b"}}, forgotten: []string{"a"}}
	snapshot := exported(t, source)
	if len(snapshot.Nodes) != 1 || snapshot.Nodes[0].ID != "net-b" {
		t.Errorf("nodes %+v", snapshot.Nodes)
	}
	source.forgotten = []string{"a", "b"}
	if _, err := Snapshot(t.Context(), source, testNow); !errors.Is(err, ErrEmpty) {
		t.Errorf("every device forgotten: %v", err)
	}
}
