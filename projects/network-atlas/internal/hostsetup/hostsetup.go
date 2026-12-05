package hostsetup

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

const (
	Hostname        = "network-atlas"
	LoopbackAddress = "127.0.0.1"
)

var (
	readFile   = os.ReadFile
	runCommand = func(cmd *exec.Cmd) error { return cmd.Run() }
)

type Result struct {
	HostsEntryPresent bool
}

func (r Result) Ready() bool { return r.HostsEntryPresent }

func Check() Result {
	return Result{HostsEntryPresent: HostsEntryPresent()}
}

func EnsureHostsEntry() error {
	if HostsEntryPresent() {
		return nil
	}
	validate := exec.Command("sudo", "-v")
	validate.Stdin = os.Stdin
	validate.Stdout = os.Stdout
	validate.Stderr = os.Stderr
	if err := runCommand(validate); err != nil {
		return fmt.Errorf("authorizing /etc/hosts update with sudo: %w", err)
	}
	appendEntry := exec.Command("sudo", "-n", "tee", "-a", "/etc/hosts")
	appendEntry.Stdin = strings.NewReader(LoopbackAddress + " " + Hostname + "\n")
	appendEntry.Stdout = io.Discard
	appendEntry.Stderr = os.Stderr
	if err := runCommand(appendEntry); err != nil {
		return fmt.Errorf("adding %s to /etc/hosts: %w", Hostname, err)
	}
	if !HostsEntryPresent() {
		return fmt.Errorf("adding %s to /etc/hosts did not persist", Hostname)
	}
	return nil
}

func HostsEntryPresent() bool {
	data, err := readFile("/etc/hosts")
	return err == nil && hostsContainsEntry(string(data))
}

func hostsContainsEntry(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(strings.SplitN(line, "#", 2)[0])
		if len(fields) < 2 || fields[0] != LoopbackAddress {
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
