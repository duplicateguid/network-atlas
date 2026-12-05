package generator

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/schema"
)

func networkNodes(run, primaryIP, hostname string) ([]schema.Node, schema.Node) {
	nmap := map[string]nmapHost{}
	nmapFiles, _ := filepath.Glob(filepath.Join(run, "nmap-*.txt"))
	for _, path := range nmapFiles {
		for address, host := range parseNmap(read(run, filepath.Base(path))) {
			nmap[address] = host
		}
	}
	neighbors := parseNeighbors(read(run, "ip-neighbors-after.txt"))
	mdns := parseMDNS(read(run, "mdns-services.txt"))
	names := resolvedNames(read(run, "mdns-address-names.txt"))
	ipv4Neighbors := map[string]neighbor{}
	for _, entries := range neighbors {
		for _, entry := range entries {
			if strings.Count(entry.address, ".") == 3 {
				ipv4Neighbors[entry.address] = entry
			}
		}
	}
	addressSet := map[string]struct{}{}
	for address := range nmap {
		addressSet[address] = struct{}{}
	}
	for address := range ipv4Neighbors {
		addressSet[address] = struct{}{}
	}
	for _, record := range mdns {
		if strings.Count(record.address, ".") == 3 {
			addressSet[record.address] = struct{}{}
		}
	}
	addresses := sortedIPv4(addressSet)
	interfaces := parseInterfaces(read(run, "ip-addresses.txt"))
	interfaceName := ""
	for _, name := range interfaces.order {
		for _, ip := range interfaces.values[name].ipv4 {
			if strings.Split(ip, "/")[0] == primaryIP {
				interfaceName = name
				break
			}
		}
		if interfaceName != "" {
			break
		}
	}
	iface := &interfaceData{}
	if found := interfaces.values[interfaceName]; found != nil {
		iface = found
	}
	hostFacts := map[string]string{"Source": "metadata · ip · NetworkManager"}
	if primaryIP != "" {
		hostFacts["IPv4"] = primaryIP
		for _, ip := range iface.ipv4 {
			if strings.HasPrefix(ip, primaryIP) {
				hostFacts["IPv4"] = ip
				break
			}
		}
	}
	if interfaceName != "" {
		hostFacts["Interface"] = interfaceName
	}
	if iface.mac != "" {
		hostFacts["MAC"] = iface.mac
		if vendor := macVendor(iface.mac); vendor != "" {
			hostFacts["MAC vendor"] = vendor
		}
	}
	gateway := ""
	if match := defaultRoutePattern.FindStringSubmatch(read(run, "ipv4-routes.txt")); len(match) > 2 {
		gateway = match[1]
		hostFacts["Gateway"] = gateway
	}
	var dns []string
	for _, match := range dnsPattern.FindAllStringSubmatch(read(run, "nmcli-device-details.txt"), -1) {
		dns = append(dns, match[1])
	}
	dns = uniqueSorted(dns)
	if len(dns) > 0 {
		hostFacts["DNS"] = strings.Join(dns, " · ")
	}
	address := primaryIP
	if address == "" {
		address = "Local host"
	}
	description := strings.TrimSpace("The observation point for this snapshot. " + parseMetadata(read(run, "metadata.txt"))["Kernel"])
	host := baseNode("host", "network", "host", hostname, "This machine", "online", "This host", address,
		description, hostFacts, []schema.Evidence{evidence("metadata", "metadata.txt"), evidence("ip", "ip-addresses.txt")})
	host.Addresses = schema.Addresses{IPv4: []string{}, IPv6: []string{}, MAC: []string{}}
	for _, ip := range iface.ipv4 {
		host.Addresses.IPv4 = append(host.Addresses.IPv4, strings.Split(ip, "/")[0])
	}
	for _, ip := range iface.ipv6 {
		host.Addresses.IPv6 = append(host.Addresses.IPv6, strings.Split(ip, "/")[0])
	}
	if iface.mac != "" {
		host.Addresses.MAC = []string{iface.mac}
	}
	var hostRecords []mdnsRecord
	for _, record := range mdns {
		if strings.EqualFold(strings.TrimSuffix(record.hostname, ".local"), hostname) {
			hostRecords = append(hostRecords, record)
		}
	}
	host.Services = mdnsServices(hostRecords)
	result := []schema.Node{host}

	for _, address := range addresses {
		if address == host.Address || address == primaryIP {
			continue
		}
		adjacent := ipv4Neighbors[address]
		mac := adjacent.mac
		records := recordsFor(mdns, address)
		friendly, model := networkModel(records)
		mdnsHostname := ""
		for _, record := range records {
			if record.hostname != "" {
				mdnsHostname = record.hostname
				break
			}
		}
		nmapHost := nmap[address]
		hostnameValue := firstNonEmpty(mdnsHostname, names[address], nmapHost.hostname)
		simpleHostname := strings.TrimSuffix(hostnameValue, ".local")
		title := firstNonEmpty(friendly, simpleHostname, address)
		for _, record := range records {
			if strings.Contains(record.name, "LG webOS TV") {
				title = record.name
				break
			}
		}
		vendor := macVendor(mac)
		isEero := strings.Contains(strings.ToLower(title), "eero") || vendor == "eero"
		if address == gateway && !strings.HasPrefix(title, "eero") {
			title = "Gateway " + address
		}
		kind := "unknown"
		switch {
		case model == "Google Nest Hub":
			kind = "display"
		case model == "Google Nest Mini":
			kind = "speaker"
		case containsAny(strings.ToLower(title+model), "webos", "oled", " tv"):
			kind = "tv"
		case isEero || address == gateway:
			kind = "router"
		case strings.Contains(strings.ToLower(title+vendor), "canon"):
			kind = "peripheral"
		}
		subtitle := model
		if subtitle == "" && address == gateway && isEero {
			subtitle = "Default gateway · eero"
		}
		subtitle = firstNonEmpty(subtitle, vendor, "Unidentified network device")
		status, statusLabel := "cached", "Cache only"
		_, responding := nmap[address]
		if responding {
			status, statusLabel = "online", "Responding"
		} else if len(records) > 0 || adjacent.state == "REACHABLE" {
			status, statusLabel = "advertised", "Advertised"
		}
		nmapSource, neighborSource, mdnsSource := "", "", ""
		if responding {
			nmapSource = "Nmap"
		}
		if adjacent != (neighbor{}) {
			neighborSource = "neighbor"
		}
		if len(records) > 0 {
			mdnsSource = "mDNS"
		}
		source := joinNonEmpty(nmapSource, neighborSource, mdnsSource)
		if source == "" {
			source = "neighbor"
		}
		facts := map[string]string{"IPv4": address, "Source": source}
		if hostnameValue != "" {
			facts["Hostname"] = hostnameValue
		}
		if mac != "" {
			facts["MAC"] = mac
		}
		if vendor != "" {
			facts["MAC vendor"] = vendor
		}
		if model != "" {
			facts["Model"] = model
		}
		if nmapHost.latency != "" {
			facts["Host latency"] = nmapHost.latency
		}
		if adjacent.state != "" && !responding {
			facts["Neighbor state"] = adjacent.state
		}
		var sources []schema.Evidence
		if responding {
			for _, path := range nmapFiles {
				if _, found := parseNmap(read(run, filepath.Base(path)))[address]; found {
					sources = append(sources, evidence("nmap", filepath.Base(path)))
					break
				}
			}
		}
		if adjacent != (neighbor{}) {
			sources = append(sources, evidence("ip", "ip-neighbors-after.txt"))
		}
		if len(records) > 0 {
			sources = append(sources, evidence("mdns", "mdns-services.txt"))
		}
		if len(sources) == 0 {
			sources = []schema.Evidence{evidence("ip", "ip-neighbors-after.txt")}
		}
		node := baseNode("net-"+strings.ReplaceAll(address, ".", "-"), "network", kind, title, subtitle,
			status, statusLabel, address, fmt.Sprintf("%s observed on the local network. Discovery status: %s.", title, strings.ToLower(statusLabel)),
			facts, sources)
		var ipv6 []string
		if mac != "" {
			for _, entries := range neighbors {
				for _, entry := range entries {
					if entry.mac == mac && strings.Contains(entry.address, ":") {
						ipv6 = append(ipv6, entry.address)
					}
				}
			}
		}
		for _, record := range records {
			if strings.Contains(record.address, ":") {
				ipv6 = append(ipv6, record.address)
			}
		}
		node.Addresses = schema.Addresses{IPv4: []string{address}, IPv6: uniqueSorted(ipv6), MAC: []string{}}
		if mac != "" {
			node.Addresses.MAC = []string{mac}
		}
		node.Services = mdnsServices(records)
		if friendly != "" {
			node.GraphLabel = graphLabel(friendly)
		}
		result = append(result, node)
	}
	return result, host
}

func mdnsServices(records []mdnsRecord) []schema.Service {
	services := []schema.Service{}
	indices := map[string]int{}
	for _, record := range records {
		protocol := "tcp"
		if strings.HasSuffix(record.recordType, "._udp") {
			protocol = "udp"
		}
		name := record.recordType
		label := serviceNames[name]
		if label == "" {
			label = record.name
		}
		if record.port != nil {
			label = fmt.Sprintf("%s · %s %d", label, strings.ToUpper(protocol), *record.port)
		}
		port := -1
		if record.port != nil {
			port = *record.port
		}
		key := fmt.Sprintf("%s/%d/%s", name, port, protocol)
		service := advertisedService(name, label, record.port, protocol, "mdns")
		if index, exists := indices[key]; exists {
			services[index] = service
			continue
		}
		indices[key] = len(services)
		services = append(services, service)
	}
	return services
}

var usbPattern = regexp.MustCompile(`Bus (\d+) Device (\d+): ID ([0-9a-fA-F]{4}:[0-9a-fA-F]{4}) (.+)`)

func usbNodes(run string) []schema.Node {
	result := []schema.Node{}
	for _, line := range strings.Split(read(run, "usb-devices.txt"), "\n") {
		match := usbPattern.FindStringSubmatch(line)
		if len(match) != 5 || strings.Contains(strings.ToLower(match[4]), "root hub") {
			continue
		}
		bus, device, usbID, name := match[1], match[2], match[3], match[4]
		lowered := strings.ToLower(name)
		kind := "usb"
		switch {
		case containsAny(lowered, "c920", "webcam"):
			kind = "camera"
		case strings.Contains(lowered, "keychron"):
			kind = "keyboard"
		case containsAny(lowered, "arctis", "audio", "headset"):
			kind = "audio"
		}
		result = append(result, baseNode("usb-"+bus+"-"+device, "usb", kind, name,
			"USB device · "+usbID, "connected", "Connected", "Bus "+bus+" · Dev "+device,
			name+" reported by lsusb.", map[string]string{
				"USB ID": usbID, "Location": "Bus " + bus + " · device " + device, "Source": "lsusb",
			}, []schema.Evidence{evidence("usb", "usb-devices.txt")}))
	}
	return result
}

var pciPattern = regexp.MustCompile(`^([0-9a-fA-F:.]+)\s+([^:]+):\s+(.+)`)

func pciNodes(run string) []schema.Node {
	result := []schema.Node{}
	relevant := []string{"ethernet controller", "non-volatile memory", "vga compatible", "audio device", "usb controller", "sata controller"}
	for _, line := range strings.Split(read(run, "pci-devices.txt"), "\n") {
		match := pciPattern.FindStringSubmatch(line)
		if len(match) != 4 || !containsAny(strings.ToLower(match[2]), relevant...) {
			continue
		}
		location, deviceClass, name := match[1], match[2], match[3]
		kind := "chip"
		if strings.Contains(strings.ToLower(deviceClass), "audio") {
			kind = "audio"
		}
		id := "pci-" + strings.NewReplacer(":", "-", ".", "-").Replace(location)
		result = append(result, baseNode(id, "internal", kind, name, strings.TrimSpace(deviceClass),
			"connected", "Present", "PCI "+location, name+" reported by lspci.", map[string]string{
				"Function": location, "Class": strings.TrimSpace(deviceClass), "Source": "lspci",
			}, []schema.Evidence{evidence("pci", "pci-devices.txt")}))
	}
	return result
}

var (
	socketPortPattern = regexp.MustCompile(`:(\d+)$`)
	processPattern    = regexp.MustCompile(`users:\(\("([^"]+)"`)
)

type socketGroup struct {
	definition serviceDefinition
	sockets    []string
	protocols  map[string]struct{}
	ports      map[int]struct{}
	processes  map[string]struct{}
}

func socketNodes(run string) []schema.Node {
	groups := map[string]*socketGroup{}
	var order []string
	for _, line := range strings.Split(read(run, "local-sockets.txt"), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 5 || (parts[0] != "tcp" && parts[0] != "udp") {
			continue
		}
		protocol, local := parts[0], parts[4]
		portMatch := socketPortPattern.FindStringSubmatch(local)
		if len(portMatch) != 2 {
			continue
		}
		port, _ := strconv.Atoi(portMatch[1])
		processName := ""
		if process := processPattern.FindStringSubmatch(line); len(process) == 2 {
			processName = process[1]
		}
		definition, found := socketServices[port]
		if !found {
			definition, found = processServices[processName]
		}
		if !found {
			continue
		}
		group := groups[definition.identifier]
		if group == nil {
			group = &socketGroup{definition: definition, protocols: map[string]struct{}{}, ports: map[int]struct{}{}, processes: map[string]struct{}{}}
			groups[definition.identifier] = group
			order = append(order, definition.identifier)
		}
		group.sockets = append(group.sockets, local)
		group.protocols[protocol] = struct{}{}
		group.ports[port] = struct{}{}
		if processName != "" {
			group.processes[processName] = struct{}{}
		}
	}
	result := []schema.Node{}
	for _, identifier := range order {
		group := groups[identifier]
		loopback := true
		for _, socket := range group.sockets {
			if !strings.HasPrefix(socket, "127.") && !strings.HasPrefix(socket, "[::1]") && !strings.HasPrefix(socket, "::1:") {
				loopback = false
			}
		}
		scope := "Network-facing"
		if loopback {
			scope = "Loopback only"
		}
		protocols := sortedStringSet(group.protocols)
		for index := range protocols {
			protocols[index] = strings.ToUpper(protocols[index])
		}
		ports := make([]string, 0, len(group.ports))
		for port := range group.ports {
			ports = append(ports, strconv.Itoa(port))
		}
		sort.Strings(ports)
		processes := sortedStringSet(group.processes)
		facts := map[string]string{
			"Sockets": strings.Join(uniqueSorted(group.sockets), " · "), "Exposure": scope, "Source": "ss",
		}
		if len(processes) > 0 {
			facts["Processes"] = strings.Join(processes, " · ")
		}
		address := strings.Join(protocols, " / ") + " " + strings.Join(ports, " / ")
		result = append(result, baseNode("svc-"+identifier, "service", "service", group.definition.title,
			group.definition.subtitle+" · "+strings.ToLower(scope), "listening", scope, address,
			group.definition.title+" listening sockets reported by ss.", facts,
			[]schema.Evidence{evidence("sockets", "local-sockets.txt")}))
	}
	return result
}

func sortedStringSet(set map[string]struct{}) []string {
	result := make([]string, 0, len(set))
	for value := range set {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func containsAny(value string, candidates ...string) bool {
	for _, candidate := range candidates {
		if strings.Contains(value, candidate) {
			return true
		}
	}
	return false
}
