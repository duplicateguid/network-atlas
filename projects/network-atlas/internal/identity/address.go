package identity

import (
	"cmp"
	"net/netip"
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	// ipv6Expiry is how long a present device keeps an IPv6 address that is not
	// seen any more. Temporary addresses are replaced daily.
	ipv6Expiry = 24 * time.Hour
	// maxPastAddresses bounds the history of addresses a device no longer holds.
	maxPastAddresses = 32
)

func familyOf(ip netip.Addr) model.Family {
	if ip.Is4() {
		return model.FamilyIPv4
	}
	return model.FamilyIPv6
}

func indexOfAddress(addresses []model.Address, ip string) int {
	return slices.IndexFunc(addresses, func(address model.Address) bool { return address.IP == ip })
}

// currentIPs are the addresses a device holds now.
func currentIPs(device model.Device) []netip.Addr {
	var result []netip.Addr
	for _, address := range device.Addresses {
		if ip, err := netip.ParseAddr(address.IP); err == nil && address.Current {
			result = append(result, ip)
		}
	}
	return result
}

func holdsAny(device model.Device, ips []netip.Addr) bool {
	return slices.ContainsFunc(currentIPs(device), func(ip netip.Addr) bool { return slices.Contains(ips, ip) })
}

func presentIPs(observations []*observation) []netip.Addr {
	var result []netip.Addr
	for _, one := range observations {
		if one.present() {
			result = append(result, one.ips...)
		}
	}
	return result
}

func (r *round) inSweep(ip netip.Addr) bool {
	return slices.ContainsFunc(r.subnets, func(subnet netip.Prefix) bool { return subnet.Contains(ip) })
}

// foldAddresses takes the addresses of a batch and retires those the device no
// longer holds.
func (r *round) foldAddresses(d *draft, presence seen) {
	for _, one := range d.batch {
		if one.present() {
			for _, ip := range one.ips {
				putAddress(d, ip, one, !d.historical)
			}
		}
	}
	fillFamilies(d)
	if !d.historical {
		replaceByNew(d)
		retireLost(d)
		retireUnlisted(d)
		if presence.present {
			r.retireUnseen(d)
			expireIPv6(d, presence.last)
		}
	}
	d.after.Addresses = r.sortAddresses(d.after.Addresses)
}

// putAddress records that a device was seen at an address.
func putAddress(d *draft, ip netip.Addr, one *observation, current bool) {
	text := ip.String()
	index := indexOfAddress(d.after.Addresses, text)
	if index < 0 {
		d.after.Addresses = append(d.after.Addresses, model.Address{
			IP: text, Family: familyOf(ip), Interface: one.Interface, Current: current,
			FirstSeen: one.ObservedAt, LastSeen: one.ObservedAt,
		})
		return
	}
	address := &d.after.Addresses[index]
	address.Current = address.Current || current
	address.FirstSeen = earliest(address.FirstSeen, one.ObservedAt)
	address.LastSeen = latest(address.LastSeen, one.ObservedAt)
	if current && one.Interface != "" {
		address.Interface = one.Interface
	}
}

// fillFamilies takes an address from a cached entry or a lookup only for a
// family of which the device has none.
func fillFamilies(d *draft) {
	for _, one := range d.batch {
		if one.present() || one.Reach == model.ReachLost {
			continue
		}
		for _, ip := range one.ips {
			if !hasCurrent(d.after, familyOf(ip)) {
				putAddress(d, ip, one, true)
			}
		}
	}
}

func hasCurrent(device model.Device, family model.Family) bool {
	return slices.ContainsFunc(device.Addresses, func(address model.Address) bool {
		return address.Current && address.Family == family
	})
}

// heldBefore reports whether the stored device ever had an address.
func (d *draft) heldBefore(ip string) bool {
	return d.before != nil && indexOfAddress(d.before.Addresses, ip) >= 0
}

// shown reports whether the batch shows the device present at an address.
func (d *draft) shown(ip string) bool {
	parsed, err := netip.ParseAddr(ip)
	return err == nil && slices.Contains(presentIPs(d.batch), parsed)
}

// retire marks the current addresses that drop selects as no longer held, but
// never the last one of a family.
func retire(d *draft, drop func(model.Address) bool) {
	for index := range d.after.Addresses {
		address := &d.after.Addresses[index]
		if !address.Current || !drop(*address) {
			continue
		}
		address.Current = false
		if !hasCurrent(d.after, address.Family) {
			address.Current = true
		}
	}
}

// replaceByNew retires the IPv4 addresses that one the device never held takes
// the place of.
func replaceByNew(d *draft) {
	for _, fresh := range slices.Clone(d.after.Addresses) {
		if fresh.Family != model.FamilyIPv4 || d.heldBefore(fresh.IP) || !d.shown(fresh.IP) {
			continue
		}
		retire(d, func(old model.Address) bool {
			return old.Family == model.FamilyIPv4 && d.heldBefore(old.IP) && !d.shown(old.IP) &&
				sameInterface(old.Interface, fresh.Interface)
		})
	}
}

func sameInterface(a, b string) bool {
	return a == "" || b == "" || a == b
}

// retireLost retires what the neighbour table dropped.
func retireLost(d *draft) {
	var lost []string
	for _, one := range d.batch {
		if one.Reach != model.ReachLost {
			continue
		}
		for _, ip := range one.ips {
			lost = append(lost, ip.String())
		}
	}
	retire(d, func(address model.Address) bool {
		return slices.Contains(lost, address.IP) && !d.shown(address.IP)
	})
}

// retireUnlisted retires what an interface of this machine no longer has, since
// the interface list names every address.
func retireUnlisted(d *draft) {
	var interfaces []string
	for _, one := range d.batch {
		if one.ThisMachine && one.Source == model.SourceIP && one.Interface != "" {
			interfaces = append(interfaces, one.Interface)
		}
	}
	retire(d, func(address model.Address) bool {
		return slices.Contains(interfaces, address.Interface) && !d.shown(address.IP)
	})
}

// retireUnseen retires an IPv4 address on a swept subnet at which a sweep that
// found the device did not.
func (r *round) retireUnseen(d *draft) {
	if !r.sweep || !slices.ContainsFunc(presentIPs(d.batch), netip.Addr.Is4) {
		return
	}
	retire(d, func(address model.Address) bool {
		ip, err := netip.ParseAddr(address.IP)
		return err == nil && ip.Is4() && r.inSweep(ip) && !d.shown(address.IP)
	})
}

func expireIPv6(d *draft, now time.Time) {
	retire(d, func(address model.Address) bool {
		return address.Family == model.FamilyIPv6 && now.Sub(address.LastSeen) > ipv6Expiry
	})
}

// takeOver retires an address that another device was found at.
func (r *round) takeOver() {
	for _, d := range r.records(func(*draft) bool { return true }) {
		retire(d, func(address model.Address) bool {
			ip, err := netip.ParseAddr(address.IP)
			if err != nil {
				return false
			}
			owner := r.claims[ip]
			return owner != nil && owner != d && !owner.gone && !owner.historical && !d.shown(address.IP)
		})
	}
}

// sortAddresses puts the current addresses first, those of the primary
// interface and IPv4 ahead, then the past ones from the latest, and drops the
// oldest of those beyond maxPastAddresses.
func (r *round) sortAddresses(addresses []model.Address) []model.Address {
	rank := func(address model.Address) int {
		score := 0
		if address.Interface != r.host.Interface {
			score++
		}
		if address.Family != model.FamilyIPv4 {
			score += 2
		}
		return score
	}
	slices.SortStableFunc(addresses, func(a, b model.Address) int {
		switch {
		case a.Current != b.Current:
			return cmp.Compare(boolRank(a.Current), boolRank(b.Current))
		case a.Current:
			return cmp.Or(cmp.Compare(rank(a), rank(b)), compareIPs(a.IP, b.IP))
		default:
			return cmp.Or(b.LastSeen.Compare(a.LastSeen), compareIPs(a.IP, b.IP))
		}
	})
	current := 0
	for current < len(addresses) && addresses[current].Current {
		current++
	}
	return addresses[:min(len(addresses), current+maxPastAddresses)]
}

func boolRank(first bool) int {
	if first {
		return 0
	}
	return 1
}

func compareIPs(a, b string) int {
	first, errFirst := netip.ParseAddr(a)
	second, errSecond := netip.ParseAddr(b)
	if errFirst != nil || errSecond != nil {
		return cmp.Compare(a, b)
	}
	return first.Compare(second)
}
