package collector

import (
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	commandTimeout = 30 * time.Second
	// bluetoothctl waits for as long as the Bluetooth service does not answer.
	bluetoothTimeout = 5 * time.Second
	browseTimeout    = 15 * time.Second

	toolIP        = "ip"
	toolNMCLI     = "nmcli"
	toolUSB       = "lsusb"
	toolBluetooth = "bluetoothctl"

	argDetails = "-details"
	argShow    = "show"
	argRoute   = "route"
	argDevices = "devices"
	argDevice  = "device"

	captureConnectedRoutes = "ipv4-connected-routes"
	captureNeighboursAfter = "ip-neighbors-after"
)

// collector names one collector. Its name is that of its state and of its raw
// capture without the extension.
type collector struct {
	name  string
	label string
	// tiers are the tiers that need it. Its state is filed under the first.
	tiers []model.Tier
}

// capture is a collector that runs one command.
type capture struct {
	collector
	command []string
	timeout time.Duration
	// unit is the systemd service without which the tool has nothing to tell.
	unit string
}

var (
	sweepOnly     = []model.Tier{model.TierSweep}
	inventoryOnly = []model.Tier{model.TierInventory}
	// Both tiers need to know which interface and addresses this machine has.
	bothTiers = []model.Tier{model.TierSweep, model.TierInventory}
)

// localCaptures describe this machine and send nothing.
var localCaptures = []capture{
	{collector{"ip-addresses", "Interfaces and addresses", bothTiers}, []string{toolIP, argDetails, "address", argShow}, commandTimeout, ""},
	{collector{"ip-links", "Interface counters", inventoryOnly}, []string{toolIP, argDetails, "-s", "link", argShow}, commandTimeout, ""},
	{collector{"ipv4-routes", "IPv4 routes", bothTiers}, []string{toolIP, "-4", argRoute, argShow}, commandTimeout, ""},
	{collector{"ipv6-routes", "IPv6 routes", inventoryOnly}, []string{toolIP, "-6", argRoute, argShow}, commandTimeout, ""},
	{collector{captureConnectedRoutes, "Connected subnets", sweepOnly}, []string{toolIP, "-4", argRoute, argShow, "proto", "kernel", "scope", "link"}, commandTimeout, ""},
	{collector{"ip-neighbors-before", "Neighbours before the probes", sweepOnly}, []string{toolIP, "neigh", argShow}, commandTimeout, ""},
	{collector{"nmcli-status", "NetworkManager", inventoryOnly}, []string{toolNMCLI, "-f", "DEVICE,TYPE,STATE,CONNECTION", argDevice, "status"}, commandTimeout, unitNetworkManager},
	{collector{"nmcli-device-details", "NetworkManager devices", inventoryOnly}, []string{toolNMCLI, argDevice, argShow}, commandTimeout, unitNetworkManager},
	{collector{"networkctl-status", nameNetworkd, inventoryOnly}, []string{"networkctl", "status", "--no-pager"}, commandTimeout, unitNetworkd},
	{collector{"local-sockets", "Listening sockets", inventoryOnly}, []string{"ss", "-tulpen"}, commandTimeout, ""},
	{collector{"usb-devices", "USB devices", inventoryOnly}, []string{toolUSB}, commandTimeout, ""},
	{collector{"usb-tree", "USB topology", inventoryOnly}, []string{toolUSB, "-t"}, commandTimeout, ""},
	{collector{"pci-devices", "PCI devices", inventoryOnly}, []string{"lspci", "-nn"}, commandTimeout, ""},
	{collector{"bluetooth-controller", "Bluetooth controller", inventoryOnly}, []string{toolBluetooth, argShow}, bluetoothTimeout, ""},
	{collector{"bluetooth-paired", "Paired Bluetooth devices", inventoryOnly}, []string{toolBluetooth, argDevices, "Paired"}, bluetoothTimeout, ""},
	{collector{"bluetooth-connected", "Connected Bluetooth devices", inventoryOnly}, []string{toolBluetooth, argDevices, "Connected"}, bluetoothTimeout, ""},
}

var (
	// serviceBrowse asks for every service type, resolved, until the list is
	// about complete, with the types as they are on the network. avahi queries
	// on every interface it uses, not only on the approved subnets.
	serviceBrowse = capture{
		collector{"mdns-services", "mDNS services", inventoryOnly}, []string{"avahi-browse", "-artk"}, browseTimeout, "",
	}
	// neighboursAfter runs once the probes have filled the neighbour table.
	neighboursAfter = capture{
		collector{captureNeighboursAfter, "Known neighbours", bothTiers}, []string{toolIP, "neigh", argShow}, commandTimeout, "",
	}
	hostProbes  = collector{model.SourceNmap, "Host probes", sweepOnly}
	nameLookups = collector{"mdns-address-names", "mDNS name lookups", inventoryOnly}
)

// inAny reports whether one of the tiers needs the collector.
func (c collector) inAny(tiers []model.Tier) bool {
	return slices.ContainsFunc(tiers, func(tier model.Tier) bool { return slices.Contains(c.tiers, tier) })
}
