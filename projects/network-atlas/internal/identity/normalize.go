package identity

import (
	"bytes"
	"net"
	"net/netip"
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	// macLength is the number of bytes of a MAC address.
	macLength = 6
	// groupBit marks a multicast or broadcast address, localBit a locally
	// administered one, both in the first byte.
	groupBit = 0x01
	localBit = 0x02

	// maxValueRunes bounds the value of a stored fact, and maxTextRunes the
	// other texts that a device or a tool words, such as the instance name of a
	// service.
	maxValueRunes = 512
	maxTextRunes  = 256
)

// bounded cuts a text to at most limit runes.
func bounded(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	count := 0
	for index := range text {
		if count == limit {
			return text[:index]
		}
		count++
	}
	return text
}

// observation is a cleaned copy of a model.Observation.
type observation struct {
	model.Observation
	ips []netip.Addr
}

// present reports whether an observation shows that the device is there.
func (o *observation) present() bool {
	return o.Reach == model.ReachAnswered || o.Reach == model.ReachAdvertised
}

// clean copies the observations with MACs and addresses in one spelling, fills
// what a source left out, and returns them oldest first. What it cannot match to
// any device is left out.
func clean(observations []model.Observation, now time.Time) []*observation {
	result := make([]*observation, 0, len(observations))
	for _, raw := range observations {
		seen := &observation{Observation: raw, ips: parseAddresses(raw.Addresses)}
		seen.MAC = normalizeMAC(raw.MAC)
		if seen.MAC == "" && len(seen.ips) == 0 && !seen.ThisMachine {
			continue
		}
		if seen.ObservedAt.IsZero() {
			seen.ObservedAt = now
		}
		// This program running shows that this machine is there.
		if seen.ThisMachine {
			seen.Reach = model.ReachAnswered
		}
		seen.Facts = cleanFacts(seen)
		seen.Services = cleanServices(seen)
		result = append(result, seen)
	}
	slices.SortStableFunc(result, func(a, b *observation) int { return a.ObservedAt.Compare(b.ObservedAt) })
	return result
}

// normalizeMAC returns the address lower case and colon separated, or nothing
// when it does not name one network interface.
func normalizeMAC(value string) string {
	parsed, err := net.ParseMAC(value)
	if err != nil || len(parsed) != macLength {
		return ""
	}
	if parsed[0]&groupBit != 0 || bytes.Equal(parsed, make([]byte, macLength)) {
		return ""
	}
	return parsed.String()
}

// privateMAC reports whether a normalized address is locally administered.
func privateMAC(mac string) bool {
	parsed, err := net.ParseMAC(mac)
	return err == nil && parsed[0]&localBit != 0
}

// parseAddresses keeps the addresses that can tell one device from another,
// without zones and repeats.
func parseAddresses(values []string) []netip.Addr {
	var result []netip.Addr
	for _, value := range values {
		parsed, err := netip.ParseAddr(value)
		if err != nil {
			continue
		}
		parsed = parsed.Unmap().WithZone("")
		if parsed.IsLoopback() || parsed.IsUnspecified() || parsed.IsMulticast() || slices.Contains(result, parsed) {
			continue
		}
		result = append(result, parsed)
	}
	return result
}

// cleanFacts keeps the discovered facts, which are all an observation may carry.
func cleanFacts(seen *observation) []model.Fact {
	var result []model.Fact
	for _, fact := range seen.Facts {
		if fact.Field == "" || fact.Value == "" || !discovered(fact) {
			continue
		}
		if fact.Source == "" {
			fact.Source = seen.Source
		}
		if fact.ObservedAt.IsZero() {
			fact.ObservedAt = seen.ObservedAt
		}
		fact.Value, fact.Detail = bounded(fact.Value, maxValueRunes), bounded(fact.Detail, maxTextRunes)
		result = append(result, fact)
	}
	return result
}

func cleanServices(seen *observation) []model.Service {
	var result []model.Service
	for _, service := range seen.Services {
		if service.Name == "" {
			continue
		}
		service.Name, service.Instance = bounded(service.Name, maxTextRunes), bounded(service.Instance, maxTextRunes)
		service.Process, service.Label = bounded(service.Process, maxTextRunes), bounded(service.Label, maxTextRunes)
		if service.Source == "" {
			service.Source = seen.Source
		}
		if service.Label == "" {
			service.Label = service.Name
		}
		if service.Exposure == "" {
			service.Exposure = model.ExposureUnknown
		}
		if service.FirstSeen.IsZero() {
			service.FirstSeen = seen.ObservedAt
		}
		if service.LastSeen.IsZero() {
			service.LastSeen = seen.ObservedAt
		}
		service.Binds = slices.Clone(service.Binds)
		result = append(result, service)
	}
	return result
}
