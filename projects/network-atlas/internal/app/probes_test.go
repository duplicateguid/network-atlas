package app

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"

	"udit.ca/network-atlas/internal/model"
)

const otherIP = "10.9.9.9"

func request(tier model.Tier, approved ...string) model.ScanRequest {
	result := model.ScanRequest{RunID: "run", Tier: tier}
	for _, cidr := range approved {
		result.Subnets = append(result.Subnets, model.Subnet{CIDR: cidr, Interface: homeDevice, Approved: true})
	}
	return result
}

// sighted is what a run saw, with this machine, a bystander outside the
// approved subnet and a stale neighbour.
func sighted() []model.Observation {
	return []model.Observation{
		{ThisMachine: true, Addresses: []string{ownAddress}, Reach: model.ReachAnswered},
		{Addresses: []string{printerIP}, Reach: model.ReachAnswered},
		{Addresses: []string{printerIP}, MAC: printerMAC, Reach: model.ReachCached},
		{Addresses: []string{cameraIP, "fe80::1", "bad"}, Reach: model.ReachAdvertised, Interface: "wlan0"},
		{Addresses: []string{otherIP, ownAddress}, Reach: model.ReachAnswered},
		{Addresses: []string{"192.168.50.99"}, Reach: model.ReachCached},
	}
}

func TestTargets(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil)
	must(t, app.merger.Observe(t.Context(), []model.Observation{{
		Source: model.SourceNmap, Tier: model.TierSweep, Addresses: []string{"192.168.50.40"}, Reach: model.ReachAnswered,
	}}))
	// Online too, but outside the approved subnet.
	must(t, app.merger.Observe(t.Context(), []model.Observation{{
		Source: model.SourceNmap, Tier: model.TierSweep, Addresses: []string{otherIP}, Reach: model.ReachAnswered,
	}}))
	host := func(address, mac, iface string) model.ProbeHost {
		return model.ProbeHost{Address: netip.MustParseAddr(address), MAC: mac, Interface: iface}
	}
	seenHosts := []model.ProbeHost{host(printerIP, printerMAC, homeDevice), host(cameraIP, "", "wlan0")}
	for tier, want := range map[model.Tier][]model.ProbeHost{
		model.TierSweep:     seenHosts,
		model.TierInventory: append(slices.Clone(seenHosts), host("192.168.50.40", "", homeDevice)),
	} {
		t.Run(string(tier), func(t *testing.T) {
			asked := request(tier, homeSubnet)
			own, err := app.ownAddresses(t.Context(), sighted())
			must(t, err)
			targets, err := app.targets(t.Context(), asked, sighted(), own)
			must(t, err)
			if !slices.Equal(targets.Hosts, want) || len(targets.Subnets) != 1 {
				t.Errorf("hosts = %+v, want %+v", targets.Hosts, want)
			}
		})
	}
}

func TestProbe(t *testing.T) {
	fakeTools(t, nil)
	answering := &fakeProber{name: "banner", say: []model.Observation{named(printerIP, "Printer"), named(ownAddress, "Me")}}
	broken := &fakeProber{name: "custom", err: errors.New("no socket")}
	slow := &fakeProber{name: "names", err: context.DeadlineExceeded}
	app := openTest(t, nil, []model.Prober{answering, broken, slow})

	observations, err := app.probe(t.Context(), request(model.TierSweep, homeSubnet), sighted())
	must(t, err)
	if len(observations) != 1 || observations[0].Addresses[0] != printerIP {
		t.Errorf("observations = %+v", observations)
	}
	got := states(t, app)
	for name, want := range map[string]struct {
		status model.CollectorStatus
		label  string
	}{
		"banner": {model.CollectorOK, "Service banners"},
		"custom": {model.CollectorFailed, "custom"},
		"names":  {model.CollectorTimeout, "Name lookups"},
	} {
		if got[name].Status != want.status || got[name].Label != want.label {
			t.Errorf("%s = %+v", name, got[name])
		}
	}
}

func TestProbeWithoutApprovedSubnets(t *testing.T) {
	fakeTools(t, nil)
	prober := &fakeProber{name: "names"}
	app := openTest(t, nil, []model.Prober{prober})
	observations, err := app.probe(t.Context(), request(model.TierInventory), sighted())
	must(t, err)
	if len(observations) != 0 || len(prober.targets) != 0 {
		t.Errorf("probed: %+v", prober.targets)
	}
	if state := states(t, app)["names"]; state.Status != model.CollectorNotApplicable {
		t.Errorf("state = %+v", state)
	}
}

func TestAStoppedProberHasNoState(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	results := app.ask(ctx, model.TierSweep, []model.Prober{&fakeProber{name: "names"}}, model.ProbeTargets{})
	if len(results) != 1 || results[0].state.Status != "" {
		t.Errorf("results = %+v", results)
	}
}

func TestNetworkProbers(t *testing.T) {
	for tier, want := range map[model.Tier][]string{
		model.TierSweep: {model.SourceUPnP}, model.TierInventory: {"names", "banner"},
	} {
		var names []string
		for _, prober := range networkProbers(tier) {
			names = append(names, prober.Name())
			if probeLabels[prober.Name()] == "" {
				t.Errorf("%s has no label", prober.Name())
			}
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s probers = %v", tier, names)
		}
	}
}
