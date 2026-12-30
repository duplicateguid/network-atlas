package model

import (
	"net/netip"
	"time"
)

// Observation is what one source saw of one device at one time, before it is
// matched to a stored device. Parsers, listeners and probers emit them.
type Observation struct {
	Source     string
	Tier       Tier
	ObservedAt time.Time
	Interface  string
	// MAC is empty when the source does not know it; the device is then matched
	// by address.
	MAC       string
	Addresses []string // IPv4 and IPv6, without a prefix length
	// Reach is empty when the observation says nothing about presence, such as
	// a lookup or local hardware.
	Reach Reach
	// ThisMachine observations all belong to one device, whichever MAC or
	// interface they name.
	ThisMachine bool
	Gateway     bool
	// Facts carry names, hostnames, models and banners. Set Source, Level and
	// ObservedAt on each.
	Facts       []Fact
	Services    []Service
	Peripherals []Peripheral // only with ThisMachine
	Evidence    *Evidence
}

// ProbeHost is one address to probe.
type ProbeHost struct {
	Address   netip.Addr
	MAC       string // empty when unknown
	Interface string
}

// ProbeTargets is what a Prober may send to. Every address is on an approved,
// private, directly connected subnet, and a Prober contacts nothing outside
// Subnets.
type ProbeTargets struct {
	Subnets []Subnet // each with its interface and gateway
	Hosts   []ProbeHost
}
