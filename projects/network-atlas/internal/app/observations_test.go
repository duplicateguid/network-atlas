package app

import (
	"slices"
	"testing"

	"udit.ca/network-atlas/internal/model"
)

const bridge = "docker0"

func TestDropBridged(t *testing.T) {
	seen := func(iface string, thisMachine bool) model.Observation {
		return model.Observation{Interface: iface, ThisMachine: thisMachine}
	}
	all := []model.Observation{
		seen(homeDevice, false), seen(bridge, false), seen(bridge, true), seen("veth12", false), seen("", false),
	}
	kept := []model.Observation{all[0], all[2], all[4]}
	approvedBridge := []model.Observation{all[0], all[1], all[2], all[4]}
	bridgeRoutes := escaped("172.17.0.0/16 dev " + bridge + " proto kernel scope link src 172.17.0.1\n")
	tests := []struct {
		name, script string
		approved     []string
		want         []model.Observation
	}{
		{"not approved", `printf '` + bridgeRoutes + `'`, nil, kept},
		{"approved", `printf '` + bridgeRoutes + `'`, []string{"172.17.0.0/16"}, approvedBridge},
		{"subnets that cannot be read", "exit 1", []string{"172.17.0.0/16"}, kept},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fakeTools(t, map[string]string{"ip": test.script})
			app := openTest(t, nil, nil, test.approved...)
			got := app.dropBridged(t.Context(), all)
			same := func(a, b model.Observation) bool {
				return a.Interface == b.Interface && a.ThisMachine == b.ThisMachine
			}
			if !slices.EqualFunc(got, test.want, same) {
				t.Errorf("kept %+v", got)
			}
		})
	}
}

func TestListenersReachTheStore(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil)
	listeners := sink{app}
	must(t, listeners.Observe(t.Context(), []model.Observation{{
		Source: model.SourceNeighbour, Tier: model.TierListen, MAC: cameraMAC,
		Addresses: []string{cameraIP}, Interface: homeDevice, Reach: model.ReachAnswered,
	}, {
		Source: model.SourceNeighbour, Tier: model.TierListen, Addresses: []string{"172.17.0.2"},
		Interface: bridge, Reach: model.ReachAnswered,
	}}))
	if stored := devices(t, app); len(stored) != 1 || stored[cameraIP].MAC != cameraMAC {
		t.Errorf("devices = %+v", stored)
	}
	must(t, listeners.Report(t.Context(), model.CollectorState{
		Name: model.SourceMDNS, Tier: model.TierListen, Status: model.CollectorRunning,
	}))
	must(t, app.retireListeners(t.Context()))
	if state := states(t, app)[model.SourceMDNS]; state.Status != model.CollectorNotApplicable {
		t.Errorf("state = %+v", state)
	}
}
