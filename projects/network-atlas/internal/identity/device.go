package identity

import (
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// lateTolerance is how much older than the last sighting a batch may be and
// still describe the present. A sweep's captures are older than what a listener
// heard while it ran.
const lateTolerance = time.Hour

// seen sums up what a batch shows about the presence of a device.
type seen struct {
	present     bool
	first, last time.Time
	reach       model.Reach
	sources     []string
}

func presenceOf(batch []*observation) seen {
	var result seen
	for _, one := range batch {
		if !one.present() {
			continue
		}
		result.first = earliest(result.first, one.ObservedAt)
		result.last = latest(result.last, one.ObservedAt)
		if result.reach != model.ReachAnswered {
			result.reach = one.Reach
		}
		if !slices.Contains(result.sources, one.Source) {
			result.sources = append(result.sources, one.Source)
		}
		result.present = true
	}
	return result
}

// earliest and latest take a zero time as unknown.
func earliest(a, b time.Time) time.Time {
	if a.IsZero() || (!b.IsZero() && b.Before(a)) {
		return b
	}
	return a
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// foldDevice merges a device's batch into it.
func (r *round) foldDevice(d *draft) {
	slices.SortStableFunc(d.batch, func(a, b *observation) int { return a.ObservedAt.Compare(b.ObservedAt) })
	presence := presenceOf(d.batch)
	d.historical = d.before != nil && presence.present &&
		presence.last.Before(d.before.LastSeen.Add(-lateTolerance))

	d.after.PrivateMAC = privateMAC(d.after.MAC)
	d.after.Gateway = d.after.Gateway || d.namesGateway()
	foldFacts(d)
	foldServices(d, presence)
	foldPeripherals(d)
	r.foldAddresses(d, presence)
	foldPresence(d, presence)
}

func foldPresence(d *draft, presence seen) {
	if !presence.present {
		return
	}
	d.after.FirstSeen = earliest(d.after.FirstSeen, presence.first)
	if d.historical {
		return
	}
	d.after.State = model.StateOnline
	d.after.MissedSweeps = 0
	d.after.Reach = presence.reach
	d.after.LastSeen = latest(d.after.LastSeen, presence.last)
	d.after.LastSeenBy = presence.sources
}

// namesGateway reports whether a batch about the present calls a device a
// gateway.
func (d *draft) namesGateway() bool {
	return !d.historical && slices.ContainsFunc(d.batch, func(one *observation) bool { return one.Gateway })
}

// countMisses counts this sweep against every device it should have seen. One
// that was seen after the sweep, as when an old run is imported, is not missed.
func (r *round) countMisses() {
	missed := r.records(func(d *draft) bool {
		return d.before != nil && !d.after.ThisMachine && r.covered(d.after) &&
			!slices.ContainsFunc(d.batch, (*observation).present) &&
			!d.before.LastSeen.After(r.at.Add(lateTolerance))
	})
	for _, d := range missed {
		miss(d)
	}
}

// miss counts one sweep that did not show a device, and marks it away after
// model.AwayAfterSweeps of them.
func miss(d *draft) {
	trace := traceOf(d.batch)
	if trace != "" {
		d.after.Reach = trace
	}
	d.after.MissedSweeps = min(d.after.MissedSweeps+1, model.AwayAfterSweeps)
	if d.after.MissedSweeps < model.AwayAfterSweeps || d.after.State != model.StateOnline {
		return
	}
	d.after.State = model.StateAway
	if trace == "" {
		d.after.Reach = model.ReachLost
	}
}

// traceOf is what the neighbour table still said about a missed device.
func traceOf(batch []*observation) model.Reach {
	var trace model.Reach
	for _, one := range batch {
		if one.Reach == model.ReachCached || one.Reach == model.ReachLost {
			trace = one.Reach
		}
	}
	return trace
}

// covered reports whether a device holds an address that the sweep covered.
func (r *round) covered(device model.Device) bool {
	return slices.ContainsFunc(currentIPs(device), r.inSweep)
}

// moveGateways takes the gateway flag from the others on a subnet for which the
// sweep named a gateway.
func (r *round) moveGateways() {
	gateways := r.records((*draft).namesGateway)
	for _, subnet := range r.subnets {
		on := func(d *draft) bool {
			return slices.ContainsFunc(currentIPs(d.after), subnet.Contains)
		}
		if !slices.ContainsFunc(gateways, on) {
			continue
		}
		for _, d := range r.records(func(d *draft) bool { return !d.namesGateway() && on(d) }) {
			d.after.Gateway = false
		}
	}
}
