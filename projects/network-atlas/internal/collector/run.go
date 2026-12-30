package collector

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// The exit statuses that a capture shows for a command that was stopped, which
// are those of the shell and of timeout(1).
const (
	exitTimeout     = 124
	exitInterrupted = 130
)

const (
	stepLocal = iota + 1
	stepNetwork
	stepNeighbours
	lastStep = stepNeighbours
)

// plan says what a run does.
type plan struct {
	tiers   []model.Tier
	subnets []model.Subnet
	// connected takes the subnets from the routes of this machine instead.
	connected bool
	// noSubnets is what to say when there is nothing to probe.
	noSubnets string
}

// run is one run on its way.
type run struct {
	*Runner
	plan
	directory string
	progress  *progressReport
	// services returns the states of the network managers, asked for once.
	services func() map[string]string
	// probed is what probe reached. Only one goroutine at a time uses it.
	probed []model.Subnet

	mu     sync.Mutex
	states []model.CollectorState
}

// attempt says how one try of a collector went.
type attempt struct {
	// status is empty when the end of the run interrupted it.
	status   model.CollectorStatus
	exitCode *int
	started  time.Time
	took     time.Duration
	stdout   string
	summary  string
}

// steps runs the collectors. It returns nil when ctx ends, and an error only
// when a capture cannot be written or read.
func (r *run) steps(ctx context.Context) error {
	if err := writeMetadata(r.directory, r.now()); err != nil {
		return err
	}
	r.progress.update(func(p *model.ScanProgress) { p.Step, p.Steps = stepLocal, lastStep })
	if err := r.captureAll(ctx, localCaptures); err != nil || ctx.Err() != nil {
		return err
	}
	if r.connected {
		subnets, err := connectedSubnets(r.directory)
		if err != nil {
			return err
		}
		r.subnets = subnets
	}
	targets, err := r.targets()
	if err != nil {
		return err
	}
	r.progress.update(func(p *model.ScanProgress) { p.Step = stepNetwork })
	if err := r.askNetwork(ctx, targets); err != nil || ctx.Err() != nil {
		return err
	}
	r.progress.update(func(p *model.ScanProgress) { p.Step, p.Target = stepNeighbours, "" })
	neighbours, err := r.capture(ctx, neighboursAfter)
	if err != nil || ctx.Err() != nil {
		return err
	}
	if neighbours.status != model.CollectorOK {
		// Devices that only the neighbour table shows would seem to be gone.
		r.probed = nil
	}
	return r.lookUpNames(ctx, neighbours.stdout, targets)
}

// askNetwork probes the targets and browses for services at the same time.
func (r *run) askNetwork(ctx context.Context, targets []target) error {
	jobs := []func(context.Context) error{
		func(ctx context.Context) error { return r.probe(ctx, targets) },
		func(ctx context.Context) error { return r.browse(ctx, targets) },
	}
	return parallel(ctx, len(jobs), len(jobs), func(ctx context.Context, index int) error { return jobs[index](ctx) })
}

func (r *run) captureAll(ctx context.Context, captures []capture) error {
	return parallel(ctx, len(captures), len(captures), func(ctx context.Context, index int) error {
		_, err := r.capture(ctx, captures[index])
		return err
	})
}

// capture runs a collector if the tiers need it, it applies to this machine and
// it is not paused. Otherwise the attempt is empty.
func (r *run) capture(ctx context.Context, c capture) (attempt, error) {
	if !c.inAny(r.tiers) {
		return attempt{}, nil
	}
	if reason := notApplicable(c.unit, r.services); reason != "" {
		r.skip(c.collector, reason)
		return attempt{}, nil
	}
	if r.paused(c.collector) {
		return attempt{}, nil
	}
	tried, err := r.command(ctx, c.name, c.command, c.timeout)
	if err != nil {
		return attempt{}, err
	}
	r.record(c.collector, tried)
	return tried, nil
}

// command runs a command and keeps its output under a name.
func (r *run) command(ctx context.Context, name string, command []string, timeout time.Duration) (attempt, error) {
	started := r.now()
	executable, err := r.commands.lookPath(command[0])
	if err != nil {
		r.logf("Skipped %s: %s is unavailable", name, command[0])
		return unavailable(command[0], started), writeCapture(r.directory, name, unavailableText(command[0]))
	}
	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	result := r.commands.run(commandCtx, executable, command[1:]...)
	finished := r.now()
	status, code := judge(ctx, commandCtx, result.exitCode)
	output := result.stdout + result.stderr
	if status == model.CollectorTimeout {
		output += "\n" + timedOutText(timeout)
	}
	tried := attempt{
		status: status, exitCode: &code, started: started, took: finished.Sub(started),
		stdout: result.stdout, summary: summarize(status, code, result.stderr),
	}
	content := fmt.Sprintf("Command: %s\nStarted: %s\n\n%s\nExit status: %d\nFinished: %s\n",
		shellJoin(command), formatTime(started), output, code, formatTime(finished))
	if err := writeCapture(r.directory, name, content); err != nil {
		return attempt{}, err
	}
	r.logf("Saved %s.txt (exit %d)", name, code)
	return tried, nil
}

// judge tells a command that failed from one that ran out of time and from one
// that the end of the run stopped, which has no status.
func judge(run, command context.Context, exitCode int) (model.CollectorStatus, int) {
	switch {
	case exitCode == 0:
		return model.CollectorOK, exitCode
	case run.Err() != nil:
		return "", exitInterrupted
	case command.Err() != nil:
		return model.CollectorTimeout, exitTimeout
	default:
		return model.CollectorFailed, exitCode
	}
}

func unavailable(tool string, at time.Time) attempt {
	return attempt{status: model.CollectorUnavailable, started: at, summary: tool + " is not installed."}
}

func summarize(status model.CollectorStatus, exitCode int, stderr string) string {
	switch status {
	case model.CollectorTimeout:
		return "No answer within the deadline."
	case model.CollectorFailed:
		if said := lastLine(stderr); said != "" {
			return said
		}
		return fmt.Sprintf("Exited with status %d.", exitCode)
	case model.CollectorOK, model.CollectorRunning, model.CollectorUnavailable,
		model.CollectorNotApplicable, model.CollectorPaused:
	}
	return ""
}

// record files how a collector fared, unless the end of the run interrupted it.
func (r *run) record(c collector, tried attempt) {
	if tried.status != "" {
		r.report(r.health.record(c, tried))
	}
}

// skip files that a collector has nothing to do here.
func (r *run) skip(c collector, reason string) {
	r.logf("Skipped %s: %s", c.name, reason)
	r.report(r.health.skip(c, reason))
}

// paused reports whether a collector sits this run out, and files it if so.
func (r *run) paused(c collector) bool {
	state, paused := r.health.paused(c.name, r.now())
	if paused {
		r.logf("Skipped %s: paused until %s", c.name, formatTime(state.RetryAfter))
		r.report(state)
	}
	return paused
}

func (r *run) report(state model.CollectorState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.states = append(r.states, state)
}

func byName(a, b model.CollectorState) int { return strings.Compare(a.Name, b.Name) }

// progressReport passes on how far a run is, one call at a time.
type progressReport struct {
	mu      sync.Mutex
	current model.ScanProgress
	send    func(model.ScanProgress)
}

func (p *progressReport) update(change func(*model.ScanProgress)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change(&p.current)
	if p.send != nil {
		p.send(p.current)
	}
}
