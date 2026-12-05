package generator

import (
	"net/netip"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	interfaceStartPattern = regexp.MustCompile(`^\d+:\s+([^:@]+)`)
	macPattern            = regexp.MustCompile(`link/ether\s+([0-9a-f:]{17})`)
	inetPattern           = regexp.MustCompile(`^\s*inet\s+(\S+)`)
	inet6Pattern          = regexp.MustCompile(`^\s*inet6\s+(\S+)`)
	nmapReportPattern     = regexp.MustCompile(`Nmap scan report for (.+)`)
	ipv4Pattern           = regexp.MustCompile(`(?:\d{1,3}\.){3}\d{1,3}`)
	latencyPattern        = regexp.MustCompile(`Host is up \(([0-9.]+)s latency\)`)
	neighborAddrPattern   = regexp.MustCompile(`^[0-9a-fA-F:.]+$`)
	mdnsStartPattern      = regexp.MustCompile(`^=\s+\S+\s+IPv([46])\s+(.+?)\s+(\S+)\s+local\s*$`)
	hostnamePattern       = regexp.MustCompile(`hostname = \[(.*)\]`)
	addressPattern        = regexp.MustCompile(`address = \[(.*)\]`)
	portPattern           = regexp.MustCompile(`port = \[(\d+)\]`)
	txtPattern            = regexp.MustCompile(`txt = \[(.*)\]`)
	resolvedNamePattern   = regexp.MustCompile(`^((?:\d{1,3}\.){3}\d{1,3})\s+(\S+)`)
	defaultRoutePattern   = regexp.MustCompile(`(?m)^default via (\S+) dev (\S+).*`)
	dnsPattern            = regexp.MustCompile(`IP4\.DNS\[\d+\]:\s*(\S+)`)
	primaryIPPattern      = regexp.MustCompile(`(?m)^default .* src ((?:\d{1,3}\.){3}\d{1,3})`)
)

type interfaceData struct {
	ipv4 []string
	ipv6 []string
	mac  string
}

type interfaceInventory struct {
	values map[string]*interfaceData
	order  []string
}

func parseMetadata(text string) map[string]string {
	result := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		key, value, found := strings.Cut(line, ":")
		if found {
			result[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return result
}

func parseInterfaces(text string) interfaceInventory {
	result := interfaceInventory{values: map[string]*interfaceData{}}
	var current *interfaceData
	for _, line := range strings.Split(text, "\n") {
		if match := interfaceStartPattern.FindStringSubmatch(line); len(match) > 1 {
			name := match[1]
			current = &interfaceData{}
			result.values[name] = current
			result.order = append(result.order, name)
			continue
		}
		if current == nil {
			continue
		}
		if match := macPattern.FindStringSubmatch(line); len(match) > 1 {
			current.mac = match[1]
		}
		if match := inetPattern.FindStringSubmatch(line); len(match) > 1 {
			current.ipv4 = append(current.ipv4, match[1])
		}
		if match := inet6Pattern.FindStringSubmatch(line); len(match) > 1 {
			current.ipv6 = append(current.ipv6, match[1])
		}
	}
	return result
}

type nmapHost struct {
	hostname string
	latency  string
}

func parseNmap(text string) map[string]nmapHost {
	hosts := map[string]nmapHost{}
	current := ""
	for _, line := range strings.Split(text, "\n") {
		if report := nmapReportPattern.FindStringSubmatch(line); len(report) > 1 {
			addresses := ipv4Pattern.FindAllString(report[1], -1)
			if len(addresses) > 0 {
				current = addresses[len(addresses)-1]
				hostname := ""
				if report[1] != current {
					hostname = strings.Split(report[1], " ("+current+")")[0]
				}
				hosts[current] = nmapHost{hostname: hostname}
			}
			continue
		}
		if latency := latencyPattern.FindStringSubmatch(line); current != "" && len(latency) > 1 {
			host := hosts[current]
			seconds, _ := strconv.ParseFloat(latency[1], 64)
			host.latency = strconv.FormatFloat(seconds*1000, 'g', 6, 64) + " ms"
			hosts[current] = host
		}
	}
	return hosts
}

type neighbor struct {
	address string
	mac     string
	state   string
}

func parseNeighbors(text string) map[string][]neighbor {
	neighbors := map[string][]neighbor{}
	for _, line := range strings.Split(text, "\n") {
		parts := strings.Fields(line)
		if len(parts) == 0 || !neighborAddrPattern.MatchString(parts[0]) {
			continue
		}
		entry := neighbor{address: parts[0], state: parts[len(parts)-1]}
		for index, part := range parts {
			if part == "lladdr" && index+1 < len(parts) {
				entry.mac = strings.ToLower(parts[index+1])
			}
		}
		key := entry.mac
		if key == "" {
			key = entry.address
		}
		neighbors[key] = append(neighbors[key], entry)
	}
	return neighbors
}

type mdnsRecord struct {
	family     string
	name       string
	recordType string
	hostname   string
	address    string
	port       *int
	txt        string
}

func parseMDNS(text string) []mdnsRecord {
	var records []mdnsRecord
	var current *mdnsRecord
	for _, line := range strings.Split(text, "\n") {
		if start := mdnsStartPattern.FindStringSubmatch(line); len(start) > 3 {
			records = append(records, mdnsRecord{family: start[1], name: strings.TrimSpace(start[2]), recordType: start[3]})
			current = &records[len(records)-1]
			continue
		}
		if current == nil {
			continue
		}
		if value := hostnamePattern.FindStringSubmatch(line); len(value) > 1 {
			current.hostname = value[1]
		}
		if value := addressPattern.FindStringSubmatch(line); len(value) > 1 {
			current.address = value[1]
		}
		if value := portPattern.FindStringSubmatch(line); len(value) > 1 {
			port, _ := strconv.Atoi(value[1])
			current.port = &port
		}
		if value := txtPattern.FindStringSubmatch(line); len(value) > 1 {
			current.txt = value[1]
		}
	}
	return records
}

func txtValue(record mdnsRecord, key string) string {
	pattern := regexp.MustCompile(`(?:^|"|\s)` + regexp.QuoteMeta(key) + `=([^"\]]+)`)
	match := pattern.FindStringSubmatch(record.txt)
	if len(match) > 1 {
		return strings.TrimSpace(match[1])
	}
	return ""
}

func resolvedNames(text string) map[string]string {
	result := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		if match := resolvedNamePattern.FindStringSubmatch(line); len(match) > 2 {
			result[match[1]] = match[2]
		}
	}
	return result
}

func macVendor(mac string) string {
	if mac == "" {
		return ""
	}
	prefix := strings.ToUpper(strings.ReplaceAll(mac, ":", ""))
	if len(prefix) < 6 {
		return ""
	}
	prefix = prefix[:6]
	data, err := os.ReadFile("/usr/share/nmap/nmap-mac-prefixes")
	if err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, prefix+" ") {
				return strings.TrimSpace(line[len(prefix)+1:])
			}
		}
	}
	first, err := strconv.ParseUint(prefix[:2], 16, 8)
	if err == nil && first&2 != 0 {
		return "Locally administered address"
	}
	return ""
}

func recordsFor(records []mdnsRecord, address string) []mdnsRecord {
	var result []mdnsRecord
	for _, record := range records {
		if record.address == address {
			result = append(result, record)
		}
	}
	return result
}

func networkModel(records []mdnsRecord) (string, string) {
	for _, record := range records {
		model := firstNonEmpty(txtValue(record, "md"), txtValue(record, "model"), txtValue(record, "mn"))
		friendly := txtValue(record, "fn")
		if model != "" || friendly != "" {
			return friendly, model
		}
	}
	return "", ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func sortedIPv4(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool {
		left, leftErr := netip.ParseAddr(result[i])
		right, rightErr := netip.ParseAddr(result[j])
		if leftErr == nil && rightErr == nil {
			return left.Compare(right) < 0
		}
		return result[i] < result[j]
	})
	return result
}

func uniqueSorted(values []string) []string {
	set := map[string]struct{}{}
	for _, value := range values {
		set[value] = struct{}{}
	}
	result := make([]string, 0, len(set))
	for value := range set {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func joinNonEmpty(values ...string) string {
	var present []string
	for _, value := range values {
		if value != "" {
			present = append(present, value)
		}
	}
	return strings.Join(present, " · ")
}

func intPointer(value int) *int { return &value }
