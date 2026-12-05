package daemon

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/config"
)

func isolateDaemon(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	originalHome, originalExecutable, originalEval := userHomeDir, osExecutable, evalSymlinks
	originalSystemctl, originalHealthy, originalActive, originalLinger := systemctlFn, healthyFn, isActiveFn, lingerFn
	userHomeDir = func() (string, error) { return root, nil }
	osExecutable = func() (string, error) { return "/usr/local/bin/network-atlas", nil }
	evalSymlinks = func(path string) (string, error) { return path, nil }
	healthyFn = func(*config.Config) bool { return true }
	isActiveFn = func() bool { return true }
	lingerFn = func() error { return nil }
	t.Cleanup(func() {
		userHomeDir, osExecutable, evalSymlinks = originalHome, originalExecutable, originalEval
		systemctlFn, healthyFn, isActiveFn, lingerFn = originalSystemctl, originalHealthy, originalActive, originalLinger
	})
}

func TestInstallLifecycleAndRemove(t *testing.T) {
	isolateDaemon(t)
	var calls []string
	systemctlFn = func(args ...string) error { calls = append(calls, strings.Join(args, " ")); return nil }
	root := filepath.Join(t.TempDir(), "captures")
	if err := Install(root); err != nil {
		t.Fatal(err)
	}
	unit, err := os.ReadFile(UnitPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unit), "ExecStart=\"/usr/local/bin/network-atlas\" daemon foreground") || !strings.Contains(string(unit), "WantedBy=default.target") {
		t.Fatalf("unexpected unit: %s", unit)
	}
	cfg, err := config.Load()
	if err != nil || cfg.DataRoot != filepath.Join(root, "network-data") {
		t.Fatalf("config=%#v err=%v", cfg, err)
	}
	var status bytes.Buffer
	if err := Status(&status); err != nil || !strings.Contains(status.String(), "https://") {
		t.Fatalf("status=%q err=%v", status.String(), err)
	}
	if err := Restart(); err != nil {
		t.Fatal(err)
	}
	if err := Stop(); err != nil {
		t.Fatal(err)
	}
	if err := Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(UnitPath()); !os.IsNotExist(err) {
		t.Fatal("unit was not removed")
	}
	for _, expected := range []string{"daemon-reload", "enable network-atlas", "start network-atlas", "restart network-atlas", "stop network-atlas", "disable network-atlas"} {
		found := false
		for _, call := range calls {
			found = found || call == expected
		}
		if !found {
			t.Errorf("missing systemctl call %q in %v", expected, calls)
		}
	}
}

func TestRotatingWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "network-atlas.log")
	writer, err := NewRotatingWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(bytes.Repeat([]byte("a"), maxLogSize)); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("next")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	archive, err := os.Open(archivePath(path, 1))
	if err != nil {
		t.Fatal(err)
	}
	compressed, err := gzip.NewReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(compressed)
	if err != nil || len(data) != maxLogSize {
		t.Fatalf("archive size=%d err=%v", len(data), err)
	}
	compressed.Close()
	archive.Close()
	current, _ := os.ReadFile(path)
	if string(current) != "next" {
		t.Fatalf("unexpected current log: %q", current)
	}
}

func TestDaemonFailuresStatusAndLogs(t *testing.T) {
	isolateDaemon(t)
	if !IsActive() || !EnableLinger() {
		t.Fatal("active or linger helper returned false")
	}
	isActiveFn = func() bool { return false }
	var status bytes.Buffer
	if err := Status(&status); err != nil || !strings.Contains(status.String(), "not running") {
		t.Fatalf("status=%q err=%v", status.String(), err)
	}
	healthyFn = func(*config.Config) bool { return false }
	systemctlFn = func(...string) error { return nil }
	if err := Start(); err == nil {
		t.Fatal("expected failed readiness")
	}
	if err := Restart(); err == nil {
		t.Fatal("expected failed restart readiness")
	}
	systemctlFn = func(...string) error { return errors.New("systemctl failed") }
	if err := Start(); err == nil || Stop() == nil || Restart() == nil {
		t.Fatal("expected systemctl errors")
	}
	if err := os.MkdirAll(filepath.Dir(LogPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(LogPath(), []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	if err := Logs(&logs, 1, false); err != nil || logs.String() != "two\n" {
		t.Fatalf("logs=%q err=%v", logs.String(), err)
	}
}

func TestSystemctlImplementation(t *testing.T) {
	directory := t.TempDir()
	output := filepath.Join(directory, "args")
	script := "#!/bin/sh\nprintf '%s' \"$*\" > \"" + output + "\"\n"
	if err := os.WriteFile(filepath.Join(directory, "systemctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", directory)
	if err := systemctlImpl("status", ServiceName); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(output)
	if string(data) != "--user status network-atlas" {
		t.Fatalf("unexpected arguments: %q", data)
	}
}

func TestRotatingWriterCloseIdempotent(t *testing.T) {
	writer, err := NewRotatingWriter(filepath.Join(t.TempDir(), "atlas.log"))
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil || writer.Close() != nil {
		t.Fatal("close was not idempotent")
	}
	if _, err := writer.Write([]byte("closed")); err == nil {
		t.Fatal("write after close succeeded")
	}
}
