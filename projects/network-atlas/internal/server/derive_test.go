package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

var testNow = time.Date(2026, 12, 29, 13, 32, 0, 0, time.UTC)

func sighting(id string, at time.Time, reach model.Reach) model.Sighting {
	return model.Sighting{DeviceID: id, At: at, Reach: reach}
}

func TestPresenceOf(t *testing.T) {
	p := periodEnding(testNow, presenceBlockHours, 1)
	if want := time.Date(2026, 12, 28, 18, 0, 0, 0, time.UTC); !p.start.Equal(want) || p.blocks != 4 {
		t.Fatalf("period %+v", p)
	}
	for _, test := range []struct {
		name      string
		firstSeen time.Time
		sightings []model.Sighting
		blocks    string
		percent   int
	}{
		{"never seen", p.start, nil, "0000", 0},
		{"both edges", p.start, []model.Sighting{
			sighting("a", p.start, model.ReachAnswered), sighting("a", testNow, model.ReachAdvertised),
		}, "1001", 50},
		{"outside the period", p.start, []model.Sighting{
			sighting("a", p.start.Add(-time.Second), model.ReachAnswered),
			sighting("a", p.start.Add(24*time.Hour), model.ReachAnswered),
		}, "0000", 0},
		{"cached and lost are not presence", p.start, []model.Sighting{
			sighting("a", testNow, model.ReachCached), sighting("a", testNow, model.ReachLost),
		}, "0000", 0},
		{"new device", testNow.Add(-time.Minute), []model.Sighting{sighting("a", testNow, model.ReachAnswered)}, "0001", 100},
		{"first seen at a block edge", p.start.Add(12 * time.Hour), []model.Sighting{
			sighting("a", testNow, model.ReachAnswered),
		}, "0001", 50},
		{"first seen after the period", testNow.Add(24 * time.Hour), nil, "0000", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := presenceOf(p, test.firstSeen, test.sightings)
			if got.Blocks != test.blocks || got.Percent != test.percent || got.BlockHours != presenceBlockHours {
				t.Fatalf("presence %+v", got)
			}
		})
	}
}

func TestOnlineSeriesTakesTheHourlyPeak(t *testing.T) {
	hour := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	got := onlineSeries(testNow, []model.Sighting{
		sighting("a", hour, model.ReachAnswered),
		sighting("a", hour.Add(15*time.Minute), model.ReachAnswered),
		sighting("b", hour.Add(30*time.Minute), model.ReachAdvertised),
		sighting("c", hour.Add(time.Hour), model.ReachAnswered),
		sighting("d", hour, model.ReachCached),
		sighting("e", hour.Add(-4*time.Hour), model.ReachAnswered),
		sighting("f", hour.Add(-8*24*time.Hour), model.ReachAnswered),
	})
	if len(got.Counts) != 42 || got.BlockHours != onlineBlockHours || !got.Start.Equal(time.Date(2026, 12, 22, 16, 0, 0, 0, time.UTC)) {
		t.Fatalf("series %+v", got)
	}
	want := make([]int, 42)
	want[40], want[41] = 1, 2
	if !slices.Equal(got.Counts, want) {
		t.Fatalf("counts %v", got.Counts)
	}
}

func TestIsNew(t *testing.T) {
	for _, test := range []struct {
		name  string
		age   time.Duration
		known bool
		want  bool
	}{
		{"just seen", time.Minute, false, true},
		{"marked as known", time.Minute, true, false},
		{"a day old", model.NewWindow, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			device := model.Device{FirstSeen: testNow.Add(-test.age), Known: test.known}
			if got := isNew(device, testNow); got != test.want {
				t.Fatalf("isNew = %v", got)
			}
		})
	}
}

func TestCountDevices(t *testing.T) {
	away := func(age time.Duration) model.DeviceView {
		return model.DeviceView{Device: model.Device{State: model.StateAway, Type: model.TypeTV, LastSeen: testNow.Add(-age)}}
	}
	got := countDevices([]model.DeviceView{
		away(time.Hour), away(8 * 24 * time.Hour),
		{Device: model.Device{State: model.StateOnline, Type: model.TypeUnknown}, New: true},
	}, testNow)
	want := model.Counts{Total: 3, Online: 1, New: 1, Unidentified: 1, Away: 1}
	if got != want {
		t.Fatalf("counts %+v", got)
	}
}

func TestAttention(t *testing.T) {
	old := testNow.Add(-48 * time.Hour)
	private := func(id string, change func(*model.Device)) model.Device {
		device := model.Device{ID: id, Name: id, PrivateMAC: true, State: model.StateOnline, FirstSeen: old}
		change(&device)
		return device
	}
	devices := []model.Device{
		private("phone", func(*model.Device) {}),
		private("known", func(d *model.Device) { d.Known = true }),
		private("self", func(d *model.Device) { d.ThisMachine = true }),
		private("gone", func(d *model.Device) { d.State, d.LastSeen = model.StateAway, old.Add(-30*24*time.Hour) }),
		{ID: "fresh", MAC: "00:00:5e:00:53:99", FirstSeen: testNow},
		{ID: "typed", Type: model.TypeTV, FirstSeen: testNow},
	}
	got := attention(devices, testNow)
	want := []model.Attention{
		{DeviceID: "fresh", DeviceName: "00:00:5e:00:53:99", Reason: model.AttentionNewUnidentified},
		{DeviceID: "phone", DeviceName: "phone", Reason: model.AttentionPrivateMAC},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("attention %+v", got)
	}
}

func TestDisplayName(t *testing.T) {
	addresses := []model.Address{{IP: "192.168.50.9"}, {IP: "192.168.50.8", Current: true}}
	for _, test := range []struct {
		device model.Device
		want   string
	}{
		{model.Device{Name: "Name", Hostname: "host"}, "Name"},
		{model.Device{Hostname: "host", Addresses: addresses}, "host"},
		{model.Device{Addresses: addresses, MAC: "mac"}, "192.168.50.8"},
		{model.Device{MAC: "mac"}, "mac"},
	} {
		if got := displayName(test.device); got != test.want {
			t.Errorf("displayName = %q, want %q", got, test.want)
		}
	}
}

func TestRecentRunsShowTheRunningScan(t *testing.T) {
	data := loadFixture(t)
	stored := model.ScanRun{ID: "old", Status: model.ScanOK}
	running := model.ScanRun{ID: "now", Status: model.ScanRunning, DurationMS: 10}
	for _, test := range []struct {
		name    string
		runs    []model.ScanRun
		current *model.ScanRun
		want    []string
	}{
		{"idle", []model.ScanRun{stored}, nil, []string{"old"}},
		{"not stored yet", []model.ScanRun{stored}, &running, []string{"now", "old"}},
		{"stored earlier", []model.ScanRun{{ID: "now"}, stored}, &running, []string{"now", "old"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newFakes(data)
			fake.store.runs, fake.scheduler.current = test.runs, test.current
			h, _ := newTestHandler(t, data, fake)
			runs, err := h.recentRuns(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			assertRuns(t, runs, running, test.want)
		})
	}
}

// assertRuns checks which runs are listed, and that the running one is as it
// stands now.
func assertRuns(t *testing.T, runs []model.ScanRun, running model.ScanRun, want []string) {
	t.Helper()
	var ids []string
	for _, run := range runs {
		ids = append(ids, run.ID)
		if run.ID == running.ID && run.DurationMS != running.DurationMS {
			t.Errorf("stale progress: %+v", run)
		}
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("runs %v", ids)
	}
}

func TestListenTier(t *testing.T) {
	data := loadFixture(t)
	yesterday := sighting("a", testNow.Add(-24*time.Hour), model.ReachAdvertised)
	yesterday.Tier = model.TierListen
	for _, test := range []struct {
		name    string
		status  model.CollectorStatus
		tier    model.Tier
		running bool
	}{
		{"listener up", model.CollectorOK, model.TierListen, true},
		{"listener starting", model.CollectorRunning, model.TierListen, true},
		{"tool missing", model.CollectorUnavailable, model.TierListen, false},
		{"only a sweep collector", model.CollectorOK, model.TierSweep, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newFakes(data)
			fake.store.sightings = []model.Sighting{yesterday}
			fake.store.collectors = []model.CollectorState{{Tier: test.tier, Status: test.status}}
			h, _ := newTestHandler(t, data, fake)
			got, err := h.listenTier(t.Context(), testNow)
			if err != nil {
				t.Fatal(err)
			}
			if got.Running != test.running || got.EventsToday != 0 || !got.LastAt.Equal(yesterday.At) {
				t.Fatalf("tier %+v", got)
			}
		})
	}
}

func TestRawCaptureBytes(t *testing.T) {
	root := t.TempDir()
	for name, size := range map[string]int{
		"20261229-060000/a.txt": 3, "20261229-060000-1/nested/b.txt": 4,
		"atlas.db": 100, "latest.json": 100, "other/c.txt": 100,
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := rawCaptureBytes(root); got != 7 {
		t.Errorf("rawCaptureBytes = %d", got)
	}
	if got := rawCaptureBytes(filepath.Join(root, "missing")); got != 0 {
		t.Errorf("missing data root = %d", got)
	}
}

// The week of sightings is read only when nothing was heard today.
func TestListenTierLooksBackOnlyWhenTodayIsQuiet(t *testing.T) {
	data := loadFixture(t)
	now := data.Devices.Network.GeneratedAt
	for _, test := range []struct {
		name    string
		at      time.Time
		today   int
		queries int
	}{
		{"heard today", now, 1, 1},
		{"heard two days ago", now.Add(-48 * time.Hour), 0, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newFakes(data)
			fake.store.sightings = []model.Sighting{{Tier: model.TierListen, At: test.at}}
			h, _ := newTestHandler(t, data, fake)
			status, err := h.listenTier(t.Context(), now)
			if err != nil {
				t.Fatal(err)
			}
			if status.EventsToday != test.today || !status.LastAt.Equal(test.at) || len(fake.store.heard) != test.queries {
				t.Errorf("status %+v after %d queries", status, len(fake.store.heard))
			}
		})
	}
}
