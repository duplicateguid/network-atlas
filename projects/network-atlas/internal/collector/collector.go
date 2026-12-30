// Package collector runs the system tools of the sweep and inventory tiers and
// keeps what they print as raw captures in a run directory, which
// internal/parse reads.
//
// The tools run at the same time, each with its own timeout, in three steps:
// what describes this machine, then what asks the network, then what the
// network left in the neighbour table. How each collector fared becomes its
// model.CollectorState. A collector that times out three runs in a row is left
// out for a while, longer each time that it still times out, and one that does
// not apply to this machine is not run at all.
//
// Nothing here deletes old run directories.
package collector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	noApprovedSubnets  = "No approved subnets to probe."
	noConnectedSubnets = "No directly connected IPv4 subnets found."
)

// Options are the parts of a Runner. Only Root is needed.
type Options struct {
	// Root is the directory that holds the run directories.
	Root string
	// Log receives a line for each capture.
	Log io.Writer
	// States are the last known states, which keep a paused collector paused
	// across a restart. Those of other packages are ignored.
	States []model.CollectorState
}

// Runner runs the collectors and remembers their health between runs. It is
// safe for concurrent use, so that a sweep and an inventory can overlap.
type Runner struct {
	root     string
	health   *health
	commands executor
	now      func() time.Time

	logMu sync.Mutex
	log   io.Writer
}

// Result is what a run left behind.
type Result struct {
	// Directory holds the raw captures.
	Directory string
	// States has one entry for each collector that finished or was left out, by
	// name. A collector that the end of ctx interrupted is not among them.
	States []model.CollectorState
	// Probed are the subnets of a finished sweep on which every host had the
	// chance to answer. A device absent from another subnet may still be there.
	Probed []model.Subnet
}

// New returns a Runner.
func New(options Options) *Runner {
	if options.Log == nil {
		options.Log = io.Discard
	}
	return &Runner{
		root: options.Root, health: newHealth(options.States), commands: systemExecutor{grace: stopGrace},
		now: time.Now, log: options.Log,
	}
}

// Run runs the collectors of one tier into a new run directory. It probes
// request.Subnets and asks for the names of their addresses only; without any
// private one, it sends nothing. With one, the inventory tier also runs
// avahi-browse and avahi-resolve-address, and avahi sends their mDNS queries on
// every interface it uses, not only on the approved subnets. A tool that fails
// is no error, but a state.
//
// When ctx ends, Run stops the tools and returns what it has together with
// ctx.Err(). The directory then lacks the marker of a complete run.
//
// It calls progress, which may be nil, from one goroutine at a time and never
// after it returns.
func (r *Runner) Run(ctx context.Context, request model.ScanRequest, progress func(model.ScanProgress)) (Result, error) {
	switch request.Tier {
	case model.TierSweep, model.TierInventory:
	case model.TierListen:
		return Result{}, fmt.Errorf("%w: the listen tier has no collectors to run", model.ErrInvalid)
	default:
		return Result{}, fmt.Errorf("%w: unknown tier %q", model.ErrInvalid, request.Tier)
	}
	return r.collect(ctx, plan{
		tiers: []model.Tier{request.Tier}, subnets: request.Subnets, noSubnets: noApprovedSubnets,
	}, progress)
}

// Collect runs the collectors of both tiers into one new run directory below
// outputRoot and returns its path. It probes every private, directly connected
// IPv4 subnet.
func Collect(ctx context.Context, outputRoot string, out io.Writer) (string, error) {
	return New(Options{Root: outputRoot, Log: out}).collectAll(ctx)
}

func (r *Runner) collectAll(ctx context.Context) (string, error) {
	r.logf("Only private, directly connected IPv4 subnets receive host-discovery probes.")
	result, err := r.collect(ctx, plan{
		tiers: []model.Tier{model.TierSweep, model.TierInventory}, connected: true, noSubnets: noConnectedSubnets,
	}, nil)
	if err != nil {
		return "", err
	}
	return result.Directory, nil
}

func (r *Runner) collect(ctx context.Context, work plan, progress func(model.ScanProgress)) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	directory, err := newRunDirectory(r.root, r.now())
	if err != nil {
		return Result{}, err
	}
	r.logf("Network discovery output: %s", directory)
	current := &run{
		Runner: r, plan: work, directory: directory, progress: &progressReport{send: progress},
		services: sync.OnceValue(func() map[string]string { return serviceStates(ctx, r.commands) }),
	}
	err = current.steps(ctx)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = writeMarker(directory, r.now())
	}
	slices.SortFunc(current.states, byName)
	result := Result{Directory: directory, States: current.states}
	if err == nil {
		result.Probed = current.probed
	}
	return result, err
}

func (r *Runner) logf(format string, arguments ...any) {
	r.logMu.Lock()
	defer r.logMu.Unlock()
	_, _ = fmt.Fprintf(r.log, format+"\n", arguments...)
}

// parallel calls job for each index below count, at most limit at a time, and
// waits for all of them. The first error ends the context of the others.
func parallel(ctx context.Context, count, limit int, job func(ctx context.Context, index int) error) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	failures := make([]error, count)
	slots := make(chan struct{}, limit)
	var group sync.WaitGroup
	for index := range count {
		slots <- struct{}{}
		group.Go(func() {
			defer func() { <-slots }()
			if failures[index] = job(ctx, index); failures[index] != nil {
				stop()
			}
		})
	}
	group.Wait()
	return errors.Join(failures...)
}
