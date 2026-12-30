package parse

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"udit.ca/network-atlas/internal/model"
)

const (
	mdnsDomain = "local"
	// mdnsResolved starts a parsable line that holds an address, and
	// mdnsFields is the number of fields of such a line.
	mdnsResolved = "="
	mdnsFields   = 10

	txtDetail = "mDNS TXT record "
	txtName   = "fn"
)

var (
	mdnsStartPattern = regexp.MustCompile(`^=\s+(\S+)\s+IPv[46]\s+(.+?)\s+local\s*$`)
	// These are anchored so that a device cannot name another address in a TXT
	// record.
	hostnamePattern = regexp.MustCompile(`^\s+hostname = \[(.*)\]`)
	addressPattern  = regexp.MustCompile(`^\s+address = \[(.*)\]`)
	portPattern     = regexp.MustCompile(`^\s+port = \[(\d+)\]`)
	txtPattern      = regexp.MustCompile(`^\s+txt = \[(.*)\]`)

	resolvedNamePattern = regexp.MustCompile(`^((?:\d{1,3}\.){3}\d{1,3})\s+(\S+)`)
	escapePattern       = regexp.MustCompile(`\\(\d{3}|.)`)
	quotedPattern       = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)

	// txtModels are the TXT keys that name a model, the preferred one first.
	txtModels = []string{"md", "model", "mn"}
)

// mdnsRecord is one resolved service of `avahi-browse`.
type mdnsRecord struct {
	iface       string
	instance    string
	serviceType string
	hostname    string
	address     string
	port        int
	txt         []string
	lines       []string
}

// MDNS reads the services that `avahi-browse -artk` resolved, giving one
// observation for each.
func MDNS(text string, c Capture) []model.Observation {
	var result []model.Observation
	for _, record := range mdnsRecords(text) {
		if seen, ok := record.observation(c); ok {
			result = append(result, seen)
		}
	}
	return result
}

// MDNSLine reads one line of `avahi-browse -arpk`. It reports false for any line
// but a resolved service: a service that was found or removed has no address, so
// it cannot be told whose it is.
func MDNSLine(line string, c Capture) (model.Observation, bool) {
	line = strings.TrimRight(line, "\r\n")
	// Only the TXT records, which come last, may hold a semicolon.
	fields := strings.SplitN(line, ";", mdnsFields)
	if len(fields) != mdnsFields || fields[0] != mdnsResolved || fields[5] != mdnsDomain {
		return model.Observation{}, false
	}
	port, _ := strconv.Atoi(fields[8])
	record := mdnsRecord{
		iface: fields[1], instance: unescape(fields[3]), serviceType: serviceType(unescape(fields[4])),
		hostname: unescape(fields[6]), address: fields[7], port: port, txt: txtStrings(fields[9]), lines: []string{line},
	}
	return record.observation(c)
}

func mdnsRecords(text string) []mdnsRecord {
	var records []mdnsRecord
	for _, line := range strings.Split(text, "\n") {
		if start := mdnsStartPattern.FindStringSubmatch(line); start != nil {
			instance, kind := splitServiceType(start[2])
			records = append(records, mdnsRecord{
				iface: start[1], instance: instance, serviceType: kind, lines: []string{line},
			})
			continue
		}
		if len(records) > 0 {
			records[len(records)-1].read(line)
		}
	}
	return records
}

// read takes one of the indented lines that follow the start of a record.
func (r *mdnsRecord) read(line string) {
	if value := hostnamePattern.FindStringSubmatch(line); value != nil {
		r.hostname = value[1]
	} else if value := addressPattern.FindStringSubmatch(line); value != nil {
		r.address = value[1]
	} else if value := portPattern.FindStringSubmatch(line); value != nil {
		r.port, _ = strconv.Atoi(value[1])
	} else if value := txtPattern.FindStringSubmatch(line); value != nil {
		r.txt = txtStrings(value[1])
	} else {
		return
	}
	r.lines = append(r.lines, line)
}

func (r *mdnsRecord) observation(c Capture) (model.Observation, bool) {
	address, err := netip.ParseAddr(r.address)
	if err != nil {
		return model.Observation{}, false
	}
	seen := c.observation(model.SourceMDNS)
	seen.Interface = r.iface
	seen.Addresses = []string{address.String()}
	seen.Reach = model.ReachAdvertised
	seen.Facts = r.facts(c)
	if protocol := protocolOf(r.serviceType); protocol != "" {
		seen.Services = []model.Service{{
			Name: r.serviceType, Instance: r.instance, Protocol: protocol, Port: r.port,
			Source: model.SourceMDNS, Exposure: model.ExposureUnknown,
		}}
	}
	seen.Evidence = c.evidence(model.SourceMDNS, r.lines...)
	return seen, true
}

// facts are what the service says of its device. The services of one device may
// each give another hostname or name, so every fact names the port.
func (r *mdnsRecord) facts(c Capture) []model.Fact {
	facts := c.stated(model.FieldHostname, model.SourceMDNS, r.hostname, "mDNS service record")
	facts = append(facts, c.stated(model.FieldName, model.SourceMDNS, r.txtValue(txtName), txtDetail+txtName)...)
	for _, key := range txtModels {
		if value := r.txtValue(key); value != "" {
			facts = append(facts, c.stated(model.FieldModel, model.SourceMDNS, value, txtDetail+key)...)
			break
		}
	}
	for index := range facts {
		facts[index].Port = r.port
	}
	return facts
}

func (r *mdnsRecord) txtValue(key string) string {
	for _, entry := range r.txt {
		if value, found := strings.CutPrefix(entry, key+"="); found {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// txtStrings splits TXT records, which are quoted and escaped.
func txtStrings(text string) []string {
	var result []string
	for _, match := range quotedPattern.FindAllStringSubmatch(text, -1) {
		result = append(result, unescape(match[1]))
	}
	return result
}

// unescape undoes the escapes of avahi, a backslash before a character or the
// three decimal digits of a byte, and drops what cannot be shown.
func unescape(text string) string {
	raw := escapePattern.ReplaceAllStringFunc(text, func(escape string) string {
		if value, err := strconv.ParseUint(escape[1:], 10, 8); err == nil && len(escape) == 4 {
			return string([]byte{byte(value)})
		}
		return escape[1:]
	})
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(raw, ""))
}

// ResolvedNames reads the names that `avahi-resolve-address` found. A lookup
// says nothing about presence.
func ResolvedNames(text string, c Capture) []model.Observation {
	var result []model.Observation
	for _, line := range strings.Split(text, "\n") {
		match := resolvedNamePattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		seen := c.observation(model.SourceMDNS)
		seen.Addresses = []string{match[1]}
		seen.Facts = c.stated(model.FieldHostname, model.SourceMDNS, match[2], "mDNS reverse lookup")
		seen.Evidence = c.evidence(model.SourceMDNS, line)
		result = append(result, seen)
	}
	return result
}
