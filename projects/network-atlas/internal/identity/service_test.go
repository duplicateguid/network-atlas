package identity

import (
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func TestNetworkServices(t *testing.T) {
	const day = 24 * time.Hour
	tests := []struct {
		name  string
		age   time.Duration
		round model.Observation
		names []string
		want  []string
	}{
		{"news while new is none", time.Hour, serving(heard(macA, ipA), ipp),
			[]string{cast, ipp}, []string{}},
		{"added later", day, serving(heard(macA, ipA), ipp),
			[]string{cast, ipp}, []string{"d1 service-added " + ipp}},
		{"missed once", day, serving(heard(macA, ipA), ipp),
			[]string{cast, ipp}, []string{"d1 service-added " + ipp}},
		{"a listener ends nothing", 3 * day, serving(heard(macA, ipA), ipp),
			[]string{cast, ipp}, []string{"d1 service-added " + ipp}},
		{"not listed for long", 3 * day, serving(browsed(macA, ipA), ipp),
			[]string{ipp}, []string{"d1 service-added " + ipp, "d1 service-removed " + cast}},
		{"its source says nothing", 3 * day, browsed(macA, ipA),
			[]string{cast}, []string{}},
		{"another source", 3 * day, serving(answered(macA, ipA), ipp),
			[]string{cast, ipp}, []string{"d1 service-added " + ipp}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			h.observe(serving(heard(macA, ipA), cast))
			h.newChanges()
			h.later(test.age)
			h.observe(test.round)
			names := []string{}
			for _, service := range h.device("d1").Services {
				names = append(names, service.Name)
			}
			expect(t, "services", names, test.names)
			expect(t, "changes", kinds(h.newChanges()), test.want)
		})
	}
}

// browsed is what an inventory's browse for services sees.
func browsed(mac string, ips ...string) model.Observation {
	observation := heard(mac, ips...)
	observation.Tier = model.TierInventory
	return observation
}

func TestSocketsOfThisMachine(t *testing.T) {
	const loopback, everywhere = "127.0.0.1", "0.0.0.0"
	ssh := socket(sshd, 22, model.ExposureNetwork, everywhere)
	local := socket("jellyfin", 8096, model.ExposureLoopback, loopback)
	open := socket("jellyfin", 8096, model.ExposureNetwork, everywhere)
	tests := []struct {
		name  string
		round model.Observation
		want  []string
	}{
		{"unchanged", sockets(ssh, local), []string{}},
		{"added", sockets(ssh, local, socket("smbd", 445, model.ExposureNetwork, everywhere)),
			[]string{"d1 service-added smbd"}},
		{"removed at once", sockets(ssh), []string{"d1 service-removed jellyfin"}},
		{"nothing listens", sockets(), []string{"d1 service-removed " + sshd, "d1 service-removed jellyfin"}},
		{"opened to the network", sockets(ssh, open),
			[]string{"d1 service-exposure " + loopback + ">" + everywhere + " jellyfin"}},
		{"narrower after wider", sockets(ssh, open, local),
			[]string{"d1 service-exposure " + loopback + ">" + everywhere + ", " + loopback + " jellyfin"}},
		{"listening twice", sockets(ssh, local, open),
			[]string{"d1 service-exposure " + loopback + ">" + everywhere + ", " + loopback + " jellyfin"}},
		{"exposure unknown", sockets(ssh, socket("jellyfin", 8096, "", loopback)), []string{}},
		{"sockets not read", own(macOwn, eth, ipOwn), []string{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			h.observe(own(macOwn, eth, ipOwn))
			h.later(48 * time.Hour)
			h.observe(sockets(ssh, local))
			// The first list is what there is, not news.
			expect(t, "changes", kinds(h.newChanges()), []string{"d1 joined"})
			h.later(time.Hour)
			h.observe(test.round)
			expect(t, "changes", kinds(h.newChanges()), test.want)
		})
	}
}

func TestPeripherals(t *testing.T) {
	listing := func(source string, ids ...string) model.Observation {
		observation := model.Observation{Source: source, ThisMachine: true}
		for _, id := range ids {
			observation.Peripherals = append(observation.Peripherals, model.Peripheral{ID: id, Source: source})
		}
		return observation
	}
	h := newHarness(t)
	h.observe(listing(model.SourceUSB, "u1", "u2", "u1"), listing(model.SourcePCI, "p1"))
	ids := func() []string {
		result := []string{}
		for _, peripheral := range h.device("d1").Peripherals {
			result = append(result, peripheral.ID)
		}
		return result
	}
	expect(t, "first", ids(), []string{"u2", "u1", "p1"})
	h.observe(listing(model.SourceUSB, "u3"))
	expect(t, "one source again", ids(), []string{"p1", "u3"})
	h.observe(listing(model.SourceUSB))
	expect(t, "all unplugged", ids(), []string{"p1"})
}

func TestWhatAServiceReportLeavesOut(t *testing.T) {
	h := newHarness(t)
	first := heard(macA, ipA)
	first.Services = []model.Service{
		{Name: ipp, Instance: "Studio", Process: "cupsd", Source: model.SourceMDNS}, {Name: ""},
	}
	h.observe(first)
	h.later(time.Minute)
	second := answered(macA, ipA)
	second.Services = []model.Service{{Name: ipp, Label: "Printing", Source: "unlisted"}}
	h.observe(second)

	services := h.device("d1").Services
	expect(t, "services", len(services), 1)
	expect(t, "instance", services[0].Instance, "Studio")
	expect(t, "process", services[0].Process, "cupsd")
	expect(t, "source", services[0].Source, model.SourceMDNS)
	expect(t, "label", services[0].Label, "Printing")
	expect(t, "first seen", services[0].FirstSeen, start)
	expect(t, "last seen", services[0].LastSeen, h.now)
}
