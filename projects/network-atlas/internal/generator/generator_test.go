package generator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeRun(t *testing.T) string {
	t.Helper()
	run := filepath.Join(t.TempDir(), "20260101-000000")
	if err := os.Mkdir(run, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"metadata.txt":            "Collected: 2026-01-01T00:00:00+00:00\nHostname: test-host\nKernel: Linux test x86_64\n",
		"collection-complete.txt": "Collection finished: now\n",
		"ip-addresses.txt":        "2: enp1s0: <UP>\n    link/ether aa:bb:cc:dd:ee:ff\n    inet 192.168.1.2/24 scope global enp1s0\n",
		"ipv4-routes.txt":         "default via 192.168.1.1 dev enp1s0 src 192.168.1.2\n",
		"ip-neighbors-after.txt":  "192.168.1.1 dev enp1s0 lladdr ac:39:3d:c6:ad:d4 REACHABLE\n",
		"nmap-192.168.1.0_24.txt": "Nmap scan report for 192.168.1.1\nHost is up (0.0010s latency).\n",
		"mdns-services.txt": "= enp1s0 IPv4 eero _eerogw._tcp local\n" +
			"   hostname = [eero.local]\n   address = [192.168.1.1]\n   port = [80]\n   txt = []\n",
		"local-sockets.txt": "tcp LISTEN 0 10 0.0.0.0:22 0.0.0.0:* users:((\"sshd\",pid=1,fd=1))\n",
		"usb-devices.txt":   "Bus 001 Device 002: ID 046d:08e5 Logitech, Inc. C920 PRO HD Webcam\n",
		"pci-devices.txt":   "04:00.0 Ethernet controller [0200]: Realtek RTL8111 [10ec:8168]\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(run, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return run
}

func TestParsers(t *testing.T) {
	hosts := parseNmap("Nmap scan report for router.local (192.168.1.1)\nHost is up (0.0020s latency).\n")
	if hosts["192.168.1.1"].hostname != "router.local" || hosts["192.168.1.1"].latency != "2 ms" {
		t.Fatalf("unexpected nmap result: %#v", hosts)
	}
	records := parseMDNS("= eth0 IPv4 Office display _googlecast._tcp local\n hostname = [hub.local]\n address = [192.168.1.4]\n port = [8009]\n txt = [\"fn=Office display\" \"md=Google Nest Hub\"]\n")
	if len(records) != 1 || records[0].hostname != "hub.local" || records[0].port == nil || *records[0].port != 8009 {
		t.Fatalf("unexpected mDNS result: %#v", records)
	}
	friendly, model := networkModel(records)
	if friendly != "Office display" || model != "Google Nest Hub" {
		t.Fatalf("unexpected model: %q %q", friendly, model)
	}
}

func TestGenerateCorrelatesAllCategories(t *testing.T) {
	run := writeRun(t)
	originalNow := now
	now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC) }
	t.Cleanup(func() { now = originalNow })
	snapshot, err := GenerateSnapshot(run)
	if err != nil {
		t.Fatal(err)
	}
	categories := map[string]bool{}
	var gatewayFound bool
	for _, node := range snapshot.Nodes {
		categories[node.Category] = true
		if node.Address == "192.168.1.1" {
			gatewayFound = true
			if node.Status != "online" || node.Kind != "router" || len(node.Services) != 1 || *node.Services[0].Port != 80 {
				t.Fatalf("unexpected gateway: %#v", node)
			}
			if node.Facts["Source"] != "Nmap · neighbor · mDNS" || node.Facts["Host latency"] != "1 ms" {
				t.Fatalf("unexpected gateway facts: %#v", node.Facts)
			}
		}
	}
	for _, category := range []string{"network", "usb", "internal", "service"} {
		if !categories[category] {
			t.Errorf("missing category %s", category)
		}
	}
	if !gatewayFound || snapshot.Host.Hostname != "test-host" || snapshot.GeneratedAt != "2026-01-01T00:00:01Z" {
		t.Fatalf("unexpected snapshot metadata: %#v", snapshot)
	}
}

func TestGenerateRejectsIncompleteAndPreservesPublished(t *testing.T) {
	run := writeRun(t)
	latest := filepath.Join(filepath.Dir(run), "latest.json")
	if err := os.WriteFile(latest, []byte("{\"valid\": true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(run, "collection-complete.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(run, true); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("expected incomplete error, got %v", err)
	}
	data, _ := os.ReadFile(latest)
	if string(data) != "{\"valid\": true}\n" {
		t.Fatalf("published snapshot changed: %s", data)
	}
}

func TestFailedCollectorMarksSnapshotPartial(t *testing.T) {
	run := writeRun(t)
	if err := os.WriteFile(filepath.Join(run, "bluetooth-controller.txt"), []byte("Exit status: 124\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := GenerateSnapshot(run)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Status != "partial" || len(snapshot.Warnings) == 0 || snapshot.Warnings[0].Collector != "bluetooth-controller" {
		t.Fatalf("unexpected partial status: %#v", snapshot)
	}
}

func TestGeneratePublishAndLatestRun(t *testing.T) {
	run := writeRun(t)
	older := filepath.Join(filepath.Dir(run), "20250101-000000")
	if err := os.MkdirAll(older, 0o755); err != nil {
		t.Fatal(err)
	}
	latest, err := LatestRun(filepath.Dir(run))
	if err != nil || latest != run {
		t.Fatalf("latest=%q err=%v", latest, err)
	}
	destination, err := Generate(run, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{destination, filepath.Join(filepath.Dir(run), "latest.json")} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var document map[string]any
		if err := json.Unmarshal(data, &document); err != nil || document["snapshotId"] != "20260101-000000" {
			t.Fatalf("invalid generated JSON at %s: %v", path, err)
		}
	}
}

func TestSmallHelpersAndEmptyRuns(t *testing.T) {
	if value := intPointer(3); *value != 3 {
		t.Fatal("unexpected pointer")
	}
	values := sortedIPv4(map[string]struct{}{"not-ip": {}, "192.168.1.2": {}, "also-invalid": {}})
	if len(values) != 3 {
		t.Fatal("unexpected sorted values")
	}
	if _, err := LatestRun(t.TempDir()); err == nil {
		t.Fatal("expected no-runs error")
	}
	if _, err := LatestRun(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected missing-root error")
	}
	run := writeRun(t)
	if err := os.WriteFile(filepath.Join(run, "mdns-services.txt"), []byte("= eth0 IPv4 display _googlecast._tcp local\n hostname=[hub.local]\n address=[192.168.1.4]\n port=[80]\n txt=[\"md=Google Nest Hub\"]\n= eth0 IPv4 display _googlecast._tcp local\n hostname=[hub.local]\n address=[192.168.1.4]\n port=[80]\n txt=[\"md=Google Nest Mini\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := GenerateSnapshot(run)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range snapshot.Nodes {
		if node.Address == "192.168.1.4" && len(node.Services) != 1 {
			t.Fatalf("duplicate service was not replaced: %#v", node.Services)
		}
	}
}
