package parse

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

const (
	metadataCollected = "Collected"
	metadataHostname  = "Hostname"
	metadataKernel    = "Kernel"

	// listSeparator joins the values of a fact that holds several.
	listSeparator = " · "
)

var (
	interfaceStartPattern = regexp.MustCompile(`^\d+:\s+([^:@]+)`)
	macPattern            = regexp.MustCompile(`^\s*link/ether\s+([0-9a-fA-F:]{17})`)
	inetPattern           = regexp.MustCompile(`^\s*inet6?\s+(\S+)`)
	dnsPattern            = regexp.MustCompile(`IP4\.DNS\[\d+\]:\s*(\S+)`)
)

// metadata reads the "Key: value" lines that the collector writes about a run.
func metadata(text string) map[string]string {
	result := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		if key, value, found := strings.Cut(line, ":"); found {
			result[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return result
}

// Host describes this machine from the metadata of a run and `ip -4 route show`.
// Its interface is the one that the first default route uses.
func Host(metadataText, routes string) model.Host {
	values := metadata(metadataText)
	host := model.Host{Hostname: values[metadataHostname], Kernel: values[metadataKernel]}
	if defaults := defaultRoutes(routes); len(defaults) > 0 {
		host.Interface = valueAfter(defaults[0], "dev")
	}
	return host
}

// defaultRoutes returns the words of each default route.
func defaultRoutes(text string) [][]string {
	var result [][]string
	for _, line := range strings.Split(text, "\n") {
		if fields := strings.Fields(line); len(fields) > 0 && fields[0] == "default" {
			result = append(result, fields)
		}
	}
	return result
}

// Gateways reads the default routes of `ip -4 route show`. A route says nothing
// about presence.
func Gateways(text string, c Capture) []model.Observation {
	var result []model.Observation
	for _, fields := range defaultRoutes(text) {
		address, err := netip.ParseAddr(valueAfter(fields, "via"))
		if err != nil {
			continue
		}
		seen := c.observation(model.SourceIP)
		seen.Interface = valueAfter(fields, "dev")
		seen.Addresses = []string{address.String()}
		seen.Gateway = true
		seen.Evidence = c.evidence(model.SourceIP, strings.Join(fields, " "))
		result = append(result, seen)
	}
	return result
}

// Hostname is what this machine calls itself.
func Hostname(host model.Host, c Capture) []model.Observation {
	if host.Hostname == "" {
		return nil
	}
	seen := c.local(model.SourceMetadata)
	seen.Facts = c.stated(model.FieldHostname, model.SourceMetadata, host.Hostname, "hostname of this machine")
	return []model.Observation{seen}
}

// Interfaces reads `ip address show`, giving one observation for each interface
// with every address it has. Only the primary interface names a vendor, as the
// facts of all of them belong to one device.
func Interfaces(text, primary string, c Capture) []model.Observation {
	var result []model.Observation
	for _, line := range strings.Split(text, "\n") {
		if start := interfaceStartPattern.FindStringSubmatch(line); start != nil {
			seen := c.local(model.SourceIP)
			seen.Interface = start[1]
			seen.Reach = model.ReachAnswered
			seen.Evidence = c.evidence(model.SourceIP, line)
			result = append(result, seen)
			continue
		}
		if len(result) > 0 {
			readInterface(&result[len(result)-1], line, primary, c)
		}
	}
	return result
}

// readInterface takes one of the indented lines about an interface.
func readInterface(seen *model.Observation, line, primary string, c Capture) {
	if match := macPattern.FindStringSubmatch(line); match != nil {
		seen.MAC = strings.ToLower(match[1])
		if seen.Interface == primary {
			seen.Facts = c.vendorFacts(seen.MAC)
		}
	} else if match := inetPattern.FindStringSubmatch(line); match != nil {
		address, _, _ := strings.Cut(match[1], "/")
		seen.Addresses = append(seen.Addresses, address)
	} else {
		return
	}
	seen.Evidence.Text += "\n" + line
}

// NameServers reads the DNS servers from `nmcli device show`.
func NameServers(text string, c Capture) []model.Observation {
	var servers []string
	for _, match := range dnsPattern.FindAllStringSubmatch(text, -1) {
		servers = append(servers, match[1])
	}
	if len(servers) == 0 {
		return nil
	}
	slices.Sort(servers)
	seen := c.local(model.SourceIP)
	seen.Facts = c.stated(model.FieldDNS, model.SourceIP,
		strings.Join(slices.Compact(servers), listSeparator), "NetworkManager")
	return []model.Observation{seen}
}
