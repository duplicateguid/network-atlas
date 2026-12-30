package parse

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/identity"
	"udit.ca/network-atlas/internal/model"
)

const runName = "20260101-000000"

// runFiles is the run that the snapshot generator is tested with.
func runFiles() map[string]string {
	return map[string]string{
		fileMetadata:              "Collected: 2026-01-01T00:00:00+00:00\nHostname: test-host\nKernel: Linux test x86_64\n",
		fileComplete:              "Collection finished: now\n",
		fileInterfaces:            "2: enp1s0: <UP>\n    link/ether aa:bb:cc:dd:ee:ff\n    inet 192.168.1.2/24 scope global enp1s0\n",
		fileRoutes:                "default via 192.168.1.1 dev enp1s0 src 192.168.1.2\n",
		fileNeighbours:            "192.168.1.1 dev enp1s0 lladdr ac:39:3d:c6:ad:d4 REACHABLE\n",
		"nmap-192.168.1.0_24.txt": "Nmap scan report for 192.168.1.1\nHost is up (0.0010s latency).\n",
		fileMDNS: "= enp1s0 IPv4 eero _eerogw._tcp local\n" +
			"   hostname = [eero.local]\n   address = [192.168.1.1]\n   port = [80]\n   txt = []\n",
		fileSockets: "tcp LISTEN 0 10 0.0.0.0:22 0.0.0.0:* users:((\"sshd\",pid=1,fd=1))\n",
		fileUSB:     "Bus 001 Device 002: ID 046d:08e5 Logitech, Inc. C920 PRO HD Webcam\n",
		filePCI:     "04:00.0 Ethernet controller [0200]: Realtek RTL8111 [10ec:8168]\n",
	}
}

func writeRun(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	directory := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, content := range files {
		if err := os.WriteFile(filepath.Join(directory, file), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return directory
}

func readRun(t *testing.T, files map[string]string) Result {
	t.Helper()
	result, err := Run(writeRun(t, runName, files), model.TierSweep)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func sourcesOf(result Result) []string {
	sources := map[string]bool{}
	for _, seen := range result.Observations {
		sources[seen.Source] = true
	}
	return slices.Sorted(maps.Keys(sources))
}

func TestRun(t *testing.T) {
	files := runFiles()
	files[fileBluetoothController] = "Controller 00:00:5E:00:53:01 (public)\n"
	files[fileBluetoothPaired] = "Command: bluetoothctl\nExit status: 0\n"
	files[fileBluetoothConnected] = "Command: bluetoothctl\nExit status: 0\n"
	result := readRun(t, files)
	checkFacts(t, result.Observations)
	equal(t, "host", result.Host, model.Host{Hostname: "test-host", Kernel: "Linux test x86_64", Interface: "enp1s0"})
	equal(t, "time", result.At.Equal(testTime), true)
	equal(t, "sources", sourcesOf(result), []string{
		model.SourceBluetooth, model.SourceIP, model.SourcePCI, model.SourceUSB, model.SourceMDNS,
		model.SourceMetadata, model.SourceNeighbour, model.SourceNmap, model.SourceSockets,
	})
}

func TestRunLeavesOutFailedLists(t *testing.T) {
	files := runFiles()
	for _, file := range []string{fileInterfaces, fileSockets, fileUSB, filePCI, fileBluetoothPaired} {
		files[file] += "Exit status: 124\n"
	}
	files[fileMDNS] += "Exit status: 124\n"
	files[fileBluetoothController] = "Exit status: 0\n"
	files[fileBluetoothConnected] = "Exit status: 0\n"
	equal(t, "sources", sourcesOf(readRun(t, files)), []string{
		model.SourceIP, model.SourceMDNS, model.SourceMetadata, model.SourceNeighbour, model.SourceNmap,
	})
}

func TestRunTimeAndHostnameFallBack(t *testing.T) {
	directory := writeRun(t, runName+"-1", map[string]string{fileComplete: "done"})
	result, err := Run(directory, model.TierInventory)
	if err != nil {
		t.Fatal(err)
	}
	hostname, _ := os.Hostname()
	equal(t, "hostname", result.Host.Hostname, hostname)
	equal(t, "time", result.At, time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local))
}

func TestRunErrors(t *testing.T) {
	if _, err := Run(t.TempDir(), model.TierSweep); !errors.Is(err, ErrIncomplete) {
		t.Errorf("incomplete run: %v", err)
	}
	if _, err := Run(writeRun(t, "other", map[string]string{fileComplete: ""}), model.TierSweep); err == nil {
		t.Error("a run without a time was read")
	}
	notDirectory := filepath.Join(writeRun(t, "file", map[string]string{"plain": ""}), "plain")
	if _, err := Run(notDirectory, model.TierSweep); err == nil || errors.Is(err, ErrIncomplete) {
		t.Errorf("a file as run: %v", err)
	}
	unreadable := writeRun(t, runName, map[string]string{fileComplete: ""})
	if err := os.Mkdir(filepath.Join(unreadable, fileUSB), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(unreadable, model.TierSweep); err == nil {
		t.Error("an unreadable capture was passed over")
	}
}

// memory is a store of devices for one Merger.
type memory struct {
	host    model.Host
	devices []model.Device
}

func (m *memory) Devices(context.Context) ([]model.Device, error) {
	return slices.Clone(m.devices), nil
}
func (m *memory) Host(context.Context) (model.Host, error)   { return m.host, nil }
func (m *memory) DeleteDevice(context.Context, string) error { return nil }
func (m *memory) Changes(context.Context, model.ChangeFilter) ([]model.Change, error) {
	return nil, nil
}

func (m *memory) Device(_ context.Context, id string) (model.Device, error) {
	index := slices.IndexFunc(m.devices, func(device model.Device) bool { return device.ID == id })
	if index < 0 {
		return model.Device{}, model.ErrNotFound
	}
	return m.devices[index], nil
}

func (m *memory) Apply(_ context.Context, update model.Update) ([]model.Change, error) {
	for _, device := range update.Devices {
		m.devices = slices.DeleteFunc(m.devices, func(held model.Device) bool { return held.ID == device.ID })
		m.devices = append(m.devices, device)
	}
	return update.Changes, nil
}

type unclassified struct{}

func (unclassified) Classify(device model.Device) model.Device { return device }

type noEvents struct{}

func (noEvents) Publish(model.Event)                          {}
func (noEvents) Subscribe(context.Context) <-chan model.Event { return nil }

// What a run gives must make the devices that the snapshot generator made of it.
func TestRunMergesIntoDevices(t *testing.T) {
	result := readRun(t, runFiles())
	store := &memory{host: result.Host}
	merger, err := identity.New(identity.Options{Store: store, Classifier: unclassified{}, Events: noEvents{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := merger.Observe(t.Context(), result.Observations); err != nil {
		t.Fatal(err)
	}
	if len(store.devices) != 2 {
		t.Fatalf("got %d devices: %+v", len(store.devices), store.devices)
	}
	for _, device := range store.devices {
		if device.ThisMachine {
			equal(t, "own MAC", device.MAC, "aa:bb:cc:dd:ee:ff")
			equal(t, "peripherals", len(device.Peripherals), 2)
			equal(t, "sockets", len(device.Services), 1)
			continue
		}
		equal(t, "MAC", device.MAC, testMAC)
		equal(t, "gateway", device.Gateway, true)
		equal(t, "reach", device.Reach, model.ReachAnswered)
		equal(t, "service", device.Services[0].Name, "_eerogw._tcp")
		equal(t, "first seen", device.FirstSeen.Equal(testTime), true)
		equal(t, "seen by", len(device.LastSeenBy), 3)
	}
}
