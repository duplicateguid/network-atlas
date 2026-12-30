package collector

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"udit.ca/network-atlas/internal/model"
)

const (
	// maxTimeouts is how many runs in a row a collector may time out before it
	// is paused.
	maxTimeouts = 3
	// The first pause covers a few runs of the tier.
	sweepPause     = time.Hour
	inventoryPause = 3 * 24 * time.Hour
	longestPause   = 7 * 24 * time.Hour
	// pauseSlack lets a run that starts moments before the end of a pause
	// count as after it. A daily run would otherwise skip one more day.
	pauseSlack = time.Minute

	serviceTimeout = 5 * time.Second
	stateInactive  = "inactive"
	stateUnknown   = "unknown"

	unitNetworkd       = "systemd-networkd.service"
	unitNetworkManager = "NetworkManager.service"
	nameNetworkd       = "systemd-networkd"

	maxSummary = 200
)

// networkManagers are the services that may manage the network, of which a
// machine runs one as a rule.
var networkManagers = []struct{ unit, name string }{
	{unitNetworkManager, "NetworkManager"},
	{unitNetworkd, nameNetworkd},
}

// health keeps the state of each collector from one run to the next. It is safe
// for concurrent use.
type health struct {
	mu     sync.Mutex
	states map[string]model.CollectorState
}

func newHealth(states []model.CollectorState) *health {
	result := &health{states: make(map[string]model.CollectorState, len(states))}
	for _, state := range states {
		result.states[state.Name] = state
	}
	return result
}

// paused returns the state of a collector that is to sit out a run at a time.
// A pause that ends implausibly late, as after the clock was set back, is over.
func (h *health) paused(name string, at time.Time) (model.CollectorState, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.states[name]
	left := state.RetryAfter.Sub(at)
	return state, state.Status == model.CollectorPaused && left > pauseSlack && left <= longestPause
}

// record notes how a collector fared and returns its new state.
func (h *health) record(c collector, tried attempt) model.CollectorState {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := model.CollectorState{
		Name: c.name, Label: c.label, Tier: c.tiers[0], Status: tried.status, LastRunAt: tried.started.Round(0),
		DurationMS: tried.took.Milliseconds(), Summary: tried.summary, ExitCode: tried.exitCode,
	}
	if c.name != hostProbes.name {
		state.SourceFile = c.name + captureExtension
	}
	if tried.status == model.CollectorTimeout {
		state.ConsecutiveTimeouts = h.states[c.name].ConsecutiveTimeouts + 1
	}
	if state.ConsecutiveTimeouts >= maxTimeouts {
		state.Status = model.CollectorPaused
		state.Summary = fmt.Sprintf("Timed out %d runs in a row.", state.ConsecutiveTimeouts)
		state.RetryAfter = state.LastRunAt.Add(pauseAfter(state.Tier, state.ConsecutiveTimeouts))
	}
	h.states[c.name] = state
	return state
}

// skip notes that a collector does not apply now and returns its new state.
func (h *health) skip(c collector, reason string) model.CollectorState {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := model.CollectorState{
		Name: c.name, Label: c.label, Tier: c.tiers[0], Status: model.CollectorNotApplicable,
		LastRunAt: h.states[c.name].LastRunAt, Summary: reason,
	}
	h.states[c.name] = state
	return state
}

// pauseAfter doubles the pause with each further timeout.
func pauseAfter(tier model.Tier, timeouts int) time.Duration {
	pause := inventoryPause
	if tier == model.TierSweep {
		pause = sweepPause
	}
	for ; timeouts > maxTimeouts && pause < longestPause; timeouts-- {
		pause *= 2
	}
	return min(pause, longestPause)
}

// serviceStates asks systemd for the states of the network managers. The result
// is empty when there is no telling.
func serviceStates(ctx context.Context, commands executor) map[string]string {
	executable, err := commands.lookPath("systemctl")
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	arguments := []string{"is-active"}
	for _, manager := range networkManagers {
		arguments = append(arguments, manager.unit)
	}
	// The exit status only says whether any is active.
	states := strings.Fields(commands.run(ctx, executable, arguments...).stdout)
	if len(states) != len(networkManagers) {
		return nil
	}
	result := map[string]string{}
	for index, manager := range networkManagers {
		result[manager.unit] = states[index]
	}
	return result
}

// notApplicable says why the tool of a service has nothing to tell on this
// machine, or nothing when it may. A service that failed is worth asking about.
func notApplicable(unit string, services func() map[string]string) string {
	if unit == "" {
		return ""
	}
	states := services()
	if state := states[unit]; state != stateInactive && state != stateUnknown {
		return ""
	}
	reason := ""
	for _, manager := range networkManagers {
		switch {
		case manager.unit == unit && reason == "":
			reason = manager.name + " is not running."
		case manager.unit != unit && states[manager.unit] == "active":
			reason = "This machine uses " + manager.name + "."
		}
	}
	return reason
}

// lastLine is the last line that says something, fit to be shown.
func lastLine(text string) string {
	text = strings.TrimSpace(strings.ToValidUTF8(text, ""))
	text = text[strings.LastIndexByte(text, '\n')+1:]
	text = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, text)
	if runes := []rune(text); len(runes) > maxSummary {
		text = string(runes[:maxSummary])
	}
	return text
}
