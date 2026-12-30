package probe

import (
	"net/netip"
	"slices"

	"udit.ca/network-atlas/internal/config"
	"udit.ca/network-atlas/internal/model"
)

// maxBroadcastBits is the longest prefix that still has a network and a
// broadcast address.
const maxBroadcastBits = 30

// scope is a subnet that may be probed.
type scope struct {
	prefix netip.Prefix
	iface  string
	// gateway is the zero Addr when the subnet has none inside itself.
	gateway netip.Addr
}

// scopedHost is an address that may be probed.
type scopedHost struct {
	address netip.Addr
	mac     string
	iface   string
	scope   scope
}

// approvedScopes keeps the subnets that are approved and private, whatever the
// caller says about the rest.
func approvedScopes(subnets []model.Subnet) []scope {
	var scopes []scope
	for _, subnet := range subnets {
		prefix, err := config.ParseSubnet(subnet.CIDR)
		if err != nil || !subnet.Approved {
			continue
		}
		result := scope{prefix: prefix, iface: subnet.Interface}
		if gateway, err := netip.ParseAddr(subnet.Gateway); err == nil && result.holds(gateway) {
			result.gateway = gateway
		}
		scopes = append(scopes, result)
	}
	return scopes
}

// holds reports whether an address is one host of the subnet.
func (s scope) holds(address netip.Addr) bool {
	return s.prefix.Contains(address) && !s.reserved(address)
}

// reserved reports whether an address of the subnet names all of its hosts
// rather than one. Probing one would be a broadcast.
func (s scope) reserved(address netip.Addr) bool {
	if s.prefix.Bits() > maxBroadcastBits {
		return false
	}
	return address == s.prefix.Addr() || !s.prefix.Contains(address.Next())
}

// scopeOf finds the subnet of an address, preferring the one on its interface.
// An address that is reserved in any of the subnets has none.
func scopeOf(scopes []scope, address netip.Addr, iface string) (scope, bool) {
	containing := slices.DeleteFunc(slices.Clone(scopes), func(s scope) bool { return !s.prefix.Contains(address) })
	if len(containing) == 0 || slices.ContainsFunc(containing, func(s scope) bool { return s.reserved(address) }) {
		return scope{}, false
	}
	index := slices.IndexFunc(containing, func(s scope) bool { return s.iface == iface })
	return containing[max(index, 0)], true
}

// scopedHosts returns the hosts of the targets that may be probed, each address
// once, keeping a MAC that any of its entries names.
func scopedHosts(targets model.ProbeTargets) []scopedHost {
	scopes := approvedScopes(targets.Subnets)
	var hosts []scopedHost
	listed := map[netip.Addr]int{}
	for _, host := range targets.Hosts {
		address := host.Address.Unmap()
		if index, found := listed[address]; found {
			if hosts[index].mac == "" {
				hosts[index].mac = host.MAC
			}
			continue
		}
		subnet, found := scopeOf(scopes, address, host.Interface)
		if !found {
			continue
		}
		iface := host.Interface
		if iface == "" {
			iface = subnet.iface
		}
		listed[address] = len(hosts)
		hosts = append(hosts, scopedHost{address: address, mac: host.MAC, iface: iface, scope: subnet})
	}
	return hosts
}
