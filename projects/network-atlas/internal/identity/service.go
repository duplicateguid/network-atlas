package identity

import (
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// serviceExpiry is how long a service that is not listed any more stays, while
// its source still reports on the device. An inventory runs daily.
const serviceExpiry = 48 * time.Hour

// serviceID is what tells the services of one device apart.
type serviceID struct {
	name, protocol string
	port           int
}

func identifyService(service model.Service) serviceID {
	return serviceID{service.Name, service.Protocol, service.Port}
}

func indexOfService(services []model.Service, id serviceID) int {
	return slices.IndexFunc(services, func(service model.Service) bool { return identifyService(service) == id })
}

// batchServices joins what a batch says about each service, as when a process
// listens on several addresses.
func batchServices(batch []*observation) []model.Service {
	var result []model.Service
	for _, one := range batch {
		for _, service := range one.Services {
			index := indexOfService(result, identifyService(service))
			if index < 0 {
				service.Binds = slices.Clone(service.Binds)
				result = append(result, service)
				continue
			}
			held := &result[index]
			binds := append(held.Binds, service.Binds...)
			slices.Sort(binds)
			exposure := widerExposure(held.Exposure, service.Exposure)
			updateService(held, service)
			held.Binds, held.Exposure = slices.Compact(binds), exposure
		}
	}
	return result
}

// widerExposure is the one that reaches further.
func widerExposure(a, b model.Exposure) model.Exposure {
	order := []model.Exposure{model.ExposureUnknown, model.ExposureLoopback, model.ExposureNetwork}
	if slices.Index(order, b) > slices.Index(order, a) {
		return b
	}
	return a
}

// updateService takes over what a newer report says, keeping what it leaves out.
func updateService(held *model.Service, newer model.Service) {
	held.FirstSeen = earliest(held.FirstSeen, newer.FirstSeen)
	held.LastSeen = latest(held.LastSeen, newer.LastSeen)
	if newer.Instance != "" {
		held.Instance = newer.Instance
	}
	if newer.Process != "" {
		held.Process = newer.Process
	}
	if len(newer.Binds) > 0 {
		held.Binds = newer.Binds
	}
	if newer.Exposure != model.ExposureUnknown {
		held.Exposure = newer.Exposure
	}
	if precedence(model.SourcePrecedence, newer.Source) <= precedence(model.SourcePrecedence, held.Source) {
		held.Source = newer.Source
	}
	held.Label = newer.Label
}

// foldServices takes the services of a batch. A batch about the past is left
// out, so that it cannot bring back what has ended since.
func foldServices(d *draft, presence seen) {
	if d.historical {
		return
	}
	listed := batchServices(d.batch)
	for _, service := range listed {
		if index := indexOfService(d.after.Services, identifyService(service)); index >= 0 {
			updateService(&d.after.Services[index], service)
		} else {
			d.after.Services = append(d.after.Services, service)
		}
	}
	d.after.Services = slices.DeleteFunc(d.after.Services, func(service model.Service) bool {
		return indexOfService(listed, identifyService(service)) < 0 && ended(d, presence, service)
	})
}

// ended reports whether a service that the batch does not list is gone. The
// socket list names every socket. Another source may miss a service now and
// then, and a listener only tells what is new, so only a sweep or inventory can
// show that one has ended.
func ended(d *draft, presence seen, service model.Service) bool {
	reported := slices.ContainsFunc(d.batch, func(one *observation) bool {
		if service.Source == model.SourceSockets {
			return one.ThisMachine && one.Source == model.SourceSockets
		}
		return one.Source == service.Source && one.Tier != model.TierListen && len(one.Services) > 0
	})
	if !reported || service.Source == model.SourceSockets {
		return reported
	}
	return presence.last.Sub(service.LastSeen) > serviceExpiry
}

// foldPeripherals replaces the hardware of each source that listed its own.
func foldPeripherals(d *draft) {
	var sources []string
	var listed []model.Peripheral
	for _, one := range d.batch {
		if !one.ThisMachine {
			continue
		}
		switch one.Source {
		case model.SourceUSB, model.SourcePCI, model.SourceBluetooth:
			sources = append(sources, one.Source)
		}
		for _, peripheral := range one.Peripherals {
			sources = append(sources, peripheral.Source)
			same := func(held model.Peripheral) bool {
				return held.ID == peripheral.ID && held.Source == peripheral.Source
			}
			listed = append(slices.DeleteFunc(listed, same), peripheral)
		}
	}
	if len(sources) == 0 || d.historical {
		return
	}
	kept := slices.DeleteFunc(d.after.Peripherals, func(held model.Peripheral) bool {
		return slices.Contains(sources, held.Source)
	})
	d.after.Peripherals = append(kept, listed...)
}
