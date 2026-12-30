package probe

import (
	"net"
	"strconv"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	// macBytes is the length of an interface's MAC address.
	macBytes = 6
	// groupBit marks a multicast or broadcast address and localBit a locally
	// administered one, both in the first byte.
	groupBit = 0x01
	localBit = 0x02

	privacyDetail = "locally administered bit"
)

// privateMAC reports whether a MAC address was made up by software, as privacy
// features do, rather than assigned by the maker. ok is false for a value that
// does not name one interface.
func privateMAC(mac string) (private, ok bool) {
	address, err := net.ParseMAC(mac)
	if err != nil || len(address) != macBytes || address[0]&groupBit != 0 || isZero(address) {
		return false, false
	}
	return address[0]&localBit != 0, true
}

func isZero(address net.HardwareAddr) bool {
	for _, value := range address {
		if value != 0 {
			return false
		}
	}
	return true
}

// privacyObservation says whether a host's MAC address is private. It sends
// nothing and says nothing about presence.
func privacyObservation(host scopedHost, tier model.Tier, at time.Time) (model.Observation, bool) {
	private, ok := privateMAC(host.mac)
	if !ok {
		return model.Observation{}, false
	}
	seen := host.observation(model.SourceMACPrefix, tier, at)
	seen.Facts = []model.Fact{{
		Field: model.FieldPrivateMAC, Value: strconv.FormatBool(private), Source: model.SourceMACPrefix,
		Level: model.LevelDerived, ObservedAt: at, Detail: privacyDetail,
	}}
	return seen, true
}
