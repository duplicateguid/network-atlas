package enrich

import (
	"cmp"
	"slices"

	"udit.ca/network-atlas/internal/model"
)

// states are the stored enrichment states by device ID.
type states map[string]model.Enrichment

// needsAnswer reports whether a device should be sent: its evidence changed
// since it was last answered, and neither the user nor the device itself says
// both what it is and what it is called.
func needsAnswer(device model.Device, state model.Enrichment) bool {
	return device.EvidenceHash != state.EvidenceHash &&
		!(isSettled(device, model.FieldType) && isSettled(device, model.FieldName))
}

// statusBetweenRuns is the status of a device that is not being analysed now.
// While enrichment is off nothing is waiting.
func statusBetweenRuns(device model.Device, state model.Enrichment, enabled bool) model.EnrichmentStatus {
	if enabled && needsAnswer(device, state) {
		if state.Status == model.EnrichmentFailed {
			return model.EnrichmentFailed
		}
		return model.EnrichmentQueued
	}
	switch state.Status {
	case model.EnrichmentQueued, model.EnrichmentAnalysing, model.EnrichmentFailed:
		return restingStatus(device, state)
	case model.EnrichmentSuggested, model.EnrichmentDone:
	}
	return state.Status
}

// restingStatus is the status of a device that waits for nothing.
func restingStatus(device model.Device, state model.Enrichment) model.EnrichmentStatus {
	switch {
	case countSuggestions(device) > 0:
		return model.EnrichmentSuggested
	case state.EvidenceHash != "":
		return model.EnrichmentDone
	default:
		return ""
	}
}

func countSuggestions(device model.Device) int {
	count := 0
	for _, fact := range device.Facts {
		if fact.Level == model.LevelSuggested {
			count++
		}
	}
	return count
}

// nextDevices picks the devices of the next request, leaving out those that are
// being analysed. The failed ones come first, since they are sent again in the
// next run, and then those that have waited longest.
func nextDevices(devices []model.Device, known states, analysing []string) []model.Device {
	var waiting []model.Device
	for _, device := range devices {
		if needsAnswer(device, known[device.ID]) && !slices.Contains(analysing, device.ID) {
			waiting = append(waiting, device)
		}
	}
	slices.SortFunc(waiting, func(a, b model.Device) int {
		first, second := known[a.ID], known[b.ID]
		return cmp.Or(
			cmp.Compare(turn(first), turn(second)),
			first.UpdatedAt.Compare(second.UpdatedAt),
			cmp.Compare(a.ID, b.ID),
		)
	})
	return waiting[:min(len(waiting), MaxDevices)]
}

// turn orders the groups of waiting devices. One without a stored state was
// found after the last scan and goes last.
func turn(state model.Enrichment) int {
	switch {
	case state.Status == model.EnrichmentFailed:
		return 0
	case !state.UpdatedAt.IsZero():
		return 1
	default:
		return 2
	}
}
