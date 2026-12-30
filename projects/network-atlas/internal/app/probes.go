package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"time"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/probe"
)

const (
	// probeTimeout bounds the probes of one run.
	probeTimeout = 10 * time.Minute

	noProbeSubnets = "No approved subnets to probe."
)

// probeLabels name the probers in their collector states.
var probeLabels = map[string]string{
	"names":          "Name lookups",
	model.SourceUPnP: "UPnP descriptions",
	"banner":         "Service banners",
}

// networkProbers are what asks devices about themselves in a tier. What is
// slow to change is asked for by the inventory, so that the ports whose banners
// are read are connected to once a day rather than at every sweep.
func networkProbers(tier model.Tier) []model.Prober {
	if tier == model.TierSweep {
		return []model.Prober{probe.NewUPnP(tier)}
	}
	return []model.Prober{probe.NewNames(tier), probe.NewBanners(tier)}
}

// probed is how one prober fared.
type probed struct {
	observations []model.Observation
	state        model.CollectorState
}

// probe asks the devices of the approved subnets about themselves, keeps the
// state of each prober and returns what they said. It never sends to this
// machine or outside the subnets of the request.
func (a *App) probe(
	ctx context.Context, request model.ScanRequest, seen []model.Observation,
) ([]model.Observation, error) {
	probers := a.probers(request.Tier)
	if len(request.Subnets) == 0 {
		states := make([]model.CollectorState, len(probers))
		for index, prober := range probers {
			states[index] = a.proberState(prober, request.Tier, model.CollectorNotApplicable, noProbeSubnets)
		}
		return nil, a.store.SaveCollectorStates(context.WithoutCancel(ctx), states)
	}
	own, err := a.ownAddresses(ctx, seen)
	if err != nil {
		return nil, err
	}
	targets, err := a.targets(ctx, request, seen, own)
	if err != nil {
		return nil, err
	}
	results := a.ask(ctx, request.Tier, probers, targets)
	var observations []model.Observation
	var states []model.CollectorState
	for _, result := range results {
		observations = append(observations, result.observations...)
		if result.state.Status != "" {
			states = append(states, result.state)
		}
	}
	observations = slices.DeleteFunc(observations, func(one model.Observation) bool {
		return slices.ContainsFunc(addresses(one.Addresses), func(address netip.Addr) bool { return own[address] })
	})
	return observations, a.store.SaveCollectorStates(context.WithoutCancel(ctx), states)
}

// ask runs the probers at the same time. A prober that the end of ctx
// interrupted has no state.
func (a *App) ask(ctx context.Context, tier model.Tier, probers []model.Prober, targets model.ProbeTargets) []probed {
	limited, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	results := make([]probed, len(probers))
	var running sync.WaitGroup
	for index, prober := range probers {
		running.Go(func() {
			started := a.now()
			observations, err := prober.Probe(limited, targets)
			results[index].observations = observations
			if ctx.Err() != nil {
				return
			}
			status, summary := judge(observations, err)
			state := a.proberState(prober, tier, status, summary)
			state.LastRunAt, state.DurationMS = started, a.now().Sub(started).Milliseconds()
			results[index].state = state
		})
	}
	running.Wait()
	return results
}

func judge(observations []model.Observation, err error) (model.CollectorStatus, string) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return model.CollectorTimeout, "It did not finish in time."
	case err != nil:
		return model.CollectorFailed, err.Error()
	}
	heard := map[netip.Addr]bool{}
	for _, one := range observations {
		for _, address := range addresses(one.Addresses) {
			heard[address] = true
		}
	}
	return model.CollectorOK, fmt.Sprintf("Addresses that answered: %d", len(heard))
}

func (a *App) proberState(
	prober model.Prober, tier model.Tier, status model.CollectorStatus, summary string,
) model.CollectorState {
	label := probeLabels[prober.Name()]
	if label == "" {
		label = prober.Name()
	}
	return model.CollectorState{
		Name: prober.Name(), Label: label, Tier: tier, Status: status, Summary: summary, LastRunAt: a.now(),
	}
}

// addresses reads the addresses that parse.
func addresses(written []string) []netip.Addr {
	var result []netip.Addr
	for _, one := range written {
		if address, err := netip.ParseAddr(one); err == nil {
			result = append(result, address.Unmap())
		}
	}
	return result
}

// ownAddresses are the addresses of this machine, from what the run says of it
// and from what is stored.
func (a *App) ownAddresses(ctx context.Context, seen []model.Observation) (map[netip.Addr]bool, error) {
	own := map[netip.Addr]bool{}
	for _, one := range seen {
		if !one.ThisMachine {
			continue
		}
		for _, address := range addresses(one.Addresses) {
			own[address] = true
		}
	}
	devices, err := a.store.Devices(ctx)
	if err != nil {
		return nil, err
	}
	for _, device := range devices {
		if device.ThisMachine {
			for _, address := range currentAddresses(device) {
				own[address] = true
			}
		}
	}
	return own, nil
}

func currentAddresses(device model.Device) []netip.Addr {
	var written []string
	for _, address := range device.Addresses {
		if address.Current {
			written = append(written, address.IP)
		}
	}
	return addresses(written)
}

// hostList collects the addresses to probe, each once.
type hostList struct {
	subnets []model.Subnet
	own     map[netip.Addr]bool
	hosts   map[netip.Addr]model.ProbeHost
}

// add lists an address of a subnet of the request, or completes what is known
// of one that is listed.
func (l *hostList) add(address netip.Addr, mac, iface string) {
	index := slices.IndexFunc(l.subnets, func(subnet model.Subnet) bool {
		prefix, err := netip.ParsePrefix(subnet.CIDR)
		return err == nil && prefix.Contains(address)
	})
	if index < 0 || l.own[address] {
		return
	}
	host := l.hosts[address]
	host.Address = address
	if host.MAC == "" {
		host.MAC = mac
	}
	if host.Interface == "" {
		host.Interface = l.subnets[index].Interface
	}
	if iface != "" {
		host.Interface = iface
	}
	l.hosts[address] = host
}

// present reports whether an observation shows that a device other than this
// machine is there.
func present(seen model.Observation) bool {
	return !seen.ThisMachine && (seen.Reach == model.ReachAnswered || seen.Reach == model.ReachAdvertised)
}

// addPresent lists the hosts that a run shows to be there.
func (l *hostList) addPresent(seen []model.Observation) {
	for _, one := range seen {
		if !present(one) {
			continue
		}
		for _, address := range addresses(one.Addresses) {
			l.add(address, one.MAC, one.Interface)
		}
	}
}

// complete adds to the listed hosts what any observation says of them, as a
// neighbour entry may name the MAC that another source did not.
func (l *hostList) complete(seen []model.Observation) {
	for _, one := range seen {
		for _, address := range addresses(one.Addresses) {
			if _, listed := l.hosts[address]; listed && !one.ThisMachine {
				l.add(address, one.MAC, one.Interface)
			}
		}
	}
}

// targets are the subnets of the request and the hosts on them that are there:
// those that the run shows answering or announcing themselves and, for an
// inventory, which does not sweep, the stored devices that are online.
func (a *App) targets(
	ctx context.Context, request model.ScanRequest, seen []model.Observation, own map[netip.Addr]bool,
) (model.ProbeTargets, error) {
	list := &hostList{subnets: request.Subnets, own: own, hosts: map[netip.Addr]model.ProbeHost{}}
	list.addPresent(seen)
	if request.Tier == model.TierInventory {
		if err := a.addOnline(ctx, list); err != nil {
			return model.ProbeTargets{}, err
		}
	}
	list.complete(seen)
	targets := model.ProbeTargets{Subnets: request.Subnets}
	for _, address := range slices.SortedFunc(maps.Keys(list.hosts), netip.Addr.Compare) {
		targets.Hosts = append(targets.Hosts, list.hosts[address])
	}
	return targets, nil
}

func (a *App) addOnline(ctx context.Context, list *hostList) error {
	devices, err := a.store.Devices(ctx)
	if err != nil {
		return err
	}
	for _, device := range devices {
		if device.ThisMachine || device.State != model.StateOnline {
			continue
		}
		for _, address := range currentAddresses(device) {
			list.add(address, device.MAC, "")
		}
	}
	return nil
}
