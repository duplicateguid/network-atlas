package listen

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/parse"
)

func TestConstructors(t *testing.T) {
	at := parse.Capture{Tier: model.TierListen, At: epoch}
	for _, test := range []struct {
		listener model.Listener
		name     string
		command  []string
		line     string
	}{
		{NewNeighbour(Options{}), "neighbour", []string{"ip", "monitor", "neigh"}, reachableLine},
		{NewMDNS(Options{}), "mdns", []string{"avahi-browse", "-arpk"}, mdnsLine},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.listener.Name(); got != test.name {
				t.Errorf("Name() = %q, want %q", got, test.name)
			}
			concrete := test.listener.(*listener)
			wantStrings(t, "command", concrete.command, test.command)
			seen, ok := concrete.parse(test.line, at)
			if !ok || seen.Source != test.name || seen.Tier != model.TierListen {
				t.Errorf("parse gave %+v, %v", seen, ok)
			}
		})
	}
}

func TestListenDeliversUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sink := &fakeSink{}
	sink.onObserve = func(_ context.Context, batch []model.Observation) error {
		if slices.Contains(addressesOf(batch), "192.0.2.11") {
			cancel()
		}
		return nil
	}
	l := fake(printFirst+"echo 'not an entry'\n"+printSecond+stay, nil)
	l.now = func() time.Time { return epoch }
	if err := l.Listen(ctx, sink); err != nil {
		t.Fatal(err)
	}
	wantStrings(t, "addresses", sink.addresses(), []string{"192.0.2.10", "192.0.2.11"})
	first := sink.observed[0]
	if first.Reach != model.ReachAnswered || first.Tier != model.TierListen || !first.ObservedAt.Equal(epoch) {
		t.Errorf("observation = %+v", first)
	}
	want := model.CollectorState{
		Name: "neighbour", Label: "Neighbour table", Tier: model.TierListen,
		Status: model.CollectorRunning, LastRunAt: epoch, Summary: summaryListening,
	}
	if states := sink.states(); len(states) != 1 || states[0] != want {
		t.Errorf("states = %+v, want only %+v", states, want)
	}
}

func TestListenReportsAMissingToolOnce(t *testing.T) {
	var log bytes.Buffer
	sink := &fakeSink{onReport: func(model.CollectorState) error { return errSink }}
	l := fake("", &log)
	l.command = []string{missingTool}
	if err := l.Listen(t.Context(), sink); err != nil {
		t.Fatal(err)
	}
	states := sink.states()
	if len(states) != 1 || states[0].Status != model.CollectorUnavailable || states[0].Tier != model.TierListen {
		t.Fatalf("states = %+v", states)
	}
	wantContains(t, states[0].Summary, missingTool, "not installed")
	wantContains(t, log.String(), "Listener neighbour: ", errSink.Error())
}

func TestListenRestartsWithBackoff(t *testing.T) {
	sink := &fakeSink{}
	l := fake(printFirst+"echo 'no daemon' >&2\nexit 3\n", nil)
	l.now = func() time.Time { return epoch }
	delays := stopWaits(l, 4)
	if err := l.Listen(t.Context(), sink); err != nil {
		t.Fatal(err)
	}
	if want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}; !slices.Equal(*delays, want) {
		t.Errorf("delays = %v, want %v", *delays, want)
	}
	if got := len(sink.addresses()); got != 4 {
		t.Errorf("%d observations, want one from each of 4 runs", got)
	}
	states := sink.states()
	if len(states) != 8 {
		t.Fatalf("%d states, want 8", len(states))
	}
	failed := states[3]
	if failed.Status != model.CollectorFailed || failed.ExitCode == nil || *failed.ExitCode != 3 {
		t.Errorf("state = %+v", failed)
	}
	if !failed.RetryAfter.Equal(epoch.Add(2 * time.Second)) {
		t.Errorf("RetryAfter = %v", failed.RetryAfter)
	}
	wantContains(t, failed.Summary, "sh stopped: exit status 3; no daemon")
}

func TestListenSaysWhyAToolStopped(t *testing.T) {
	const warn = "echo 'old warning' >&2\n"
	for _, test := range []struct {
		name, script, want string
	}{
		{"killed after a warning", warn + "kill -KILL $$\n", "sh stopped: signal: killed; old warning"},
		{"ends after a warning", warn, "sh stopped: it ended; old warning"},
		{"fails without a word", "exit 3\n", "sh stopped: exit status 3"},
	} {
		t.Run(test.name, func(t *testing.T) {
			sink := &fakeSink{}
			l := fake(test.script, nil)
			stopWaits(l, 1)
			if err := l.Listen(t.Context(), sink); err != nil {
				t.Fatal(err)
			}
			states := sink.states()
			if got := states[len(states)-1].Summary; got != test.want {
				t.Errorf("Summary = %q, want %q", got, test.want)
			}
		})
	}
}

func TestListenStopsWhileWaiting(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sink := &fakeSink{onReport: func(state model.CollectorState) error {
		if state.Status == model.CollectorFailed {
			cancel()
		}
		return nil
	}}
	// The delay is an hour, so that only the cancel can end it.
	l := fake("exit 0", nil)
	l.wait = func(ctx context.Context, _ time.Duration) error { return sleep(ctx, time.Hour) }
	if err := l.Listen(ctx, sink); err != nil {
		t.Fatal(err)
	}
	wantContains(t, sink.states()[1].Summary, "it ended")
}

func TestListenRetriesAToolThatCannotStart(t *testing.T) {
	broken := filepath.Join(t.TempDir(), "broken")
	if err := os.WriteFile(broken, []byte("#!"+filepath.Join(t.TempDir(), "gone")+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sink := &fakeSink{}
	l := fake("", nil)
	l.command = []string{broken}
	delays := stopWaits(l, 2)
	if err := l.Listen(t.Context(), sink); err != nil {
		t.Fatal(err)
	}
	states := sink.states()
	if len(*delays) != 2 || len(states) != 2 || states[0].Status != model.CollectorFailed || states[0].ExitCode != nil {
		t.Errorf("delays = %v, states = %+v", *delays, states)
	}
}

func TestListenSurvivesASinkThatFails(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var log bytes.Buffer
	calls := 0
	// Each run delivers one observation; the first two are refused.
	sink := &fakeSink{onObserve: func(context.Context, []model.Observation) error {
		calls++
		if calls < 3 {
			return errSink
		}
		return nil
	}}
	l := fake(printFirst, &log)
	stopWaits(l, 3)
	if err := l.Listen(ctx, sink); err != nil {
		t.Fatal(err)
	}
	wantContains(t, log.String(), errSink.Error(), "2 observations were lost")
	if got := bytes.Count(log.Bytes(), []byte("\n")); got != 2 {
		t.Errorf("%d log lines, want 2:\n%s", got, log.String())
	}
}

func TestListenSkipsAnOverlongLine(t *testing.T) {
	sink := &fakeSink{}
	l := fake("head -c 300000 /dev/zero | tr '\\0' x\necho\n"+printSecond, nil)
	stopWaits(l, 1)
	if err := l.Listen(t.Context(), sink); err != nil {
		t.Fatal(err)
	}
	wantStrings(t, "addresses", sink.addresses(), []string{"192.0.2.11"})
}

// TestListenLeavesNoProcess gives every process of a fake tool the write end of
// a named pipe. Its reader sees the end only when all of them are gone.
func TestListenLeavesNoProcess(t *testing.T) {
	const (
		child = "sleep 1000 &\n"
		// goneWithin is generous: the processes are gone when Listen returns.
		goneWithin = 10 * time.Second
	)
	for _, test := range []struct {
		name   string
		script string
		cancel bool
	}{
		{"cancelled", printFirst + stay, true},
		{"cancelled with a child", child + printFirst + "wait\n", true},
		{"ignores the request to stop", "trap '' TERM\n" + child + printFirst + "while :; do wait; sleep 1000; done\n", true},
		{"exits with a child on its output", child + printFirst, false},
		{"exits with a child elsewhere", "sleep 1000 >/dev/null 2>&1 &\n" + printFirst, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			fifo := filepath.Join(t.TempDir(), "alive")
			if err := syscall.Mkfifo(fifo, 0o600); err != nil {
				t.Fatal(err)
			}
			// Opened for both, so that neither side waits for the other.
			held, err := os.OpenFile(fifo, os.O_RDWR, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer held.Close()
			// Not blocking, so that the read below can have a deadline.
			alive, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer alive.Close()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			sink := &fakeSink{onObserve: func(context.Context, []model.Observation) error {
				if test.cancel {
					cancel()
				}
				return nil
			}}
			l := fake("exec 3>'"+fifo+"'\n"+test.script, nil)
			l.grace = 500 * time.Millisecond
			stopWaits(l, 1)
			if err := l.Listen(ctx, sink); err != nil {
				t.Fatal(err)
			}
			wantStrings(t, "addresses", sink.addresses(), []string{"192.0.2.10"})
			if err := held.Close(); err != nil {
				t.Fatal(err)
			}
			if err := alive.SetReadDeadline(time.Now().Add(goneWithin)); err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadAll(alive); err != nil {
				t.Fatalf("a process of the tool is still running after %v: %v", goneWithin, err)
			}
		})
	}
}

// A Sink that is busy when the listener stops must not keep it, nor may the
// tool that is blocked on its output.
func TestListenStopsWithABusySink(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var log bytes.Buffer
	sink := &fakeSink{onObserve: func(ctx context.Context, _ []model.Observation) error {
		cancel()
		<-ctx.Done()
		return ctx.Err()
	}}
	l := fake("while :; do\n"+printFirst+"done\n", &log)
	if err := l.Listen(ctx, sink); err != nil {
		t.Fatal(err)
	}
	if log.Len() != 0 {
		t.Errorf("a stop was logged as a failure: %s", log.String())
	}
}

func TestListenDoesNotStartWhenAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	sink := &fakeSink{}
	if err := fake(printFirst, nil).Listen(ctx, sink); err != nil {
		t.Fatal(err)
	}
	if states := sink.states(); len(states) != 0 {
		t.Errorf("states = %+v", states)
	}
}

func TestBackoff(t *testing.T) {
	var retry backoff
	for index, step := range []struct{ lasted, want time.Duration }{
		{0, time.Second},
		{0, 2 * time.Second},
		{healthyRun - 1, 4 * time.Second},
		{healthyRun, time.Second},
		{0, 2 * time.Second},
	} {
		if got := retry.after(step.lasted); got != step.want {
			t.Errorf("step %d: after(%v) = %v, want %v", index, step.lasted, got, step.want)
		}
	}
	for range 20 {
		retry.after(0)
	}
	if got := retry.after(0); got != maxDelay {
		t.Errorf("the delay grows to %v, want %v", got, maxDelay)
	}
}

func TestSleep(t *testing.T) {
	if err := sleep(t.Context(), 0); err != nil {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := sleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("sleep = %v", err)
	}
}
