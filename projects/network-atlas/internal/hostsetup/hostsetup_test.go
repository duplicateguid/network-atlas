package hostsetup

import (
	"errors"
	"io"
	"os/exec"
	"reflect"
	"testing"
)

func TestHostsEntryPresent(t *testing.T) {
	for _, test := range []struct {
		content string
		want    bool
	}{
		{"127.0.0.1 network-atlas\n", true},
		{"127.0.0.1 localhost network-atlas # local\n", true},
		{"# 127.0.0.1 network-atlas\n", false},
		{"127.0.0.1 network-atlas.local\n", false},
		{"127.0.0.2 network-atlas\n", false},
		{"::1 network-atlas\n", false},
	} {
		if got := hostsContainsEntry(test.content); got != test.want {
			t.Errorf("hostsContainsEntry(%q)=%t", test.content, got)
		}
	}
}

func TestCheck(t *testing.T) {
	original := readFile
	t.Cleanup(func() { readFile = original })
	readFile = func(path string) ([]byte, error) {
		if path != "/etc/hosts" {
			t.Fatalf("unexpected path %q", path)
		}
		return []byte("127.0.0.1 network-atlas\n"), nil
	}
	if result := Check(); !result.Ready() {
		t.Fatalf("unexpected setup result: %#v", result)
	}
	readFile = func(string) ([]byte, error) { return nil, errors.New("denied") }
	if Check().Ready() {
		t.Fatal("unreadable hosts file should not be considered ready")
	}
}

func TestEnsureHostsEntry(t *testing.T) {
	originalRead, originalRun := readFile, runCommand
	t.Cleanup(func() { readFile, runCommand = originalRead, originalRun })
	hosts := "127.0.0.1 localhost\n"
	readFile = func(string) ([]byte, error) { return []byte(hosts), nil }
	calls := 0
	runCommand = func(cmd *exec.Cmd) error {
		calls++
		switch calls {
		case 1:
			if !reflect.DeepEqual(cmd.Args, []string{"sudo", "-v"}) {
				t.Fatalf("validation command: %v", cmd.Args)
			}
		case 2:
			if !reflect.DeepEqual(cmd.Args, []string{"sudo", "-n", "tee", "-a", "/etc/hosts"}) {
				t.Fatalf("append command: %v", cmd.Args)
			}
			entry, err := io.ReadAll(cmd.Stdin)
			if err != nil || string(entry) != "127.0.0.1 network-atlas\n" {
				t.Fatalf("hosts entry %q, err=%v", entry, err)
			}
			hosts += string(entry)
		}
		return nil
	}
	if err := EnsureHostsEntry(); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("command calls=%d, want 2", calls)
	}
	if err := EnsureHostsEntry(); err != nil || calls != 2 {
		t.Fatalf("existing entry triggered sudo: calls=%d err=%v", calls, err)
	}
}

func TestEnsureHostsEntryErrors(t *testing.T) {
	originalRead, originalRun := readFile, runCommand
	t.Cleanup(func() { readFile, runCommand = originalRead, originalRun })
	readFile = func(string) ([]byte, error) { return []byte("127.0.0.1 localhost\n"), nil }
	runCommand = func(*exec.Cmd) error { return errors.New("cancelled") }
	if err := EnsureHostsEntry(); err == nil {
		t.Fatal("expected sudo validation error")
	}
	calls := 0
	runCommand = func(*exec.Cmd) error {
		calls++
		if calls == 2 {
			return errors.New("write failed")
		}
		return nil
	}
	if err := EnsureHostsEntry(); err == nil {
		t.Fatal("expected hosts write error")
	}
	runCommand = func(*exec.Cmd) error { return nil }
	if err := EnsureHostsEntry(); err == nil {
		t.Fatal("expected missing persisted entry error")
	}
}
