package listen

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/parse"
)

const (
	reachableLine = "192.0.2.10 dev eth0 lladdr 00:00:5e:00:53:01 REACHABLE"
	secondLine    = "192.0.2.11 dev eth0 lladdr 00:00:5e:00:53:02 REACHABLE"
	mdnsLine      = `=;eth0;IPv4;Hall\032Printer;_ipp._tcp;local;printer.local;192.0.2.20;631;"ty=Printer"`
	missingTool   = "network-atlas-test-no-such-tool"
	printSecond   = "echo '" + secondLine + "'\n"
	printFirst    = "echo '" + reachableLine + "'\n"
	// stay keeps a fake tool running until it is stopped.
	stay = "exec sleep 1000\n"
)

var (
	errSink = errors.New("disk full")
	epoch   = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
)

// fakeSink records what it is given and calls the hooks, when set, first.
type fakeSink struct {
	onObserve func(ctx context.Context, batch []model.Observation) error
	onReport  func(state model.CollectorState) error

	mu       sync.Mutex
	observed []model.Observation
	reported []model.CollectorState
}

func (s *fakeSink) Observe(ctx context.Context, batch []model.Observation) error {
	s.mu.Lock()
	s.observed = append(s.observed, batch...)
	s.mu.Unlock()
	if s.onObserve != nil {
		return s.onObserve(ctx, batch)
	}
	return nil
}

func (s *fakeSink) Report(_ context.Context, state model.CollectorState) error {
	s.mu.Lock()
	s.reported = append(s.reported, state)
	s.mu.Unlock()
	if s.onReport != nil {
		return s.onReport(state)
	}
	return nil
}

func (s *fakeSink) states() []model.CollectorState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.reported)
}

func (s *fakeSink) addresses() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return addressesOf(s.observed)
}

func addressesOf(observations []model.Observation) []string {
	var result []string
	for _, one := range observations {
		result = append(result, one.Addresses...)
	}
	return result
}

// fake returns a neighbour listener whose tool is a shell script.
func fake(script string, log io.Writer) *listener {
	return newListener(model.SourceNeighbour, "Neighbour table",
		[]string{"sh", "-c", script}, parse.NeighbourLine, Options{Log: log})
}

// stopWaits makes a listener record its delays instead of waiting, and end at
// the last of the given number of them.
func stopWaits(l *listener, count int) *[]time.Duration {
	var delays []time.Duration
	l.wait = func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		if len(delays) == count {
			return context.Canceled
		}
		return nil
	}
	return &delays
}

func seenAt(address, mac string, reach model.Reach) model.Observation {
	return model.Observation{Addresses: []string{address}, MAC: mac, Reach: reach}
}

func wantStrings(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s = %q, want %q", what, got, want)
	}
}

func wantContains(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%q does not contain %q", text, part)
		}
	}
}
