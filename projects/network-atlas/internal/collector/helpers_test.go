package collector

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	home       = "192.168.50.0/24"
	lab        = "10.20.30.0/24"
	homeScan   = "nmap-192.168.50.0_24"
	labScan    = "nmap-10.20.30.0_24"
	marker     = "collection-complete"
	hangs      = "hangs"
	sweep      = model.TierSweep
	inventory  = model.TierInventory
	hostsFound = "Nmap scan report for 192.168.50.1\nHost is up (0.0010s latency).\n" +
		"Nmap scan report for tv (192.168.50.7)\nHost is up (0.0020s latency).\n"
)

// fakeTools stands in for the commands of the system. A command without an
// answer prints nothing and succeeds.
type fakeTools struct {
	missing []string
	// answers are keyed by the start of a command line.
	answers map[string]commandResult
	// before runs at the start of every command.
	before func(ctx context.Context, line string)

	mu    sync.Mutex
	lines []string
}

func (f *fakeTools) lookPath(name string) (string, error) {
	if slices.Contains(f.missing, name) {
		return "", errors.New("missing")
	}
	return "/bin/" + name, nil
}

func (f *fakeTools) run(ctx context.Context, path string, args ...string) commandResult {
	line := strings.Join(append([]string{filepath.Base(path)}, args...), " ")
	f.mu.Lock()
	f.lines = append(f.lines, line)
	f.mu.Unlock()
	if f.before != nil {
		f.before(ctx, line)
	}
	if ctx.Err() != nil {
		return commandResult{exitCode: 143}
	}
	longest, result := -1, commandResult{}
	for start, answer := range f.answers {
		if strings.HasPrefix(line, start) && len(start) > longest {
			longest, result = len(start), answer
		}
	}
	if result.stderr == hangs {
		<-ctx.Done()
		return commandResult{stdout: result.stdout, exitCode: 143}
	}
	return result
}

// ran returns the command lines of a tool since the last call of forget.
func (f *fakeTools) ran(tool string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []string
	for _, line := range f.lines {
		if line == tool || strings.HasPrefix(line, tool+" ") {
			result = append(result, line)
		}
	}
	slices.Sort(result)
	return result
}

func (f *fakeTools) forget() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lines = nil
}

func newTestRunner(t *testing.T, tools *fakeTools, states ...model.CollectorState) *Runner {
	t.Helper()
	runner := New(Options{Root: filepath.Join(t.TempDir(), "runs"), States: states})
	runner.commands = tools
	return runner
}

func request(tier model.Tier, cidrs ...string) model.ScanRequest {
	result := model.ScanRequest{Tier: tier}
	for _, cidr := range cidrs {
		result.Subnets = append(result.Subnets, model.Subnet{CIDR: cidr, Approved: true})
	}
	return result
}

func mustRun(t *testing.T, runner *Runner, wanted model.ScanRequest) Result {
	t.Helper()
	result, err := runner.Run(t.Context(), wanted, nil)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func stateOf(t *testing.T, result Result, name string) model.CollectorState {
	t.Helper()
	index := slices.IndexFunc(result.States, func(state model.CollectorState) bool { return state.Name == name })
	if index < 0 {
		t.Fatalf("no state of %s among %+v", name, result.States)
	}
	return result.States[index]
}

func hasState(result Result, name string) bool {
	return slices.ContainsFunc(result.States, func(state model.CollectorState) bool { return state.Name == name })
}

func readCapture(t *testing.T, directory, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(directory, name+captureExtension))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func hasCapture(directory, name string) bool {
	_, err := os.Stat(filepath.Join(directory, name+captureExtension))
	return err == nil
}

func contains(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%q is not in %q", part, text)
		}
	}
}

func equal[T comparable](t *testing.T, name string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %v, want %v", name, got, want)
	}
}

func equalLists(t *testing.T, name string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", name, got, want)
	}
}

func cidrsOf(subnets []model.Subnet) []string {
	var result []string
	for _, subnet := range subnets {
		result = append(result, subnet.CIDR)
	}
	return result
}

func checkStatus(t *testing.T, state model.CollectorState, status model.CollectorStatus, timeouts int) {
	t.Helper()
	if state.Status != status || state.ConsecutiveTimeouts != timeouts {
		t.Errorf("%s is %s after %d timeouts, want %s after %d", state.Name, state.Status,
			state.ConsecutiveTimeouts, status, timeouts)
	}
	if (state.Status == model.CollectorPaused) == state.RetryAfter.IsZero() {
		t.Errorf("%s is %s with retry after %s", state.Name, state.Status, state.RetryAfter.Format(time.RFC3339))
	}
}
