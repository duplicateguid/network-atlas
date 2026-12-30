package app

import (
	"context"
	"fmt"
	"net/netip"
	"os/exec"
	"slices"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/config"
	"udit.ca/network-atlas/internal/model"
)

const (
	routeTimeout   = 10 * time.Second
	routeWaitDelay = time.Second
	ipTool         = "ip"
	routeDefault   = "default"
	routeDevice    = "dev"
	routeVia       = "via"
)

// routeSubnets is a model.SubnetSource that reads the routing table.
type routeSubnets struct{}

var _ model.SubnetSource = routeSubnets{}

// ConnectedSubnets lists the private IPv4 subnets that an interface which is up
// is on. A machine without the ip tool has none that can be told.
func (routeSubnets) ConnectedSubnets(ctx context.Context) ([]model.Subnet, error) {
	path, err := exec.LookPath(ipTool)
	if err != nil {
		return []model.Subnet{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, routeTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, path, "-4", "route", "show")
	command.WaitDelay = routeWaitDelay
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("list the routes: %w", err)
	}
	return parseRoutes(string(output)), nil
}

// parseRoutes reads the output of ip route. A connected subnet is a route that
// the kernel made for an address, and its gateway the default one that lies in
// it.
func parseRoutes(output string) []model.Subnet {
	lines := strings.Split(output, "\n")
	gateways := map[string]netip.Addr{}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != routeDefault {
			continue
		}
		gateway, err := netip.ParseAddr(after(fields, routeVia))
		device := after(fields, routeDevice)
		if _, seen := gateways[device]; err == nil && !seen {
			gateways[device] = gateway
		}
	}
	subnets := []model.Subnet{}
	for _, line := range lines {
		if subnet, ok := connectedRoute(line, gateways); ok && !slices.ContainsFunc(subnets, sameCIDR(subnet.CIDR)) {
			subnets = append(subnets, subnet)
		}
	}
	return subnets
}

func connectedRoute(line string, gateways map[string]netip.Addr) (model.Subnet, bool) {
	fields := strings.Fields(line)
	connected := after(fields, "proto") == "kernel" && after(fields, "scope") == "link" &&
		!slices.Contains(fields, "linkdown")
	if !connected {
		return model.Subnet{}, false
	}
	prefix, err := config.ParseSubnet(fields[0])
	if err != nil {
		return model.Subnet{}, false
	}
	subnet := model.Subnet{CIDR: prefix.String(), Interface: after(fields, routeDevice)}
	if gateway, ok := gateways[subnet.Interface]; ok && prefix.Contains(gateway) {
		subnet.Gateway = gateway.String()
	}
	return subnet, true
}

func sameCIDR(cidr string) func(model.Subnet) bool {
	return func(subnet model.Subnet) bool { return subnet.CIDR == cidr }
}

// after is the field that follows a key, and empty without one.
func after(fields []string, key string) string {
	if index := slices.Index(fields, key); index >= 0 && index+1 < len(fields) {
		return fields[index+1]
	}
	return ""
}
