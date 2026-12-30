package export

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/schema"
)

const (
	categoryNetwork = "network"
	hostID          = "host"
	networkIDPrefix = "net-"
	graphLabelRunes = 20
	listSeparator   = " · "

	statusOnline     = "online"
	statusAdvertised = "advertised"
	statusCached     = "cached"

	factIPv4   = "IPv4"
	factSource = "Source"
	factMAC    = "MAC"
	factModel  = "Model"
)

// ids hands out node identifiers that match the schema and do not repeat.
type ids map[string]bool

func (used ids) take(value string) string {
	cleaned := strings.TrimLeft(strings.Map(identifierRune, strings.ToLower(value)), ".-")
	cleaned = cmp.Or(cleaned, "node")
	unique := cleaned
	for suffix := 2; used[unique]; suffix++ {
		unique = cleaned + "-" + strconv.Itoa(suffix)
	}
	used[unique] = true
	return unique
}

func identifierRune(r rune) rune {
	if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' {
		return r
	}
	return '-'
}

// buildNodes lists this machine first, then the other devices by address, then
// its hardware and its listening services.
func buildNodes(ctx context.Context, source Source, host model.Host, devices []model.Device) ([]schema.Node, error) {
	devices = slices.Clone(devices)
	slices.SortStableFunc(devices, compareDevices)
	gateway := gatewayAddress(devices)
	used := ids{}
	var network, local []schema.Node
	for _, device := range devices {
		evidence, err := evidenceOf(ctx, source, device.ID)
		if err != nil {
			return nil, err
		}
		var node schema.Node
		if device.ThisMachine {
			node = hostNode(used.take(hostID), host, device, gateway)
			local = append(local, localNodes(used, device, evidence)...)
		} else {
			node = networkNode(used.take(networkIDPrefix+device.ID), device)
		}
		node.Evidence = evidence
		network = append(network, node)
	}
	return append(network, local...), nil
}

// compareDevices puts this machine first and then orders by address.
func compareDevices(a, b model.Device) int {
	if a.ThisMachine != b.ThisMachine {
		if a.ThisMachine {
			return -1
		}
		return 1
	}
	return cmp.Or(parseAddress(primaryAddress(a)).Compare(parseAddress(primaryAddress(b))), strings.Compare(a.ID, b.ID))
}

// parseAddress gives the zero Addr, which sorts first, for what is not one.
func parseAddress(text string) netip.Addr {
	address, _ := netip.ParseAddr(text)
	return address
}

// addressesOf returns the current addresses of a device, or all that it has
// held when none is current.
func addressesOf(device model.Device) []model.Address {
	current := slices.DeleteFunc(slices.Clone(device.Addresses), func(address model.Address) bool { return !address.Current })
	if len(current) > 0 {
		return current
	}
	return device.Addresses
}

// primaryAddress is the first IPv4 address of a device, else its first.
func primaryAddress(device model.Device) string {
	addresses := addressesOf(device)
	if len(addresses) == 0 {
		return ""
	}
	index := slices.IndexFunc(addresses, func(address model.Address) bool { return address.Family == model.FamilyIPv4 })
	return addresses[max(index, 0)].IP
}

func gatewayAddress(devices []model.Device) string {
	index := slices.IndexFunc(devices, func(device model.Device) bool { return device.Gateway })
	if index < 0 {
		return ""
	}
	return primaryAddress(devices[index])
}

func graphLabel(title string) string {
	runes := []rune(title)
	if len(runes) <= graphLabelRunes {
		return title
	}
	return strings.TrimRight(string(runes[:graphLabelRunes-1]), " \t\n\r") + "…"
}

// newNode fills the fields that every node has.
func newNode(id, category, kind, title string) schema.Node {
	return schema.Node{
		ID: id, Category: category, Kind: kind, Title: title, GraphLabel: graphLabel(title),
		Facts: map[string]string{}, Services: []schema.Service{}, Evidence: []schema.Evidence{},
		Addresses: schema.Addresses{IPv4: []string{}, IPv6: []string{}, MAC: []string{}},
	}
}

// setFact records a fact that has a value.
func setFact(node *schema.Node, name, value string) {
	if value != "" {
		node.Facts[name] = value
	}
}

// observed returns the latest value of a field that was not suggested.
func observed(device model.Device, field model.Field) string {
	var latest model.Fact
	for _, fact := range device.Facts {
		if fact.Field == field && fact.Level != model.LevelSuggested && !fact.ObservedAt.Before(latest.ObservedAt) {
			latest = fact
		}
	}
	return latest.Value
}

// deviceNode is what this machine and the other devices have in common.
func deviceNode(id, kind, title string, device model.Device) schema.Node {
	node := newNode(id, categoryNetwork, kind, title)
	node.Address = primaryAddress(device)
	for _, address := range addressesOf(device) {
		if address.Family == model.FamilyIPv6 {
			node.Addresses.IPv6 = append(node.Addresses.IPv6, address.IP)
		} else {
			node.Addresses.IPv4 = append(node.Addresses.IPv4, address.IP)
		}
	}
	if device.MAC != "" {
		node.Addresses.MAC = []string{device.MAC}
	}
	if len(node.Addresses.IPv4) > 0 {
		setFact(&node, factIPv4, node.Addresses.IPv4[0])
	}
	setFact(&node, factMAC, device.MAC)
	setFact(&node, "MAC vendor", device.Vendor)
	setFact(&node, "Hostname", device.Hostname)
	setFact(&node, factModel, device.Model)
	setFact(&node, factSource, strings.Join(device.LastSeenBy, listSeparator))
	node.Services = deviceServices(device)
	return node
}

func deviceTitle(device model.Device, fallback ...string) string {
	names := append([]string{device.Name}, fallback...)
	names = append(names, strings.TrimSuffix(device.Hostname, ".local"), primaryAddress(device), device.MAC, "Unnamed device")
	return cmp.Or(names...)
}

func hostNode(id string, host model.Host, device model.Device, gateway string) schema.Node {
	node := deviceNode(id, hostID, deviceTitle(device, host.Hostname), device)
	node.Subtitle, node.Status, node.StatusLabel = "This machine", statusOnline, "This host"
	node.Address = cmp.Or(node.Address, "Local host")
	node.Description = strings.TrimSpace("The observation point for this snapshot. " + host.Kernel)
	setFact(&node, "Interface", host.Interface)
	setFact(&node, "Gateway", gateway)
	setFact(&node, "DNS", observed(device, model.FieldDNS))
	if len(node.Services) > 0 {
		setFact(&node, "Advertised services", strconv.Itoa(len(node.Services)))
	}
	return node
}

// reachStatus says how a device stands, in the schema's words.
func reachStatus(device model.Device) (status, label string) {
	if device.State == model.StateAway {
		return unknown, "Away"
	}
	switch device.Reach {
	case model.ReachAnswered:
		return statusOnline, "Responding"
	case model.ReachAdvertised:
		return statusAdvertised, "Advertised"
	case model.ReachCached:
		return statusCached, "Cache only"
	case model.ReachLost:
		return unknown, "Lost"
	default:
		return unknown, "Unknown"
	}
}

func networkNode(id string, device model.Device) schema.Node {
	kind := cmp.Or(string(device.Type), string(model.TypeUnknown))
	node := deviceNode(id, kind, deviceTitle(device), device)
	node.Subtitle = cmp.Or(device.Model, device.Vendor, "Unidentified network device")
	node.Status, node.StatusLabel = reachStatus(device)
	node.Description = node.Title + " observed on the local network. Discovery status: " + strings.ToLower(node.StatusLabel) + "."
	setFact(&node, "Host latency", observed(device, model.FieldLatency))
	if device.Reach != model.ReachAnswered {
		setFact(&node, "Neighbor state", observed(device, model.FieldNeighbour))
	}
	return node
}
