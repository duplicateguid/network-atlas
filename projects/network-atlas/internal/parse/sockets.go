package parse

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

const (
	// socketFields is the number of columns up to the local address, which is
	// the last of them.
	socketFields = 5
	// firstEphemeralPort starts the range from which Linux picks a port for a
	// socket that asked for none.
	firstEphemeralPort = 32768
)

var processPattern = regexp.MustCompile(`users:\(\("([^"]+)"`)

// Sockets reads `ss -tulpen`, giving one observation of this machine with a
// service for each socket. A service is named after its process, or after its
// protocol and port, as in "tcp/22", when the process is not shown.
//
// UDP sockets on an ephemeral port are left out. UDP has no listening state, so
// they are mostly clients waiting for a reply, with another port every time.
func Sockets(text string, c Capture) []model.Observation {
	seen := c.local(model.SourceSockets)
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if service, ok := socketService(line); ok {
			seen.Services = append(seen.Services, service)
			lines = append(lines, line)
		}
	}
	seen.Evidence = c.evidence(model.SourceSockets, lines...)
	return []model.Observation{seen}
}

func socketService(line string) (model.Service, bool) {
	fields := strings.Fields(line)
	if len(fields) < socketFields || (fields[0] != protocolTCP && fields[0] != protocolUDP) {
		return model.Service{}, false
	}
	protocol, local := fields[0], fields[socketFields-1]
	split := strings.LastIndex(local, ":")
	port, err := strconv.Atoi(local[split+1:])
	if split < 0 || err != nil || (protocol == protocolUDP && port >= firstEphemeralPort) {
		return model.Service{}, false
	}
	bind := strings.NewReplacer("[", "", "]", "").Replace(local[:split])
	service := model.Service{
		Name: protocol + "/" + strconv.Itoa(port), Protocol: protocol, Port: port,
		Source: model.SourceSockets, Exposure: exposureOf(bind), Binds: []string{bind},
	}
	if process := processPattern.FindStringSubmatch(line); process != nil {
		service.Name, service.Process = process[1], process[1]
	}
	return service, true
}

// exposureOf tells a loopback address from the others, "*" among them.
func exposureOf(bind string) model.Exposure {
	host, _, _ := strings.Cut(bind, "%")
	if address, err := netip.ParseAddr(host); err == nil && address.Unmap().IsLoopback() {
		return model.ExposureLoopback
	}
	return model.ExposureNetwork
}
