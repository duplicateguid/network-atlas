package hostsetup

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	Hostname                  = "network-atlas"
	unprivilegedPortStartPath = "/proc/sys/net/ipv4/ip_unprivileged_port_start"
	sysctlConfPath            = "/etc/sysctl.d/99-network-atlas-privileged-ports.conf"
)

var readFile = os.ReadFile

type Result struct {
	HostsEntryPresent bool
	PrivilegedPort    int
	CanBindPrivileged bool
	ManualSteps       []string
}

func (r Result) Ready() bool { return r.HostsEntryPresent && r.CanBindPrivileged }

func Check(tlsEnabled bool) Result {
	port := 80
	if tlsEnabled {
		port = 443
	}
	result := Result{HostsEntryPresent: HostsEntryPresent(), PrivilegedPort: port, CanBindPrivileged: CanBindPrivilegedPort(port)}
	if !result.HostsEntryPresent {
		result.ManualSteps = append(result.ManualSteps, fmt.Sprintf("echo '127.0.0.1 %s' | sudo tee -a /etc/hosts", Hostname))
	}
	if !result.CanBindPrivileged {
		result.ManualSteps = append(result.ManualSteps,
			fmt.Sprintf("echo 'net.ipv4.ip_unprivileged_port_start=80' | sudo tee %s", sysctlConfPath),
			"sudo sysctl --system")
	}
	return result
}

func HostsEntryPresent() bool {
	data, err := readFile("/etc/hosts")
	return err == nil && hostsContainsEntry(string(data))
}

func hostsContainsEntry(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(strings.SplitN(line, "#", 2)[0])
		if len(fields) < 2 || fields[0] != "127.0.0.1" {
			continue
		}
		for _, field := range fields[1:] {
			if field == Hostname {
				return true
			}
		}
	}
	return false
}

func CanBindPrivilegedPort(port int) bool {
	data, err := readFile(unprivilegedPortStartPath)
	if err != nil {
		return false
	}
	start, err := strconv.Atoi(strings.TrimSpace(string(data)))
	return err == nil && port >= start
}
