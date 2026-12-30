package identity

import (
	"net/netip"
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// draft is a device while a round is merged into it.
type draft struct {
	before *model.Device // nil for a new device
	after  model.Device
	batch  []*observation

	// gone marks a device that was merged into another.
	gone bool
	// survivor marks a device that another was merged into.
	survivor bool
	// historical marks a batch that is older than what is stored, which leaves
	// the present state alone.
	historical bool
	// inherited holds the services that came with a merged device.
	inherited map[serviceID]bool
}

// round is one merge of observations into the stored devices.
type round struct {
	now time.Time
	// at is the time of the latest observation, or now without one.
	at    time.Time
	host  model.Host
	newID func() string
	// sweep is set when a finished sweep is merged, and subnets are what it
	// covered.
	sweep   bool
	subnets []netip.Prefix

	drafts []*draft
	byMAC  map[string]*draft
	self   *draft
	// claims holds the addresses at which this round shows a device present.
	claims map[netip.Addr]*draft
	merged map[string]string
}

func newRound(
	devices []model.Device, host model.Host, sweep *model.ScanRequest, now time.Time, newID func() string,
) *round {
	r := &round{
		now: now, at: now, host: host, newID: newID,
		byMAC: map[string]*draft{}, claims: map[netip.Addr]*draft{}, merged: map[string]string{},
	}
	if sweep != nil {
		r.sweep = true
		r.subnets = prefixes(sweep.Subnets)
	}
	for _, device := range devices {
		d := &draft{before: &device, after: cloneDevice(device)}
		r.drafts = append(r.drafts, d)
		if device.MAC != "" {
			r.byMAC[device.MAC] = d
		}
		if device.ThisMachine && r.self == nil {
			r.self = d
		}
	}
	return r
}

func prefixes(subnets []model.Subnet) []netip.Prefix {
	var result []netip.Prefix
	for _, subnet := range subnets {
		if prefix, err := netip.ParsePrefix(subnet.CIDR); err == nil {
			result = append(result, prefix)
		}
	}
	return result
}

// cloneDevice copies what a round may change, leaving the original as the
// record of how the device was.
func cloneDevice(device model.Device) model.Device {
	device.LastSeenBy = slices.Clone(device.LastSeenBy)
	device.Addresses = slices.Clone(device.Addresses)
	device.Services = slices.Clone(device.Services)
	for index := range device.Services {
		device.Services[index].Binds = slices.Clone(device.Services[index].Binds)
	}
	device.Facts = slices.Clone(device.Facts)
	device.Peripherals = slices.Clone(device.Peripherals)
	return device
}

// add makes a device that was not known before.
func (r *round) add() *draft {
	d := &draft{after: model.Device{
		ID: r.newID(), State: model.StateOnline, Tags: []string{}, LastSeenBy: []string{},
		Addresses: []model.Address{}, Services: []model.Service{}, Facts: []model.Fact{},
	}}
	r.drafts = append(r.drafts, d)
	return d
}

// fold merges cleaned observations, oldest first, and then what follows from
// the round as a whole.
func (r *round) fold(observations []*observation) {
	if len(observations) > 0 {
		r.at = observations[len(observations)-1].ObservedAt
	}
	borrowMACs(observations)
	r.match(observations)
	for _, d := range r.drafts {
		if !d.gone && len(d.batch) > 0 {
			r.foldDevice(d)
		}
	}
	r.takeOver()
	if r.sweep {
		r.countMisses()
		r.moveGateways()
	}
}
