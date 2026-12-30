package parse

import (
	"net/netip"
	"slices"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

const (
	// deletedPrefix starts a line of `ip monitor neigh` about an entry that the
	// kernel dropped, and deletedState is recorded as its state.
	deletedPrefix = "Deleted "
	deletedState  = "DELETED"

	stateReachable = "REACHABLE"
	stateFailed    = "FAILED"
)

// neighbourStates are the states that `ip` prints.
var neighbourStates = []string{
	stateReachable, stateFailed, "STALE", "DELAY", "PROBE", "INCOMPLETE", "PERMANENT", "NOARP", "NONE",
}

// Neighbours reads `ip neigh show`, giving one observation for each entry.
func Neighbours(text string, c Capture) []model.Observation {
	var result []model.Observation
	for _, line := range strings.Split(text, "\n") {
		if seen, ok := NeighbourLine(line, c); ok {
			result = append(result, seen)
		}
	}
	return result
}

// NeighbourLine reads one line of `ip neigh show` or `ip monitor neigh`. It
// reports false for a line that is not a neighbour entry.
func NeighbourLine(line string, c Capture) (model.Observation, bool) {
	entry, deleted := strings.CutPrefix(strings.TrimSpace(line), deletedPrefix)
	fields := strings.Fields(entry)
	if len(fields) == 0 {
		return model.Observation{}, false
	}
	address, err := netip.ParseAddr(fields[0])
	if err != nil {
		return model.Observation{}, false
	}
	state := deletedState
	if !deleted {
		state = neighbourState(fields)
	}
	seen := c.observation(model.SourceNeighbour)
	seen.Addresses = []string{address.String()}
	seen.Interface = valueAfter(fields, "dev")
	seen.MAC = strings.ToLower(valueAfter(fields, "lladdr"))
	seen.Reach = neighbourReach(state)
	seen.Facts = append(c.stated(model.FieldNeighbour, model.SourceNeighbour, state, "neighbour table"),
		c.vendorFacts(seen.MAC)...)
	seen.Evidence = c.evidence(model.SourceNeighbour, strings.TrimSpace(line))
	return seen, true
}

// neighbourState finds the state, which is not always the last word.
func neighbourState(fields []string) string {
	for _, field := range slices.Backward(fields) {
		if slices.Contains(neighbourStates, field) {
			return field
		}
	}
	return ""
}

// neighbourReach says what a state shows. Only a reachable neighbour has
// answered lately; the other entries may be left from a device that is gone.
func neighbourReach(state string) model.Reach {
	switch state {
	case stateReachable:
		return model.ReachAnswered
	case stateFailed, deletedState:
		return model.ReachLost
	default:
		return model.ReachCached
	}
}

// valueAfter is the word that follows a keyword.
func valueAfter(fields []string, keyword string) string {
	index := slices.Index(fields, keyword)
	if index < 0 || index+1 >= len(fields) {
		return ""
	}
	return fields[index+1]
}
