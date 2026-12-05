package collector

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRunner struct {
	look    func(string) (string, error)
	runFunc func(context.Context, string, ...string) commandResult
}

func (f fakeRunner) lookPath(name string) (string, error) {
	if f.look != nil {
		return f.look(name)
	}
	return "/bin/" + name, nil
}

func (f fakeRunner) run(ctx context.Context, name string, args ...string) commandResult {
	if f.runFunc != nil {
		return f.runFunc(ctx, name, args...)
	}
	return commandResult{}
}

func TestSystemRunnerAndPublicCollect(t *testing.T) {
	runner := systemRunner{}
	path, err := runner.lookPath("sh")
	if err != nil {
		t.Skip("sh is unavailable")
	}
	result := runner.run(context.Background(), path, "-c", "printf output; printf error >&2; exit 3")
	if result.stdout != "output" || result.stderr != "error" || result.exitCode != 3 {
		t.Fatalf("unexpected result: %#v", result)
	}
	result = runner.run(context.Background(), filepath.Join(t.TempDir(), "missing"))
	if result.exitCode == 0 || result.stderr == "" {
		t.Fatalf("unexpected missing executable result: %#v", result)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := Collect(context.Background(), filepath.Join(t.TempDir(), "runs"), io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestPrivateNetwork(t *testing.T) {
	for _, value := range []string{"192.168.4.0/22", "10.20.30.0/24", "172.16.0.0/16"} {
		if !privateNetwork(value) {
			t.Errorf("expected %s to be private", value)
		}
	}
	for _, value := range []string{"172.32.0.0/16", "8.8.8.0/24", "fdb3::/64", "not-a-network"} {
		if privateNetwork(value) {
			t.Errorf("expected %s not to be private", value)
		}
	}
}

func TestRunCapture(t *testing.T) {
	directory := t.TempDir()
	var output strings.Builder
	now := func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	missing := fakeRunner{look: func(string) (string, error) { return "", errors.New("missing") }}
	status, err := runCapture(context.Background(), directory, "missing", []string{"missing", "argument"}, time.Second, &output, missing, now)
	if err != nil || status != 127 {
		t.Fatalf("status=%d err=%v", status, err)
	}
	data, _ := os.ReadFile(filepath.Join(directory, "missing.txt"))
	if string(data) != "Unavailable command: missing\n" {
		t.Fatalf("unexpected missing capture: %q", data)
	}

	run := fakeRunner{runFunc: func(context.Context, string, ...string) commandResult {
		return commandResult{stdout: "output", stderr: "error", exitCode: 3}
	}}
	status, err = runCapture(context.Background(), directory, "capture", []string{"tool", "argument"}, time.Second, &output, run, now)
	if err != nil || status != 3 {
		t.Fatalf("status=%d err=%v", status, err)
	}
	data, _ = os.ReadFile(filepath.Join(directory, "capture.txt"))
	for _, expected := range []string{"Command: tool argument", "outputerror", "Exit status: 3"} {
		if !strings.Contains(string(data), expected) {
			t.Errorf("capture does not contain %q: %s", expected, data)
		}
	}
}

func TestRunCaptureTimeout(t *testing.T) {
	directory := t.TempDir()
	run := fakeRunner{runFunc: func(ctx context.Context, _ string, _ ...string) commandResult {
		<-ctx.Done()
		return commandResult{stdout: "partial", stderr: "problem", exitCode: 1}
	}}
	status, err := runCapture(context.Background(), directory, "timeout", []string{"tool"}, time.Millisecond, io.Discard, run, time.Now)
	if err != nil || status != 124 {
		t.Fatalf("status=%d err=%v", status, err)
	}
	data, _ := os.ReadFile(filepath.Join(directory, "timeout.txt"))
	if !strings.Contains(string(data), "Timed out after 0.001 seconds") {
		t.Fatalf("timeout not recorded: %s", data)
	}
}

func TestRunCaptureCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	run := fakeRunner{runFunc: func(ctx context.Context, _ string, _ ...string) commandResult {
		<-ctx.Done()
		return commandResult{}
	}}
	status, err := runCapture(ctx, t.TempDir(), "canceled", []string{"tool"}, time.Second, io.Discard, run, time.Now)
	if err != nil || status != 130 {
		t.Fatalf("status=%d err=%v", status, err)
	}
}

func TestCollectScopesDiscoveryAndResolvesNeighbors(t *testing.T) {
	original := captures
	captures = []captureSpec{{name: "ipv4-connected-routes", command: []string{"ip"}, timeout: time.Second}}
	t.Cleanup(func() { captures = original })
	run := fakeRunner{
		look: func(name string) (string, error) {
			if name == "avahi-resolve-address" {
				return "/bin/avahi-resolve-address", nil
			}
			return "/bin/" + name, nil
		},
		runFunc: func(_ context.Context, name string, args ...string) commandResult {
			switch filepath.Base(name) {
			case "ip":
				if len(args) == 0 {
					return commandResult{stdout: "192.168.1.0/24 dev eth0\n8.8.8.0/24 dev eth1\ninvalid\n"}
				}
				return commandResult{stdout: "192.168.1.2 dev eth0\n192.168.1.3 dev eth0\nfd00::2 dev eth0\n"}
			case "avahi-resolve-address":
				return commandResult{stdout: "host.local\n"}
			default:
				return commandResult{}
			}
		},
	}
	fixed := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "20260101-000000"), 0o755); err != nil {
		t.Fatal(err)
	}
	destination, err := collect(context.Background(), root, io.Discard, run, func() time.Time { return fixed })
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(destination) != "20260101-000000-1" {
		t.Fatalf("unexpected destination: %s", destination)
	}
	if _, err := os.Stat(filepath.Join(destination, "nmap-192.168.1.0_24.txt")); err != nil {
		t.Fatal("private subnet was not scanned")
	}
	data, _ := os.ReadFile(filepath.Join(destination, "nmap-8.8.8.0_24.txt"))
	if !strings.Contains(string(data), "Skipped non-private") {
		t.Fatalf("public subnet was not skipped: %s", data)
	}
	data, _ = os.ReadFile(filepath.Join(destination, "mdns-address-names.txt"))
	if strings.Count(string(data), "host.local") != 2 {
		t.Fatalf("unexpected resolved names: %s", data)
	}
	if _, err := os.Stat(filepath.Join(destination, "collection-complete.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestCollectWithoutRoutesOrResolver(t *testing.T) {
	original := captures
	captures = []captureSpec{{name: "ipv4-connected-routes", command: []string{"ip"}, timeout: time.Second}}
	t.Cleanup(func() { captures = original })
	run := fakeRunner{
		look: func(name string) (string, error) {
			if name == "avahi-resolve-address" {
				return "", errors.New("missing")
			}
			return "/bin/" + name, nil
		},
	}
	root := t.TempDir()
	destination, err := collect(context.Background(), root, io.Discard, run, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(destination, "nmap-discovery.txt"))
	if !strings.Contains(string(data), "No directly connected IPv4 subnets") {
		t.Fatalf("unexpected discovery capture: %s", data)
	}
	data, _ = os.ReadFile(filepath.Join(destination, "mdns-address-names.txt"))
	if !strings.Contains(string(data), "Unavailable command") {
		t.Fatalf("unexpected resolver capture: %s", data)
	}
	if _, err := os.Stat(filepath.Join(destination, "collection-complete.txt")); err != nil {
		t.Fatal(err)
	}
}
