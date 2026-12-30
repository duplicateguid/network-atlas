package identity

import (
	"fmt"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func moved(from, to string) string { return "d1 address-changed " + from + ">" + to }

func TestAddresses(t *testing.T) {
	observe := func(observations ...model.Observation) func(*harness) {
		return func(h *harness) { h.observe(observations...) }
	}
	sweep := func(observations ...model.Observation) func(*harness) {
		return func(h *harness) { h.sweep(observations...) }
	}
	other := answered(macA, ipB)
	other.Interface = docker
	none := []string{}
	tests := []struct {
		name   string
		rounds []func(*harness)
		held   []string
		want   []string
	}{
		{"a new one replaces", []func(*harness){observe(answered(macA, ipB))},
			[]string{ipB}, []string{moved(ipA, ipB)}},
		{"a lingering cached entry keeps none", []func(*harness){
			sweep(answered(macA, ipB), neighbour(model.ReachCached, macA, ipA)),
		}, []string{ipB}, []string{moved(ipA, ipB)}},
		{"both in one round", []func(*harness){observe(answered(macA, ipA, ipB))},
			[]string{ipA, ipB}, none},
		{"on another interface", []func(*harness){observe(other)},
			[]string{ipA, ipB}, none},
		{"one comes back", []func(*harness){observe(answered(macA, ipB)), observe(answered(macA, ipA))},
			[]string{ipA, ipB}, []string{moved(ipA, ipB)}},
		{"a sweep settles it", []func(*harness){
			observe(answered(macA, ipB)), observe(answered(macA, ipA)), sweep(answered(macA, ipA)),
		}, []string{ipA}, []string{moved(ipA, ipB), moved(ipB, ipA)}},
		{"the neighbour table drops one", []func(*harness){
			observe(answered(macA, ipB)), observe(answered(macA, ipA)), observe(neighbour(model.ReachLost, "", ipB)),
		}, []string{ipA}, []string{moved(ipA, ipB), moved(ipB, ipA)}},
		{"the only one is kept", []func(*harness){observe(neighbour(model.ReachLost, "", ipA))},
			[]string{ipA}, none},
		{"a cached entry adds none", []func(*harness){observe(neighbour(model.ReachCached, macA, ipB))},
			[]string{ipA}, none},
		{"IPv6 is no change", []func(*harness){observe(answered(macA, ip6A)), observe(answered(macA, ip6B))},
			[]string{ipA, ip6A, ip6B}, none},
		{"a cached entry gives a first IPv6", []func(*harness){observe(neighbour(model.ReachCached, macA, ip6A))},
			[]string{ipA, ip6A}, none},
		{"IPv6 expires", []func(*harness){
			observe(answered(macA, ip6A)),
			func(h *harness) { h.later(25 * time.Hour); h.observe(answered(macA, ipA, ip6B)) },
		}, []string{ipA, ip6B}, none},
		{"another device takes a spare one", []func(*harness){
			observe(answered(macA, ipA, ipB)), observe(answered(macB, ipA)),
		}, []string{ipB}, []string{moved(ipA, ipB), "d2 joined"}},
		{"another device takes the only one", []func(*harness){observe(answered(macB, ipA))},
			[]string{ipA}, []string{"d2 joined"}},
		{"it moves and another takes over", []func(*harness){sweep(answered(macA, ipB), answered(macB, ipA))},
			[]string{ipB}, []string{moved(ipA, ipB), "d2 joined"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			h.sweep(answered(macA, ipA))
			h.newChanges()
			for _, round := range test.rounds {
				h.later(time.Minute)
				round(h)
			}
			expect(t, "addresses", current(h.device("d1")), test.held)
			expect(t, "changes", kinds(h.newChanges()), test.want)
		})
	}
}

func TestInterfacesOfThisMachine(t *testing.T) {
	h := newHarness(t)
	h.observe(own(macOwn, eth, ipOwn, ip6A, ip6B), own("", docker, "172.17.0.1"))
	h.newChanges()
	h.later(time.Minute)
	h.observe(own(macOwn, eth, ipOwn, ip6B))
	expect(t, "addresses", current(h.device("d1")), []string{ipOwn, "172.17.0.1", ip6B})

	// A laptop that moves to another network keeps none of the old address.
	h.later(time.Minute)
	h.observe(own(macOwn, eth, "10.0.0.7"))
	expect(t, "addresses", current(h.device("d1")), []string{"10.0.0.7", "172.17.0.1", ip6B})
	expect(t, "changes", kinds(h.newChanges()), []string{moved(ipOwn, "10.0.0.7")})
}

func TestOnlyTheLastPastAddressesAreKept(t *testing.T) {
	h := newHarness(t)
	for index := range maxPastAddresses + 5 {
		h.later(time.Minute)
		h.observe(answered(macA, fmt.Sprintf("10.0.0.%d", index+1)))
	}
	device := h.device("d1")
	expect(t, "addresses", len(device.Addresses), maxPastAddresses+1)
	expect(t, "current", device.Addresses[0].IP, fmt.Sprintf("10.0.0.%d", maxPastAddresses+5))
	expect(t, "latest past", device.Addresses[1].IP, fmt.Sprintf("10.0.0.%d", maxPastAddresses+4))
}

func TestComparingWhatIsNotAnAddress(t *testing.T) {
	expect(t, "order", compareIPs("a", "b"), -1)
	device := model.Device{Addresses: []model.Address{{IP: "bad", Current: true}, {IP: ipA, Current: true}}}
	expect(t, "addresses", len(currentIPs(device)), 1)
	r := &round{drafts: []*draft{{after: device}}}
	r.takeOver()
	expect(t, "kept", current(r.drafts[0].after), []string{"bad", ipA})
}
