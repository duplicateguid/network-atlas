package hostsetup

import (
	"errors"
	"strings"
	"testing"
)

func TestHostsAndPrivilegedPorts(t *testing.T) {
	for _, test := range []struct {
		content string
		want    bool
	}{
		{"127.0.0.1 network-atlas\n", true},
		{"127.0.0.1 localhost network-atlas # local\n", true},
		{"# 127.0.0.1 network-atlas\n", false},
		{"127.0.0.1 network-atlas.local\n", false},
		{"::1 network-atlas\n", false},
	} {
		if got := hostsContainsEntry(test.content); got != test.want {
			t.Errorf("hostsContainsEntry(%q)=%t", test.content, got)
		}
	}
	original := readFile
	t.Cleanup(func() { readFile = original })
	files := map[string]string{"/etc/hosts": "127.0.0.1 network-atlas\n", unprivilegedPortStartPath: "443\n"}
	readFile = func(path string) ([]byte, error) {
		if content, ok := files[path]; ok {
			return []byte(content), nil
		}
		return nil, errors.New("missing")
	}
	result := Check(true)
	if !result.Ready() || result.PrivilegedPort != 443 || len(result.ManualSteps) != 0 {
		t.Fatalf("unexpected HTTPS setup: %#v", result)
	}
	if !HostsEntryPresent() || !CanBindPrivilegedPort(443) || CanBindPrivilegedPort(80) {
		t.Fatal("host or privileged-port check failed")
	}
	files["/etc/hosts"] = "127.0.0.1 localhost\n"
	files[unprivilegedPortStartPath] = "1024\n"
	result = Check(false)
	if result.Ready() || result.PrivilegedPort != 80 || len(result.ManualSteps) != 3 || !strings.Contains(strings.Join(result.ManualSteps, "\n"), "ip_unprivileged_port_start=80") {
		t.Fatalf("unexpected HTTP setup: %#v", result)
	}
	readFile = func(string) ([]byte, error) { return nil, errors.New("denied") }
	if HostsEntryPresent() || CanBindPrivilegedPort(443) {
		t.Fatal("unreadable setup should not be considered ready")
	}
}
