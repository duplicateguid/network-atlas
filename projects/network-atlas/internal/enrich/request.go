package enrich

import (
	"cmp"
	"net"
	"slices"
	"strconv"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

const (
	// MaxDevices is how many devices one request carries. The rest wait for the
	// next run.
	MaxDevices = 20
	// maxListed bounds each list of a device in a request.
	maxListed = 40
	// lettersInKeys is how many letters the keys go through.
	lettersInKeys = 26
)

// nameFields and probeFields are the fields sent as EnrichDevice.Names and
// EnrichDevice.Probes, in that order.
var (
	nameFields  = []model.Field{model.FieldName, model.FieldHostname}
	probeFields = []model.Field{
		model.FieldModel, model.FieldUPnPType, model.FieldSSHBanner,
		model.FieldHTTPTitle, model.FieldHTTPServer, model.FieldTLSSubject,
	}
)

// buildRequest describes the devices, the one at index i under requestKey(i).
// known are all stored devices, none of whose addresses may show in any string.
func buildRequest(devices, known []model.Device, send model.AISend, redact redactor) model.EnrichRequest {
	redact = redact.forDevices(known)
	request := model.EnrichRequest{Devices: make([]model.EnrichDevice, 0, len(devices))}
	for index, device := range devices {
		request.Devices = append(request.Devices, describe(requestKey(index), device, send, redact))
	}
	return request
}

// requestKey names a device within one request: a1, b2, c3 and so on. It says
// nothing about the device.
func requestKey(index int) string {
	return string(rune('a'+index%lettersInKeys)) + strconv.Itoa(index+1)
}

// describe says about a device what model.EnrichDevice allows, and nothing else.
func describe(key string, device model.Device, send model.AISend, redact redactor) model.EnrichDevice {
	mac, err := net.ParseMAC(device.MAC)
	if err != nil || len(mac) != macOctets {
		mac = nil
	}
	result := model.EnrichDevice{
		Key:        key,
		PrivateMAC: device.PrivateMAC || isPrivate(mac),
		Names:      []model.NamedValue{},
		Services:   []string{},
		Probes:     []model.NamedValue{},
	}
	if mac != nil && !result.PrivateMAC {
		result.MACPrefix = mac[:vendorOctets].String()
	}
	facts := discoveredFacts(device.Facts)
	if send.Names {
		result.Vendor = redact.clean(strongest(facts, model.FieldVendor))
		result.Names = namedValues(facts, nameFields, redact, plainValue)
	}
	if send.Services {
		result.Services = serviceNames(device.Services, redact)
		result.Probes = namedValues(facts, probeFields, redact, labelledValue)
	}
	return result
}

// isPrivate reports whether an address is locally administered.
func isPrivate(mac net.HardwareAddr) bool {
	const locallyAdministered = 0x02
	return mac != nil && mac[0]&locallyAdministered != 0
}

// discoveredFacts returns the stated and derived facts, strongest first.
func discoveredFacts(facts []model.Fact) []model.Fact {
	kept := make([]model.Fact, 0, len(facts))
	for _, fact := range facts {
		if fact.Level == model.LevelStated || fact.Level == model.LevelDerived {
			kept = append(kept, fact)
		}
	}
	slices.SortStableFunc(kept, compareFacts)
	return kept
}

// compareFacts orders facts as model.LevelPrecedence describes.
func compareFacts(a, b model.Fact) int {
	return cmp.Or(
		cmp.Compare(rank(model.LevelPrecedence, a.Level), rank(model.LevelPrecedence, b.Level)),
		cmp.Compare(rank(model.SourcePrecedence, a.Source), rank(model.SourcePrecedence, b.Source)),
		b.ObservedAt.Compare(a.ObservedAt),
		cmp.Compare(a.Port, b.Port),
		cmp.Compare(a.Value, b.Value),
	)
}

// rank is the position of value in order, with unlisted values last.
func rank[T comparable](order []T, value T) int {
	if index := slices.Index(order, value); index >= 0 {
		return index
	}
	return len(order)
}

// strongest returns the value of the first of the sorted facts about field.
func strongest(facts []model.Fact, field model.Field) string {
	for _, fact := range facts {
		if fact.Field == field {
			return fact.Value
		}
	}
	return ""
}

func plainValue(_ model.Field, value string) string { return value }

func labelledValue(field model.Field, value string) string { return string(field) + ": " + value }

// namedValues lists the facts about the fields, without repeating any.
func namedValues(facts []model.Fact, fields []model.Field, redact redactor, format func(model.Field, string) string) []model.NamedValue {
	result := []model.NamedValue{}
	for _, field := range fields {
		for _, fact := range facts {
			if fact.Field != field {
				continue
			}
			value := redact.clean(fact.Value)
			named := model.NamedValue{Value: format(field, value), Source: redact.clean(fact.Source)}
			if value != "" && !slices.Contains(result, named) {
				result = append(result, named)
			}
		}
	}
	return result[:min(len(result), maxListed)]
}

// serviceNames lists the distinct names of the services, leaving out those of
// local sockets, which are process names.
func serviceNames(services []model.Service, redact redactor) []string {
	result := []string{}
	for _, service := range services {
		if service.Source == model.SourceSockets {
			continue
		}
		if name := redact.clean(service.Name); name != "" {
			result = append(result, name)
		}
	}
	slices.SortFunc(result, strings.Compare)
	result = slices.Compact(result)
	return result[:min(len(result), maxListed)]
}
