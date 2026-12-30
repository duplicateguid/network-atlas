package export

import (
	"cmp"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/schema"
)

const (
	categoryService = "service"
	serviceIDPrefix = "svc-"

	scopeLoopback = "loopback"
	scopeNetwork  = "network-facing"

	exposureLoopback = "Loopback only"
	exposureNetwork  = "Network-facing"
	exposureUnknown  = "Unknown"
)

// deviceServices lists what a device offers. The listening sockets of this
// machine are nodes of their own.
func deviceServices(device model.Device) []schema.Service {
	services := []schema.Service{}
	for _, service := range device.Services {
		if !device.ThisMachine || service.Source != model.SourceSockets {
			services = append(services, exportService(service))
		}
	}
	return services
}

func exportService(service model.Service) schema.Service {
	name := cmp.Or(service.Name, categoryService)
	result := schema.Service{
		Name: name, Label: cmp.Or(service.Label, name), Protocol: protocolOf(service.Protocol),
		Scope: scopeOf(service.Exposure), Source: cmp.Or(service.Source, unknown),
	}
	if service.Port > 0 {
		port := service.Port
		result.Port = &port
	}
	return result
}

func protocolOf(protocol string) string {
	switch protocol {
	case "tcp", "udp":
		return protocol
	default:
		return unknown
	}
}

func scopeOf(exposure model.Exposure) string {
	switch exposure {
	case model.ExposureLoopback:
		return scopeLoopback
	case model.ExposureNetwork:
		return scopeNetwork
	case model.ExposureUnknown:
		return unknown
	default:
		return unknown
	}
}

// localNodes are the hardware and the listening services of this machine, whose
// evidence is given.
func localNodes(used ids, device model.Device, captured []schema.Evidence) []schema.Node {
	nodes := []schema.Node{}
	for _, peripheral := range device.Peripherals {
		nodes = append(nodes, peripheralNode(used.take(peripheral.ID), peripheral))
	}
	listening := map[string][]model.Service{}
	for _, service := range device.Services {
		if service.Source == model.SourceSockets {
			listening[service.Name] = append(listening[service.Name], service)
		}
	}
	sockets := evidence(model.SourceSockets, "")
	if index := slices.IndexFunc(captured, func(item schema.Evidence) bool { return item.Collector == model.SourceSockets }); index >= 0 {
		sockets = captured[index]
	}
	for _, name := range slices.Sorted(maps.Keys(listening)) {
		node := serviceNode(used.take(serviceIDPrefix+name), listening[name])
		node.Evidence = []schema.Evidence{sockets}
		nodes = append(nodes, node)
	}
	return nodes
}

func peripheralNode(id string, peripheral model.Peripheral) schema.Node {
	node := newNode(id, string(peripheral.Category), peripheral.Kind, peripheral.Name)
	node.Subtitle, node.Address = peripheral.Subtitle, peripheral.Location
	node.Status, node.StatusLabel = "connected", "Connected"
	if peripheral.Category == model.PeripheralInternal {
		node.StatusLabel = "Present"
	}
	node.Description = peripheral.Name + " reported by " + cmp.Or(peripheral.Source, unknown) + "."
	maps.Copy(node.Facts, peripheral.Facts)
	setFact(&node, factSource, peripheral.Source)
	node.Evidence = []schema.Evidence{evidence(peripheral.Source, peripheral.SourceFile)}
	return node
}

// serviceNode is one listening program, with every port it has open. Its
// services share a name.
func serviceNode(id string, services []model.Service) schema.Node {
	title := cmp.Or(services[0].Label, services[0].Name, categoryService)
	node := newNode(id, categoryService, categoryService, title)
	exposure := exposureOf(services)
	node.Subtitle = "Local listening service · " + strings.ToLower(exposure)
	node.Status, node.StatusLabel = "listening", exposure
	node.Description = title + " listening sockets reported by ss."
	var sockets, processes, protocols, ports []string
	for _, service := range services {
		node.Services = append(node.Services, exportService(service))
		for _, bind := range service.Binds {
			sockets = append(sockets, net.JoinHostPort(bind, strconv.Itoa(service.Port)))
		}
		processes = append(processes, service.Process)
		protocols = append(protocols, strings.ToUpper(service.Protocol))
		if service.Port > 0 {
			ports = append(ports, strconv.Itoa(service.Port))
		}
	}
	node.Address = strings.TrimSpace(joinUnique(protocols, " / ") + " " + joinUnique(ports, " / "))
	setFact(&node, "Sockets", joinUnique(sockets, listSeparator))
	setFact(&node, "Processes", joinUnique(processes, listSeparator))
	setFact(&node, "Exposure", exposure)
	setFact(&node, factSource, model.SourceSockets)
	return node
}

// exposureOf is the widest exposure among the services.
func exposureOf(services []model.Service) string {
	exposed := func(exposure model.Exposure) bool {
		return slices.ContainsFunc(services, func(service model.Service) bool { return service.Exposure == exposure })
	}
	switch {
	case exposed(model.ExposureNetwork):
		return exposureNetwork
	case exposed(model.ExposureUnknown):
		return exposureUnknown
	default:
		return exposureLoopback
	}
}

// joinUnique joins the distinct values that are not empty, in order.
func joinUnique(values []string, separator string) string {
	values = slices.DeleteFunc(slices.Clone(values), func(value string) bool { return value == "" })
	slices.Sort(values)
	return strings.Join(slices.Compact(values), separator)
}
