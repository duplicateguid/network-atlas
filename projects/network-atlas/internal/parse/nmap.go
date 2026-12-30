package parse

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

const nmapHostDown = "[host down"

var (
	nmapReportPattern = regexp.MustCompile(`^Nmap scan report for (.+)`)
	ipv4Pattern       = regexp.MustCompile(`(?:\d{1,3}\.){3}\d{1,3}`)
	latencyPattern    = regexp.MustCompile(`Host is up \(([0-9.]+)s latency\)`)
)

// Nmap reads the host discovery of `nmap -sn`, giving one observation for each
// host that is up.
func Nmap(text string, c Capture) []model.Observation {
	var result []model.Observation
	var current *model.Observation
	for _, line := range strings.Split(text, "\n") {
		if report := nmapReportPattern.FindStringSubmatch(line); report != nil {
			current = nil
			if seen, ok := nmapHost(report[1], line, c); ok {
				result = append(result, seen)
				current = &result[len(result)-1]
			}
			continue
		}
		latency := latencyPattern.FindStringSubmatch(line)
		if current == nil || latency == nil {
			continue
		}
		current.Facts = append(current.Facts,
			c.stated(model.FieldLatency, model.SourceNmap, milliseconds(latency[1]), "nmap reply time")...)
		current.Evidence.Text += "\n" + line
	}
	return result
}

// nmapHost reads what a report line names: an address, or a hostname with the
// address in parentheses.
func nmapHost(target, line string, c Capture) (model.Observation, bool) {
	addresses := ipv4Pattern.FindAllString(target, -1)
	if len(addresses) == 0 || strings.Contains(target, nmapHostDown) {
		return model.Observation{}, false
	}
	address := addresses[len(addresses)-1]
	if _, err := netip.ParseAddr(address); err != nil {
		return model.Observation{}, false
	}
	hostname, named := strings.CutSuffix(strings.TrimSpace(target), " ("+address+")")
	if !named {
		hostname = ""
	}
	seen := c.observation(model.SourceNmap)
	seen.Addresses = []string{address}
	seen.Reach = model.ReachAnswered
	seen.Facts = c.stated(model.FieldHostname, model.SourceNmap, hostname, "reverse DNS lookup by nmap")
	seen.Evidence = c.evidence(model.SourceNmap, line)
	return seen, true
}

func milliseconds(seconds string) string {
	value, err := strconv.ParseFloat(seconds, 64)
	if err != nil {
		return ""
	}
	return strconv.FormatFloat(value*1000, 'g', 6, 64) + " ms"
}
