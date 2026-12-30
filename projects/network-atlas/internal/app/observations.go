package app

import (
	"context"
	"slices"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

// virtualInterfaces are how the names of the interfaces of containers and
// virtual machines start.
var virtualInterfaces = []string{"br-", "cni", "docker", "lxcbr", "lxdbr", "podman", "veth", "virbr", "vnet"}

func virtual(name string) bool {
	return slices.ContainsFunc(virtualInterfaces, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
}

// approvedSubnets are the connected subnets that the user approved.
func (a *App) approvedSubnets(ctx context.Context) ([]model.Subnet, error) {
	subnets, err := a.scheduler.Subnets(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(subnets, func(subnet model.Subnet) bool { return !subnet.Approved }), nil
}

// dropBridged leaves out what was seen on a virtual bridge, such as the
// containers of this machine, which are not devices on the network. Approving
// the subnet of a bridge keeps what is on it, and what is said of this machine
// is kept always. When the approved subnets cannot be read, every bridge is left
// out.
func (a *App) dropBridged(ctx context.Context, observations []model.Observation) []model.Observation {
	bridged := func(seen model.Observation) bool { return !seen.ThisMachine && virtual(seen.Interface) }
	if !slices.ContainsFunc(observations, bridged) {
		return observations
	}
	approved, err := a.approvedSubnets(ctx)
	if err != nil {
		a.logf("reading the approved subnets: %v", err)
	}
	return slices.DeleteFunc(slices.Clone(observations), func(seen model.Observation) bool {
		onApproved := slices.ContainsFunc(approved, func(subnet model.Subnet) bool {
			return subnet.Interface == seen.Interface
		})
		return bridged(seen) && !onApproved
	})
}

// sink takes what the listeners notice.
type sink struct{ app *App }

var _ model.Sink = sink{}

// Observe implements model.Sink.
func (s sink) Observe(ctx context.Context, observations []model.Observation) error {
	return s.app.merger.Observe(ctx, s.app.dropBridged(ctx, observations))
}

// Report implements model.Sink.
func (s sink) Report(ctx context.Context, state model.CollectorState) error {
	return s.app.store.SaveCollectorStates(ctx, []model.CollectorState{state})
}
