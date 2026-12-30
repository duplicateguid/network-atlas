package collector

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/parse"
)

func TestTiersRunTheirCollectors(t *testing.T) {
	tests := []struct {
		tier     model.Tier
		captures []string
	}{
		{sweep, []string{
			marker, "ip-addresses", "ip-neighbors-after", "ip-neighbors-before", "ipv4-connected-routes", "ipv4-routes",
			"metadata", homeScan,
		}},
		{inventory, []string{
			"bluetooth-connected", "bluetooth-controller", "bluetooth-paired", marker, "ip-addresses", "ip-links",
			"ip-neighbors-after", "ipv4-routes", "ipv6-routes", "local-sockets", "mdns-address-names", "mdns-services",
			"metadata", "networkctl-status", "nmcli-device-details", "nmcli-status", "pci-devices", "usb-devices", "usb-tree",
		}},
	}
	for _, test := range tests {
		t.Run(string(test.tier), func(t *testing.T) {
			result := mustRun(t, newTestRunner(t, &fakeTools{}), request(test.tier, home))
			entries, err := os.ReadDir(result.Directory)
			if err != nil {
				t.Fatal(err)
			}
			var names, states []string
			for _, entry := range entries {
				names = append(names, strings.TrimSuffix(entry.Name(), captureExtension))
			}
			equalLists(t, "captures", names, test.captures)
			for _, state := range result.States {
				states = append(states, state.Name)
				checkStatus(t, state, model.CollectorOK, 0)
				if state.Label == "" || state.LastRunAt.IsZero() || state.Tier == model.TierListen {
					t.Errorf("incomplete state %+v", state)
				}
			}
			if !slices.IsSorted(states) || slices.Contains(states, model.SourceNeighbour) || slices.Contains(states, model.SourceMDNS) {
				t.Errorf("states %q", states)
			}
		})
	}
}

func TestRunRefusesOtherTiers(t *testing.T) {
	for _, tier := range []model.Tier{model.TierListen, "other", ""} {
		if _, err := newTestRunner(t, &fakeTools{}).Run(t.Context(), request(tier), nil); !errors.Is(err, model.ErrInvalid) {
			t.Errorf("tier %q: %v", tier, err)
		}
	}
}

// Each local capture waits here until all of them run.
func TestCapturesRunAtTheSameTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wanted := 0
		for _, one := range localCaptures {
			if one.inAny(inventoryOnly) {
				wanted++
			}
		}
		var mu sync.Mutex
		running, together := 0, make(chan struct{})
		tools := &fakeTools{before: func(ctx context.Context, line string) {
			if strings.HasPrefix(line, "systemctl") {
				return
			}
			mu.Lock()
			if running++; running == wanted {
				close(together)
			}
			mu.Unlock()
			select {
			case <-together:
			case <-ctx.Done():
			}
		}}
		for _, state := range mustRun(t, newTestRunner(t, tools), request(inventory)).States {
			if state.Status == model.CollectorTimeout {
				t.Errorf("%s waited for the others in vain", state.Name)
			}
		}
	})
}

func TestStatesOfOutcomes(t *testing.T) {
	tools := &fakeTools{missing: []string{"lspci"}, answers: map[string]commandResult{
		"lsusb":    {stdout: "Bus 001", stderr: "first\nno \x1b[31maccess\n", exitCode: 3},
		"lsusb -t": {exitCode: 4},
	}}
	result := mustRun(t, newTestRunner(t, tools), request(inventory))
	tests := []struct {
		name    string
		status  model.CollectorStatus
		summary string
		exit    int
		capture string
	}{
		{"ip-links", model.CollectorOK, "", 0, "\nExit status: 0\n"},
		{"usb-devices", model.CollectorFailed, "no [31maccess", 3, "Bus 001first\nno \x1b[31maccess\n\nExit status: 3\n"},
		{"usb-tree", model.CollectorFailed, "Exited with status 4.", 4, "Command: lsusb -t\n"},
		{"pci-devices", model.CollectorUnavailable, "lspci is not installed.", -1, "Unavailable command: lspci\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state := stateOf(t, result, test.name)
			checkStatus(t, state, test.status, 0)
			equal(t, "summary", state.Summary, test.summary)
			equal(t, "tier", state.Tier, inventory)
			equal(t, "file", state.SourceFile, test.name+captureExtension)
			if (state.ExitCode == nil) != (test.exit < 0) || (state.ExitCode != nil && *state.ExitCode != test.exit) {
				t.Errorf("exit code %v, want %d", state.ExitCode, test.exit)
			}
			contains(t, readCapture(t, result.Directory, test.name), test.capture)
		})
	}
}

func TestRunCancelled(t *testing.T) {
	for _, during := range []string{"ip -4 route show", toolProbe, "avahi-browse", toolLookup} {
		t.Run(during, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tools := &fakeTools{
				answers: map[string]commandResult{"ip neigh": {stdout: "192.168.50.1 dev eth0 REACHABLE\n"}},
				before: func(_ context.Context, line string) {
					if strings.HasPrefix(line, during) {
						cancel()
					}
				},
			}
			tier := inventory
			if during == toolProbe {
				tier = sweep
			}
			result, err := newTestRunner(t, tools).Run(ctx, request(tier, home), nil)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("got %v", err)
			}
			equal(t, "marked complete", hasCapture(result.Directory, marker), false)
			equal(t, "probed", len(result.Probed), 0)
			for _, state := range result.States {
				if state.Status != model.CollectorOK {
					t.Errorf("the end of the run counts against %+v", state)
				}
			}
			for _, name := range []string{hostProbes.name, nameLookups.name} {
				equal(t, name+" has a state", hasState(result, name), false)
			}
		})
	}
}

func TestRunCancelledBeforeItStarts(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	runner := newTestRunner(t, &fakeTools{})
	if _, err := runner.Run(ctx, request(sweep, home), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(runner.root); !os.IsNotExist(err) {
		t.Errorf("a run directory was made: %v", err)
	}
}

// A deadline of the caller is no timeout of the tool that it stops.
func TestRunDeadlineOfCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		tools := &fakeTools{answers: map[string]commandResult{toolBluetooth: {stderr: hangs}}}
		result, err := newTestRunner(t, tools).Run(ctx, request(inventory, home), nil)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v", err)
		}
		equal(t, "has a state", hasState(result, "bluetooth-paired"), false)
		contains(t, readCapture(t, result.Directory, "bluetooth-paired"), "Exit status: 130")
	})
}

func TestProgress(t *testing.T) {
	tools := &fakeTools{answers: map[string]commandResult{"nmap": {stdout: hostsFound}}}
	var got []model.ScanProgress
	_, err := newTestRunner(t, tools).Run(t.Context(), request(sweep, home, "192.168.60.0/31"), func(progress model.ScanProgress) {
		got = append(got, progress)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 6 {
		t.Fatalf("got %d reports: %+v", len(got), got)
	}
	target := home + ", 192.168.60.0/31"
	for index, want := range map[int]model.ScanProgress{
		0: {Step: 1, Steps: 3},
		1: {Step: 2, Steps: 3},
		2: {Step: 2, Steps: 3, Total: 256, Target: target},
		4: {Step: 2, Steps: 3, Total: 256, Target: target, Done: 256, Answered: 4},
		5: {Step: 3, Steps: 3, Total: 256, Done: 256, Answered: 4},
	} {
		equal(t, "progress", got[index], want)
	}
}

func TestOverlappingRuns(t *testing.T) {
	runner := newTestRunner(t, &fakeTools{})
	runner.now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	directories := make([]string, 6)
	var group sync.WaitGroup
	for index := range directories {
		group.Go(func() {
			result, err := runner.Run(t.Context(), request([]model.Tier{sweep, inventory}[index%2], home), nil)
			if err != nil {
				t.Error(err)
			}
			directories[index] = filepath.Base(result.Directory)
		})
	}
	group.Wait()
	slices.Sort(directories)
	equalLists(t, "directories", directories, []string{
		"20260101-000000", "20260101-000000-1", "20260101-000000-2", "20260101-000000-3", "20260101-000000-4", "20260101-000000-5",
	})
}

func TestRunReportsWhatItCannotWrite(t *testing.T) {
	root := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(root, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{Root: root}).Run(t.Context(), request(sweep), nil); err == nil {
		t.Error("a file served as root")
	}
	for _, line := range []string{"ip -4 route show proto", "nmap", "avahi-browse", "ip neigh", toolLookup} {
		t.Run(line, func(t *testing.T) {
			tools := &fakeTools{answers: map[string]commandResult{"ip neigh": {stdout: "192.168.50.1 dev eth0 REACHABLE\n"}}}
			runner := newTestRunner(t, tools)
			tools.before = func(_ context.Context, ran string) {
				if strings.HasPrefix(ran, line) {
					// Renaming is atomic, while other captures are written.
					_ = os.Rename(runner.root, runner.root+".gone")
				}
			}
			tier := sweep
			if strings.HasPrefix(line, "avahi") {
				tier = inventory
			}
			if _, err := runner.Run(t.Context(), request(tier, home), nil); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("got %v", err)
			}
		})
	}
}

// What a run leaves must be what the parsers read.
func TestRunsCanBeParsed(t *testing.T) {
	tools := &fakeTools{answers: map[string]commandResult{
		"ip -details address": {stdout: "2: eth0: <UP>\n    link/ether 00:00:5e:00:53:01\n    inet 192.168.50.2/24 scope global eth0\n"},
		"ip -4 route show":    {stdout: "default via 192.168.50.1 dev eth0\n"},
		"ip neigh":            {stdout: "192.168.50.1 dev eth0 lladdr 00:00:5e:00:53:02 REACHABLE\n"},
		"nmap":                {stdout: hostsFound},
		"avahi-browse": {stdout: "= eth0 IPv4 Office TV _googlecast._tcp local\n" +
			"   hostname = [tv.local]\n   address = [192.168.50.7]\n   port = [8009]\n   txt = []\n"},
		toolLookup: {stdout: "192.168.50.1\trouter.local\n"},
		"lsusb":    {stdout: "Bus 001 Device 002: ID 046d:08e5 Logitech, Inc. C920 PRO HD Webcam\n"},
	}}
	runner := newTestRunner(t, tools)
	for tier, want := range map[model.Tier][]string{
		sweep: {model.SourceIP, model.SourceMetadata, model.SourceNeighbour, model.SourceNmap},
		inventory: {
			model.SourceBluetooth, model.SourceIP, model.SourcePCI, model.SourceUSB, model.SourceMDNS, model.SourceMetadata,
			model.SourceNeighbour, model.SourceSockets,
		},
	} {
		parsed, err := parse.Run(mustRun(t, runner, request(tier, home)).Directory, tier)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "interface", parsed.Host.Interface, "eth0")
		sources := map[string]bool{}
		for _, seen := range parsed.Observations {
			sources[seen.Source] = true
			for _, service := range seen.Services {
				equal(t, "service", service.Name, "_googlecast._tcp")
			}
		}
		slices.Sort(want)
		equalLists(t, string(tier)+" sources", slices.Sorted(maps.Keys(sources)), want)
	}
	equalLists(t, "browse", tools.ran("avahi-browse"), []string{"avahi-browse -artk"})
}

func TestCollect(t *testing.T) {
	tools := &fakeTools{answers: map[string]commandResult{
		"ip -4 route show proto": {stdout: "192.168.50.0/24 dev eth0\n8.8.8.0/24 dev eth1\ninvalid\n"},
		"ip neigh":               {stdout: "192.168.50.2 dev eth0\n192.168.50.3 dev eth0\nfd00::2 dev eth0\n"},
		toolLookup:               {stdout: "host.local\n"},
	}}
	var log strings.Builder
	runner := newTestRunner(t, tools)
	runner.log = &log
	directory, err := runner.collectAll(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "scans", len(tools.ran(toolProbe)), 1)
	contains(t, readCapture(t, directory, homeScan), "Exit status: 0")
	contains(t, readCapture(t, directory, "nmap-8.8.8.0_24"), "Skipped non-private")
	equal(t, "names", strings.Count(readCapture(t, directory, nameLookups.name), "host.local"), 2)
	contains(t, readCapture(t, directory, marker), "Collection finished: ")
	contains(t, log.String(), "Network discovery output: "+directory, "Saved usb-devices.txt (exit 0)")
}

func TestCollectWithoutRoutesOrResolver(t *testing.T) {
	tools := &fakeTools{missing: []string{toolLookup}}
	directory, err := newTestRunner(t, tools).collectAll(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	contains(t, readCapture(t, directory, "nmap-discovery"), "No directly connected IPv4 subnets")
	contains(t, readCapture(t, directory, nameLookups.name), "Unavailable command")
	equal(t, "browses", len(tools.ran("avahi-browse")), 1)
}

// The tools are scripts on PATH here, so that nothing reaches the network.
func TestCollectRunsCommandsOnPath(t *testing.T) {
	path := t.TempDir()
	t.Setenv("PATH", path)
	for name, script := range map[string]string{
		"ip":        `case "$*" in *proto*) echo "192.168.50.0/24 dev eth0";; *) echo "said $*";; esac`,
		toolProbe:   `echo "probed $*"; exit 2`,
		"systemctl": `echo inactive; echo active; exit 3`,
	} {
		if err := os.WriteFile(filepath.Join(path, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	directory, err := Collect(t.Context(), filepath.Join(t.TempDir(), "runs"), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	contains(t, readCapture(t, directory, "ip-links"), "said -details -s link show")
	contains(t, readCapture(t, directory, homeScan), "probed -sn -R --max-retries 1 --host-timeout 10s "+home, "Exit status: 2")
	contains(t, readCapture(t, directory, "usb-devices"), "Unavailable command: lsusb")
	equal(t, "networkctl capture", hasCapture(directory, "networkctl-status"), true)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if directory, err := Collect(ctx, t.TempDir(), nil); directory != "" || !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %q, %v", directory, err)
	}
}
