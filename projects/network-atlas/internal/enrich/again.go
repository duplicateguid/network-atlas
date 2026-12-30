package enrich

import (
	"slices"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

// maxProposedNames is how many proposed names are kept for a device.
const maxProposedNames = 10

// askAgain turns the request about one device into one that asks for another
// name than those a model proposed and the user saw before. known are all stored
// devices.
func (b *batch) askAgain(known []model.Device, send model.AISend, redact redactor) {
	device := b.devices[0]
	state := b.known[device.ID]
	state.DeviceID = device.ID // a device that never waited has no stored state
	for _, fact := range device.Facts {
		if fact.Level == model.LevelSuggested && fact.Field == model.FieldName {
			state.ProposedNames = rememberName(state.ProposedNames, fact.Value)
		}
	}
	b.known[device.ID] = state
	b.again = true
	if !send.Names {
		return // an earlier name may come from a hostname
	}
	asked := &b.request.Devices[0]
	asked.RejectedNames = cleanNames(state.ProposedNames, redact.forDevices(known))
	*asked = shorten(*asked)
}

// cleanNames returns the names as they may be sent, without repeats.
func cleanNames(names []string, redact redactor) []string {
	var result []string
	for _, name := range names {
		if name = redact.clean(name); name != "" && !holdsName(result, name) {
			result = append(result, name)
		}
	}
	return result
}

// wasShown reports whether the user can see a proposed name: it was offered in
// one of the facts, or it is the name already shown. A name that was held back is
// not remembered, so that asking again can still offer it.
func wasShown(device model.Device, facts []model.Fact, name string) bool {
	return name != "" && (strings.EqualFold(name, device.Name) ||
		slices.ContainsFunc(facts, func(fact model.Fact) bool { return fact.Field == model.FieldName }))
}

// rememberName adds a name as the latest and drops the oldest beyond
// maxProposedNames. It leaves the given list as it is.
func rememberName(names []string, name string) []string {
	kept := slices.DeleteFunc(slices.Clone(names), func(old string) bool { return strings.EqualFold(old, name) })
	kept = append(kept, name)
	return kept[max(0, len(kept)-maxProposedNames):]
}

func holdsName(names []string, name string) bool {
	return slices.ContainsFunc(names, func(old string) bool { return strings.EqualFold(old, name) })
}

// isRejected reports whether an answer to a request that asked again repeats a
// name, as it was proposed or as it was sent.
func (b *batch) isRejected(index int, name string) bool {
	return b.again && (holdsName(b.known[b.devices[index].ID].ProposedNames, name) ||
		holdsName(b.request.Devices[index].RejectedNames, name))
}
