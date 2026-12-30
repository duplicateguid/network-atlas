package identity

import (
	"cmp"
	"net/netip"
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// provisionalWindow is how long after a record without a MAC was made a private
// MAC may still take it over.
const provisionalWindow = time.Hour

// borrowMACs gives an observation without a MAC the one that the same round
// saw at its address, from a presence rather than a cached entry, and from the
// later of two.
func borrowMACs(observations []*observation) {
	known := addressOwners(observations)
	for _, seen := range observations {
		if seen.MAC != "" || !sharesMAC(seen) {
			continue
		}
		for _, ip := range seen.ips {
			if donor := known[ip]; donor != nil {
				seen.MAC = donor.MAC
				break
			}
		}
	}
}

// sharesMAC reports whether an observation says which MAC is at an address.
// What this machine says of itself, and a dropped neighbour entry, do not.
func sharesMAC(seen *observation) bool {
	return !seen.ThisMachine && seen.Reach != model.ReachLost
}

// addressOwners is the observation that names the MAC of each address.
func addressOwners(observations []*observation) map[netip.Addr]*observation {
	owners := map[netip.Addr]*observation{}
	for _, seen := range observations {
		if seen.MAC == "" || !sharesMAC(seen) {
			continue
		}
		for _, ip := range seen.ips {
			if held := owners[ip]; held == nil || seen.present() || !held.present() {
				owners[ip] = seen
			}
		}
	}
	return owners
}

// ownIdentity is what tells an observation of this machine apart.
type ownIdentity struct {
	macs map[string]bool
	ips  map[netip.Addr]bool
}

func (r *round) ownIdentity(observations []*observation) ownIdentity {
	own := ownIdentity{macs: map[string]bool{}, ips: map[netip.Addr]bool{}}
	if r.self != nil {
		if r.self.after.MAC != "" {
			own.macs[r.self.after.MAC] = true
		}
		for _, ip := range currentIPs(r.self.after) {
			own.ips[ip] = true
		}
	}
	for _, seen := range observations {
		if !seen.ThisMachine {
			continue
		}
		if seen.MAC != "" {
			own.macs[seen.MAC] = true
		}
		for _, ip := range seen.ips {
			own.ips[ip] = true
		}
	}
	return own
}

func (o ownIdentity) covers(seen *observation) bool {
	if seen.ThisMachine {
		return true
	}
	if seen.MAC != "" {
		return o.macs[seen.MAC]
	}
	return slices.ContainsFunc(seen.ips, func(ip netip.Addr) bool { return o.ips[ip] })
}

// match gives every observation to a device: this machine's first, then those
// with a MAC, then those that only have an address.
func (r *round) match(observations []*observation) {
	own := r.ownIdentity(observations)
	var mine, unnamed []*observation
	var macs []string
	named := map[string][]*observation{}
	for _, seen := range observations {
		switch {
		case own.covers(seen):
			mine = append(mine, seen)
		case seen.MAC != "":
			if named[seen.MAC] == nil {
				macs = append(macs, seen.MAC)
			}
			named[seen.MAC] = append(named[seen.MAC], seen)
		default:
			unnamed = append(unnamed, seen)
		}
	}
	if len(mine) > 0 {
		r.matchSelf(mine, own)
	}
	for _, mac := range macs {
		r.matchMAC(mac, named[mac])
	}
	// Those that show presence come first, since only they can make a device.
	slices.SortStableFunc(unnamed, func(a, b *observation) int { return cmp.Compare(absence(a), absence(b)) })
	for _, seen := range unnamed {
		r.matchAddress(seen)
	}
}

func absence(seen *observation) int {
	if seen.present() {
		return 0
	}
	return 1
}

// assign gives observations to a device.
func (r *round) assign(d *draft, observations ...*observation) {
	d.batch = append(d.batch, observations...)
	for _, seen := range observations {
		if !seen.present() {
			continue
		}
		for _, ip := range seen.ips {
			r.claims[ip] = d
		}
	}
}

// matchSelf finds the one device of this machine, and merges into it whatever
// was recorded apart from it.
func (r *round) matchSelf(mine []*observation, own ownIdentity) {
	ips := presentIPs(mine)
	others := r.records(func(d *draft) bool {
		if d == r.self || d.before == nil {
			return false
		}
		if d.after.MAC != "" {
			return own.macs[d.after.MAC]
		}
		return d.after.State == model.StateOnline && holdsAny(d.after, ips)
	})
	if r.self == nil && len(others) > 0 {
		r.self, others = others[0], others[1:]
	}
	if r.self == nil {
		r.self = r.add()
	}
	for _, other := range others {
		r.absorb(r.self, other)
	}
	r.self.after.ThisMachine = true
	if mac := r.primaryMAC(mine); mac != "" {
		r.setMAC(r.self, mac)
	}
	r.assign(r.self, mine...)
}

// primaryMAC is the MAC of the primary interface.
func (r *round) primaryMAC(mine []*observation) string {
	mac := ""
	for _, seen := range mine {
		if seen.MAC != "" && r.host.Interface != "" && seen.Interface == r.host.Interface {
			mac = seen.MAC
		}
	}
	return mac
}

func (r *round) setMAC(d *draft, mac string) {
	if r.byMAC[d.after.MAC] == d {
		delete(r.byMAC, d.after.MAC)
	}
	d.after.MAC = mac
	d.after.PrivateMAC = privateMAC(mac)
	r.byMAC[mac] = d
}

// matchMAC finds or makes the device of a MAC. A record without one at the same
// address turns out to be this device.
func (r *round) matchMAC(mac string, observations []*observation) {
	d := r.byMAC[mac]
	ips := presentIPs(observations)
	present := slices.ContainsFunc(observations, (*observation).present)
	var records []*draft
	if present {
		at := observations[0].ObservedAt
		records = r.records(func(record *draft) bool {
			return absorbable(record, mac, at) && holdsAny(record.after, ips)
		})
	}
	if d == nil {
		switch {
		case len(records) > 0:
			d, records = records[0], records[1:]
		case present:
			d = r.add()
		default:
			return
		}
		r.setMAC(d, mac)
	}
	for _, record := range records {
		r.absorb(d, record)
	}
	r.assign(d, observations...)
}

// absorbable reports whether a record without a MAC may become the device of a
// MAC without the user saying so.
func absorbable(record *draft, mac string, at time.Time) bool {
	device := record.before
	if device == nil || record.after.MAC != "" || record.gone || len(record.batch) > 0 {
		return false
	}
	if device.ThisMachine || device.State != model.StateOnline {
		return false
	}
	return !privateMAC(mac) || (!touched(*device) && at.Sub(device.FirstSeen) <= provisionalWindow)
}

// touched reports whether the user said anything about a device.
func touched(device model.Device) bool {
	return device.Known || slices.ContainsFunc(device.Facts, func(fact model.Fact) bool {
		return fact.Level == model.LevelYours
	})
}

// matchAddress gives an observation that names no MAC to whoever holds its
// address.
func (r *round) matchAddress(seen *observation) {
	d := r.holder(seen.ips)
	if d == nil {
		if !seen.present() || !slices.ContainsFunc(seen.ips, identifying) {
			return
		}
		d = r.add()
	}
	r.assign(d, seen)
}

// identifying reports whether an address alone is enough to make a device of.
// An IPv6 or link local one is mostly a further address of a device already
// seen, which would then be listed twice.
func identifying(ip netip.Addr) bool {
	return ip.Is4() && !ip.IsLinkLocalUnicast()
}

// holder is the device at one of the addresses: one seen there in this round,
// else the one online and last seen.
func (r *round) holder(ips []netip.Addr) *draft {
	for _, ip := range ips {
		if d := r.claims[ip]; d != nil {
			return d
		}
	}
	holders := r.records(func(d *draft) bool { return holdsAny(d.after, ips) })
	if len(holders) == 0 {
		return nil
	}
	return slices.MinFunc(holders, func(a, b *draft) int {
		return cmp.Or(
			cmp.Compare(awayLast(a), awayLast(b)),
			b.after.LastSeen.Compare(a.after.LastSeen),
			cmp.Compare(a.after.ID, b.after.ID),
		)
	})
}

func awayLast(d *draft) int {
	if d.after.State == model.StateAway {
		return 1
	}
	return 0
}

// records lists the devices that remain and satisfy keep.
func (r *round) records(keep func(*draft) bool) []*draft {
	var result []*draft
	for _, d := range r.drafts {
		if !d.gone && keep(d) {
			result = append(result, d)
		}
	}
	return result
}

// absorb merges a stored device into another. The Store moves what the user and
// a model said, so only what was discovered is carried over here.
func (r *round) absorb(survivor, old *draft) {
	old.gone = true
	survivor.survivor = true
	r.merged[old.before.ID] = survivor.after.ID

	to, from := &survivor.after, old.after
	for _, fact := range from.Facts {
		if discovered(fact) {
			to.Facts = putFact(to.Facts, fact)
		}
	}
	for _, service := range from.Services {
		if indexOfService(to.Services, identifyService(service)) >= 0 {
			continue
		}
		to.Services = append(to.Services, service)
		if survivor.inherited == nil {
			survivor.inherited = map[serviceID]bool{}
		}
		survivor.inherited[identifyService(service)] = true
	}
	for _, address := range from.Addresses {
		if indexOfAddress(to.Addresses, address.IP) < 0 {
			address.Current = false
			to.Addresses = append(to.Addresses, address)
		}
	}
	to.Gateway = to.Gateway || from.Gateway
	to.FirstSeen = earliest(to.FirstSeen, from.FirstSeen)
}
