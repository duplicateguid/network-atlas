package identity

import (
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func TestWhatMakesADevice(t *testing.T) {
	tests := []struct {
		name        string
		observation model.Observation
		devices     int
	}{
		{"answered", answered(macA, ipA), 1},
		{"advertised without a MAC", heard("", ipA), 1},
		{"cached", neighbour(model.ReachCached, macA, ipA), 0},
		{"lost", neighbour(model.ReachLost, macA, ipA), 0},
		{"a lookup", neighbour("", macA, ipA), 0},
		{"a cached address", neighbour(model.ReachCached, "", ipA), 0},
		{"only a link local address", heard("", ipLink), 0},
		{"only an IPv6 address", heard("", ip6A), 0},
		{"only a self assigned address", heard("", "169.254.3.4"), 0},
		{"only loopback", heard("", "127.0.0.1", "::1"), 0},
		{"a multicast MAC", answered("01:00:5e:00:00:fb"), 0},
		{"a zero MAC", answered("00:00:00:00:00:00"), 0},
		{"no address at all", answered("", "nonsense", "0.0.0.0", "224.0.0.251"), 0},
		{"a MAC alone", answered(macA), 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			h.observe(test.observation)
			expect(t, "devices", len(h.deviceIDs()), test.devices)
		})
	}
}

func TestMatchingWithinARound(t *testing.T) {
	tests := []struct {
		name  string
		batch []model.Observation
		macs  []string
	}{
		{"an address takes the MAC", []model.Observation{
			answered("", ipA), neighbour(model.ReachCached, macA, ipA),
		}, []string{macA}},
		{"a presence beats a cached entry", []model.Observation{
			neighbour(model.ReachCached, macB, ipA), neighbour(model.ReachAnswered, macA, ipA),
			neighbour(model.ReachCached, macB, ipA), answered("", ipA),
		}, []string{macA}},
		{"two sources without a MAC", []model.Observation{
			heard("", ipA, "::ffff:"+ipA), answered("", ipA),
		}, []string{""}},
		{"a lookup before what it looked up", []model.Observation{
			with(neighbour("", "", ipA), fact(model.FieldHostname, "printer", model.SourceDNS)), answered("", ipA),
		}, []string{""}},
		{"one MAC twice", []model.Observation{answered(macA, ipA), heard(macA, ip6A+"%eth0")}, []string{macA}},
		{"two devices", []model.Observation{answered(macA, ipA), answered(macB, ipB)}, []string{macA, macB}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			h.observe(test.batch...)
			macs := []string{}
			for _, device := range h.store.devices {
				macs = append(macs, device.MAC)
			}
			expect(t, "MACs", macs, test.macs)
		})
	}
}

func TestARecordWithoutAMAC(t *testing.T) {
	const day = 24 * time.Hour
	known := func(h *harness) { h.store.devices[0].Known = true }
	named := func(h *harness) {
		h.store.devices[0].Facts = append(h.store.devices[0].Facts,
			model.Fact{Field: model.FieldName, Value: "Mine", Source: model.SourceUser, Level: model.LevelYours})
	}
	away := func(h *harness) { h.store.devices[0].State = model.StateAway }
	nothing := func(*harness) {}
	tests := []struct {
		name  string
		mac   string
		age   time.Duration
		touch func(*harness)
		taken bool
	}{
		{"a public MAC", macA, day, nothing, true},
		{"a public MAC and a named record", macA, day, named, true},
		{"a public MAC and a record that left", macA, day, away, false},
		{"a private MAC and a fresh record", macPrivate, 5 * time.Minute, nothing, true},
		{"a private MAC and an old record", macPrivate, day, nothing, false},
		{"a private MAC and a known record", macPrivate, time.Minute, known, false},
		{"a private MAC and a named record", macPrivate, time.Minute, named, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			h.observe(heard("", ipA))
			test.touch(h)
			h.later(test.age)
			h.observe(answered(test.mac, ipA))

			want := []string{"d1"}
			if !test.taken {
				want = []string{"d1", "d2"}
			}
			expect(t, "devices", h.deviceIDs(), want)
			if test.taken {
				expect(t, "MAC", h.device("d1").MAC, test.mac)
			}
			last := h.device(want[len(want)-1])
			expect(t, "private", last.PrivateMAC, test.mac == macPrivate)
		})
	}
}

func TestAPrivateMACIsNotMergedByAddress(t *testing.T) {
	h := newHarness(t)
	h.observe(answered(macPrivate, ipA))
	h.later(24 * time.Hour)
	h.observe(answered("02:00:5e:00:53:25", ipA))
	expect(t, "devices", h.deviceIDs(), []string{"d1", "d2"})
	expect(t, "merged", len(h.store.updates[1].Merged), 0)
}

func TestMergingARecordIntoTheDeviceOfItsMAC(t *testing.T) {
	h := newHarness(t)
	h.observe(answered(macA, ipA))
	h.later(48 * time.Hour)
	first := h.now
	h.observe(serving(with(heard("", ipB), fact(model.FieldHostname, "printer", model.SourceMDNS)), ipp))
	h.store.devices[1].Gateway = true
	h.store.devices[1].Addresses = append(h.store.devices[1].Addresses, model.Address{IP: ipC, Family: model.FamilyIPv4})
	h.store.devices[1].FirstSeen = start.Add(-time.Hour)
	h.newChanges()
	h.later(time.Minute)
	h.observe(answered(macA, ipB))

	expect(t, "devices", h.deviceIDs(), []string{"d1"})
	update := h.store.updates[len(h.store.updates)-1]
	expect(t, "merged", update.Merged, map[string]string{"d2": "d1"})
	device := h.device("d1")
	expect(t, "hostname", device.Hostname, "printer")
	expect(t, "gateway", device.Gateway, true)
	expect(t, "services", len(device.Services), 1)
	expect(t, "first seen", device.FirstSeen, start.Add(-time.Hour))
	expect(t, "addresses", current(device), []string{ipB})
	expect(t, "history", len(device.Addresses), 3)
	expect(t, "changes", kinds(h.newChanges()), []string{"d1 address-changed " + ipA + ">" + ipB})
	expect(t, "removed", h.bus.count(model.EventDeviceRemoved), 1)
	expect(t, "since", first.Before(h.now), true)
}

func TestMatchingByAddressPrefersTheDeviceThatIsThere(t *testing.T) {
	tests := []struct {
		name string
		age  func(*harness)
		want string
	}{
		{"last seen", func(*harness) {}, "d2"},
		{"online", func(h *harness) { h.store.devices[1].State = model.StateAway }, "d1"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			h.observe(answered(macA, ipA))
			h.later(time.Minute)
			h.observe(answered(macB, ipA))
			test.age(h)
			h.observe(with(neighbour("", "", ipA), fact(model.FieldHostname, "found", model.SourceDNS)))
			expect(t, "hostname", h.device(test.want).Hostname, "found")
		})
	}
}

func TestThisMachine(t *testing.T) {
	h := newHarness(t)
	// Apart from the machine at first: its address heard, and its other card.
	h.observe(heard("", ipOwn))
	h.observe(answered(macWifi, "192.168.50.11"))
	h.newChanges()
	h.later(time.Minute)
	h.sweep(
		own(macWifi, "wlan0", "192.168.50.11"),
		own(macOwn, eth, ipOwn),
		own("", docker, "172.17.0.1"),
		model.Observation{Source: model.SourceMetadata, ThisMachine: true},
	)

	expect(t, "devices", h.deviceIDs(), []string{"d1"})
	device := h.device("d1")
	expect(t, "this machine", device.ThisMachine, true)
	expect(t, "MAC", device.MAC, macOwn)
	expect(t, "reach", device.Reach, model.ReachAnswered)
	expect(t, "addresses", current(device), []string{ipOwn, "172.17.0.1", "192.168.50.11"})

	// Its own services heard back, without saying whose they are.
	h.observe(serving(heard("", ipOwn), ipp), heard(macOwn, ip6A))
	expect(t, "devices", h.deviceIDs(), []string{"d1"})
	expect(t, "services", len(h.device("d1").Services), 1)
}

func TestThisMachineWithoutAKnownInterface(t *testing.T) {
	h := newHarness(t)
	h.store.host = model.Host{}
	h.observe(own(macOwn, eth, ipOwn))
	expect(t, "MAC", h.device("d1").MAC, "")
}

func TestThisMachineFoundByItsMACFirst(t *testing.T) {
	h := newHarness(t)
	h.observe(answered(macOwn, ipOwn))
	h.observe(own(macOwn, eth, ipOwn))
	expect(t, "devices", h.deviceIDs(), []string{"d1"})
	expect(t, "this machine", h.device("d1").ThisMachine, true)
}
