package app

import (
	"reflect"
	"testing"

	"udit.ca/network-atlas/internal/model"
)

func TestParseRoutes(t *testing.T) {
	subnet := func(cidr, iface, gateway string) model.Subnet {
		return model.Subnet{CIDR: cidr, Interface: iface, Gateway: gateway}
	}
	tests := []struct {
		name, routes string
		want         []model.Subnet
	}{
		{"with a gateway", routes, []model.Subnet{subnet(homeSubnet, homeDevice, routerIP)}},
		{"a link that is down, a public one and a route through a router",
			"172.17.0.0/16 dev docker0 proto kernel scope link src 172.17.0.1 linkdown\n" +
				"8.8.8.0/24 dev eth1 proto kernel scope link\n" +
				"10.1.0.0/16 via 192.168.50.1 dev eth0\n\ngarbage proto kernel scope link\n", []model.Subnet{}},
		{"two interfaces on one subnet",
			"default via 10.0.0.1 dev wlan0\n" +
				"10.0.0.0/24 dev eth0 proto kernel scope link\n10.0.0.0/24 dev wlan0 proto kernel scope link\n",
			[]model.Subnet{subnet("10.0.0.0/24", "eth0", "")}},
		{"the first default route of an interface",
			"default via 10.0.0.1 dev eth0\ndefault via 10.0.0.2 dev eth0 metric 200\n" +
				"10.0.0.0/24 dev eth0 proto kernel scope link\n",
			[]model.Subnet{subnet("10.0.0.0/24", "eth0", "10.0.0.1")}},
		{"nothing", "", []model.Subnet{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := parseRoutes(test.routes); !reflect.DeepEqual(got, test.want) {
				t.Errorf("parseRoutes() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestConnectedSubnets(t *testing.T) {
	tests := []struct {
		name, script string
		count        int
		fails        bool
	}{
		{"routes", `printf '` + escaped(routes) + `'`, 1, false},
		{"no tool", "", 0, false},
		{"a tool that fails", "exit 2", 0, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fakeTools(t, map[string]string{"ip": test.script})
			subnets, err := routeSubnets{}.ConnectedSubnets(t.Context())
			if (err != nil) != test.fails || len(subnets) != test.count {
				t.Errorf("ConnectedSubnets() = %v, %v", subnets, err)
			}
		})
	}
}
