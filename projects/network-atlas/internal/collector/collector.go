package collector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type captureSpec struct {
	name    string
	command []string
	timeout time.Duration
}

var captures = []captureSpec{
	{name: "ip-addresses", command: []string{"ip", "-details", "address", "show"}, timeout: 30 * time.Second},
	{name: "ip-links", command: []string{"ip", "-details", "-s", "link", "show"}, timeout: 30 * time.Second},
	{name: "ipv4-routes", command: []string{"ip", "-4", "route", "show"}, timeout: 30 * time.Second},
	{name: "ipv6-routes", command: []string{"ip", "-6", "route", "show"}, timeout: 30 * time.Second},
	{name: "ipv4-connected-routes", command: []string{"ip", "-4", "route", "show", "proto", "kernel", "scope", "link"}, timeout: 30 * time.Second},
	{name: "ip-neighbors-before", command: []string{"ip", "neigh", "show"}, timeout: 30 * time.Second},
	{name: "nmcli-status", command: []string{"nmcli", "-f", "DEVICE,TYPE,STATE,CONNECTION", "device", "status"}, timeout: 30 * time.Second},
	{name: "nmcli-device-details", command: []string{"nmcli", "device", "show"}, timeout: 30 * time.Second},
	{name: "networkctl-status", command: []string{"networkctl", "status", "--no-pager"}, timeout: 30 * time.Second},
	{name: "local-sockets", command: []string{"ss", "-tulpen"}, timeout: 30 * time.Second},
	{name: "usb-devices", command: []string{"lsusb"}, timeout: 30 * time.Second},
	{name: "usb-tree", command: []string{"lsusb", "-t"}, timeout: 30 * time.Second},
	{name: "pci-devices", command: []string{"lspci", "-nn"}, timeout: 30 * time.Second},
	{name: "bluetooth-controller", command: []string{"bluetoothctl", "show"}, timeout: 5 * time.Second},
	{name: "bluetooth-paired", command: []string{"bluetoothctl", "devices", "Paired"}, timeout: 5 * time.Second},
	{name: "bluetooth-connected", command: []string{"bluetoothctl", "devices", "Connected"}, timeout: 5 * time.Second},
}

type commandResult struct {
	stdout   string
	stderr   string
	exitCode int
}

type runner interface {
	lookPath(string) (string, error)
	run(context.Context, string, ...string) commandResult
}

type systemRunner struct{}

func (systemRunner) lookPath(name string) (string, error) { return exec.LookPath(name) }

func (systemRunner) run(ctx context.Context, name string, args ...string) commandResult {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	var exitError *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitError):
		code = exitError.ExitCode()
	default:
		code = 1
		if stderr.Len() == 0 {
			stderr.WriteString(err.Error())
		}
	}
	return commandResult{stdout: stdout.String(), stderr: stderr.String(), exitCode: code}
}

func Collect(ctx context.Context, outputRoot string, out io.Writer) (string, error) {
	return collect(ctx, outputRoot, out, systemRunner{}, time.Now)
}

func collect(ctx context.Context, outputRoot string, out io.Writer, run runner, now func() time.Time) (string, error) {
	if out == nil {
		out = io.Discard
	}
	if err := os.MkdirAll(outputRoot, 0o755); err != nil {
		return "", err
	}
	snapshotID := now().Format("20060102-150405")
	destination := filepath.Join(outputRoot, snapshotID)
	for suffix := 1; ; suffix++ {
		if _, err := os.Stat(destination); os.IsNotExist(err) {
			break
		} else if err != nil {
			return "", err
		}
		destination = filepath.Join(outputRoot, fmt.Sprintf("%s-%d", snapshotID, suffix))
	}
	if err := os.Mkdir(destination, 0o755); err != nil {
		return "", err
	}
	fmt.Fprintf(out, "Network discovery output: %s\n", destination)
	fmt.Fprintln(out, "Only private, directly connected IPv4 subnets receive host-discovery probes.")
	if err := writeMetadata(destination, now()); err != nil {
		return "", err
	}
	for _, capture := range captures {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if _, err := runCapture(ctx, destination, capture.name, capture.command, capture.timeout, out, run, now); err != nil {
			return "", err
		}
	}
	routeText, err := os.ReadFile(filepath.Join(destination, "ipv4-connected-routes.txt"))
	if err != nil {
		return "", err
	}
	subnetSet := map[string]struct{}{}
	for _, line := range strings.Split(string(routeText), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0][0] >= '0' && fields[0][0] <= '9' {
			subnetSet[fields[0]] = struct{}{}
		}
	}
	subnets := sortedKeys(subnetSet)
	if len(subnets) == 0 {
		if err := os.WriteFile(filepath.Join(destination, "nmap-discovery.txt"), []byte("No directly connected IPv4 subnets found.\n"), 0o644); err != nil {
			return "", err
		}
	}
	for _, subnet := range subnets {
		safeName := strings.ReplaceAll(subnet, "/", "_")
		if privateNetwork(subnet) {
			_, err := runCapture(ctx, destination, "nmap-"+safeName, []string{
				"nmap", "-sn", "-R", "--max-retries", "1", "--host-timeout", "10s", subnet,
			}, 180*time.Second, out, run, now)
			if err != nil {
				return "", err
			}
		} else if err := os.WriteFile(
			filepath.Join(destination, "nmap-"+safeName+".txt"),
			[]byte("Skipped non-private directly connected subnet: "+subnet+"\n"), 0o644,
		); err != nil {
			return "", err
		}
	}
	if _, err := runCapture(ctx, destination, "ip-neighbors-after", []string{"ip", "neigh", "show"}, 30*time.Second, out, run, now); err != nil {
		return "", err
	}
	if _, err := runCapture(ctx, destination, "mdns-services", []string{"avahi-browse", "-art"}, 15*time.Second, out, run, now); err != nil {
		return "", err
	}
	if err := resolveAddresses(ctx, destination, out, run); err != nil {
		return "", err
	}
	files, err := os.ReadDir(destination)
	if err != nil {
		return "", err
	}
	marker := fmt.Sprintf("Collection finished: %s\nFiles: %d\n", formatTime(now()), len(files))
	if err := os.WriteFile(filepath.Join(destination, "collection-complete.txt"), []byte(marker), 0o644); err != nil {
		return "", err
	}
	return destination, nil
}

func writeMetadata(destination string, now time.Time) error {
	hostname, _ := os.Hostname()
	username := ""
	if current, err := user.Current(); err == nil {
		username = current.Username
	}
	workingDirectory, _ := os.Getwd()
	platform := strings.ToUpper(runtime.GOOS[:1]) + runtime.GOOS[1:]
	kernel := platform + " " + runtime.GOARCH
	if release, err := kernelRelease(); err == nil {
		kernel = platform + " " + release + " " + runtime.GOARCH
	}
	content := fmt.Sprintf("Collected: %s\nHostname: %s\nKernel: %s\nUser: %s\nWorking directory: %s\n",
		formatTime(now), hostname, kernel, username, workingDirectory)
	return os.WriteFile(filepath.Join(destination, "metadata.txt"), []byte(content), 0o644)
}

func runCapture(ctx context.Context, destination, name string, command []string, timeout time.Duration, out io.Writer, run runner, now func() time.Time) (int, error) {
	path := filepath.Join(destination, name+".txt")
	started := formatTime(now())
	executable, err := run.lookPath(command[0])
	if err != nil {
		if err := os.WriteFile(path, []byte("Unavailable command: "+command[0]+"\n"), 0o644); err != nil {
			return 127, err
		}
		fmt.Fprintf(out, "Skipped %s: %s is unavailable\n", name, command[0])
		return 127, nil
	}
	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	actual := append([]string{executable}, command[1:]...)
	result := run.run(commandCtx, actual[0], actual[1:]...)
	status := result.exitCode
	output := result.stdout + result.stderr
	if errors.Is(commandCtx.Err(), context.DeadlineExceeded) {
		output += "\nTimed out after " + strconv.FormatFloat(timeout.Seconds(), 'f', -1, 64) + " seconds\n"
		status = 124
	} else if errors.Is(commandCtx.Err(), context.Canceled) {
		status = 130
	}
	content := fmt.Sprintf("Command: %s\nStarted: %s\n\n%s\nExit status: %d\nFinished: %s\n",
		shellJoin(command), started, output, status, formatTime(now()))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return status, err
	}
	fmt.Fprintf(out, "Saved %s.txt (exit %d)\n", name, status)
	return status, nil
}

func resolveAddresses(ctx context.Context, destination string, out io.Writer, run runner) error {
	path := filepath.Join(destination, "mdns-address-names.txt")
	executable, err := run.lookPath("avahi-resolve-address")
	if err != nil {
		return os.WriteFile(path, []byte("Unavailable command: avahi-resolve-address\n"), 0o644)
	}
	neighbors, err := os.ReadFile(filepath.Join(destination, "ip-neighbors-after.txt"))
	if err != nil {
		return err
	}
	addressSet := map[string]struct{}{}
	for _, line := range strings.Split(string(neighbors), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		address, err := netip.ParseAddr(fields[0])
		if err == nil && address.Is4() {
			addressSet[address.String()] = struct{}{}
		}
	}
	addresses := sortedKeys(addressSet)
	var chunks strings.Builder
	for _, address := range addresses {
		resolveCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		result := run.run(resolveCtx, executable, address)
		status := result.exitCode
		output := result.stdout + result.stderr
		if errors.Is(resolveCtx.Err(), context.DeadlineExceeded) {
			output = "Timed out after 2 seconds\n"
			status = 124
		}
		cancel()
		fmt.Fprintf(&chunks, "Address: %s\n%sExit status: %d\n\n", address, output, status)
	}
	if err := os.WriteFile(path, []byte(chunks.String()), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "Saved mdns-address-names.txt (%d addresses)\n", len(addresses))
	return nil
}

func privateNetwork(value string) bool {
	network, err := netip.ParsePrefix(value)
	if err != nil || !network.Addr().Is4() {
		return false
	}
	for _, private := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"} {
		rangePrefix := netip.MustParsePrefix(private)
		if rangePrefix.Contains(network.Addr()) && network.Bits() >= rangePrefix.Bits() {
			return true
		}
	}
	return false
}

func shellJoin(command []string) string {
	quoted := make([]string, len(command))
	for i, argument := range command {
		if argument != "" && !strings.ContainsFunc(argument, func(r rune) bool {
			return unicode.IsSpace(r) || strings.ContainsRune("'\"\\$&;|<>*?()[]{}!#~`", r)
		}) {
			quoted[i] = argument
		} else {
			quoted[i] = "'" + strings.ReplaceAll(argument, "'", "'\\''") + "'"
		}
	}
	return strings.Join(quoted, " ")
}

func formatTime(value time.Time) string { return value.Format(time.RFC3339) }

func sortedKeys(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
