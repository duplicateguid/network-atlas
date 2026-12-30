// Package listen notices devices between scans by reading what `ip monitor` and
// `avahi-browse` print for as long as they run. Its listeners implement
// model.Listener; the comments in internal/model are the contract.
//
// A listener starts its tool again when it exits, waiting longer each time
// until a run lasts. Each start is reported as model.CollectorRunning and each
// exit as model.CollectorFailed with the time of the next try. What the Sink
// does not take is logged and dropped: the tool keeps running, and the next
// event or sweep shows the device again.
//
// The listeners send no probes. Listening for mDNS is still not silent:
// avahi-browse makes avahi-daemon send ordinary mDNS queries on every
// interface avahi uses.
//
// The listeners hear only events. Which neighbours the kernel already knew when
// a listener started is for a sweep to find out.
package listen

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"time"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/parse"
)

const (
	// stopGrace is how long a tool has to exit once it was asked to, and how
	// long a child of it may hold on to its output, before both are killed.
	stopGrace = 2 * time.Second

	summaryListening = "Listening."
)

// Options are the optional parts of a listener.
type Options struct {
	// Log receives what went wrong. Two listeners may write to it at once.
	Log io.Writer
}

// listener supervises one tool and turns its lines into observations.
type listener struct {
	name  string
	label string
	// command is the tool and its arguments.
	command []string
	parse   func(line string, c parse.Capture) (model.Observation, bool)
	log     io.Writer

	// Tests replace these.
	now   func() time.Time
	wait  func(ctx context.Context, delay time.Duration) error
	grace time.Duration
}

var _ model.Listener = (*listener)(nil)

// NewNeighbour returns the listener for changes to the kernel's neighbour table.
func NewNeighbour(options Options) model.Listener {
	return newListener(model.SourceNeighbour, "Neighbour table",
		[]string{"ip", "monitor", "neigh"}, parse.NeighbourLine, options)
}

// NewMDNS returns the listener for services that appear on mDNS. The arguments
// ask for every service type, resolved, in the parsable format and with the
// types as they are on the network instead of descriptions of them.
func NewMDNS(options Options) model.Listener {
	return newListener(model.SourceMDNS, "mDNS announcements",
		[]string{"avahi-browse", "-arpk"}, parse.MDNSLine, options)
}

func newListener(
	name, label string, command []string,
	parseLine func(string, parse.Capture) (model.Observation, bool), options Options,
) *listener {
	if options.Log == nil {
		options.Log = io.Discard
	}
	return &listener{
		name: name, label: label, command: command, parse: parseLine, log: options.Log,
		now: time.Now, wait: sleep, grace: stopGrace,
	}
}

// Name identifies the listener in its CollectorState.
func (l *listener) Name() string { return l.name }

// Listen runs the tool until ctx ends, and returns once it and its children are
// gone. It always returns nil. A tool that is missing at the start is reported
// once and ends it; one that goes missing later is tried again like any other
// failure, since an upgrade may be replacing it.
func (l *listener) Listen(ctx context.Context, sink model.Sink) error {
	path, err := exec.LookPath(l.command[0])
	if err != nil {
		l.report(ctx, sink, model.CollectorState{
			Status: model.CollectorUnavailable, LastRunAt: l.now(), Summary: l.command[0] + " is not installed.",
		})
		return nil
	}
	target := &delivery{sink: sink, logf: l.logf}
	var retry backoff
	for ctx.Err() == nil {
		started := l.now()
		result := l.run(ctx, path, target, func() {
			l.report(ctx, sink, model.CollectorState{
				Status: model.CollectorRunning, LastRunAt: started, Summary: summaryListening,
			})
		})
		if ctx.Err() != nil {
			break
		}
		ended := l.now()
		lasted := ended.Sub(started)
		delay := retry.after(lasted)
		l.report(ctx, sink, model.CollectorState{
			Status: model.CollectorFailed, LastRunAt: started, DurationMS: lasted.Milliseconds(),
			Summary: l.command[0] + " stopped: " + result.reason, RetryAfter: ended.Add(delay), ExitCode: result.exitCode,
		})
		if l.wait(ctx, delay) != nil {
			break
		}
	}
	return nil
}

// report fills in whose state it is and passes it on.
func (l *listener) report(ctx context.Context, sink model.Sink, state model.CollectorState) {
	state.Name, state.Label, state.Tier = l.name, l.label, model.TierListen
	if err := sink.Report(ctx, state); err != nil && ctx.Err() == nil {
		l.logf("reporting that it is %s: %v", state.Status, err)
	}
}

func (l *listener) logf(format string, arguments ...any) {
	_, _ = fmt.Fprintf(l.log, "Listener "+l.name+": "+format+"\n", arguments...)
}
