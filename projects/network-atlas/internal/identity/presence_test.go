package identity

import (
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func TestMissedSweeps(t *testing.T) {
	const quarter = 15 * time.Minute
	away := []string{"d1 went-away"}
	tests := []struct {
		name   string
		rounds []func(*harness)
		state  model.State
		reach  model.Reach
		missed int
		want   []string
	}{
		{"one miss", []func(*harness){missing}, model.StateOnline, model.ReachAnswered, 1, []string{}},
		{"two misses", []func(*harness){missing, missing}, model.StateAway, model.ReachLost, 2, away},
		{"more misses", []func(*harness){missing, missing, missing}, model.StateAway, model.ReachLost, 2, away},
		{"a cached entry", []func(*harness){cached, cached}, model.StateAway, model.ReachCached, 2, away},
		{"a lost entry", []func(*harness){lost, missing}, model.StateAway, model.ReachLost, 2, away},
		{"seen between", []func(*harness){missing, replies, missing}, model.StateOnline, model.ReachAnswered, 1, []string{}},
		{"heard between", []func(*harness){missing, advertises, missing}, model.StateOnline, model.ReachAdvertised, 1, []string{}},
		{"not a sweep", []func(*harness){
			func(h *harness) { h.observe(answered(macB, ipB)) },
			func(h *harness) { h.observe(neighbour(model.ReachLost, "", ipA)) },
		}, model.StateOnline, model.ReachAnswered, 0, []string{"d2 joined"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			h.sweep(answered(macA, ipA))
			h.newChanges()
			for _, round := range test.rounds {
				h.later(quarter)
				round(h)
			}
			device := h.device("d1")
			expect(t, "state", device.State, test.state)
			expect(t, "reach", device.Reach, test.reach)
			expect(t, "missed", device.MissedSweeps, test.missed)
			expect(t, "changes", kinds(h.newChanges()), test.want)
		})
	}
}

func missing(h *harness)    { h.sweep() }
func replies(h *harness)    { h.sweep(answered(macA, ipA)) }
func advertises(h *harness) { h.observe(heard(macA, ipA)) }
func cached(h *harness)     { h.sweep(neighbour(model.ReachCached, macA, ipA)) }
func lost(h *harness)       { h.sweep(neighbour(model.ReachLost, "", ipA)) }

func TestDevicesThatASweepCannotMiss(t *testing.T) {
	h := newHarness(t)
	h.observe(own(macOwn, eth, ipOwn))
	h.observe(answered(macA, "10.0.0.5"))
	h.newChanges()
	h.sweep()
	h.sweep()
	expect(t, "this machine", h.device("d1").State, model.StateOnline)
	expect(t, "off the subnet", h.device("d2").MissedSweeps, 0)
	expect(t, "changes", kinds(h.newChanges()), []string{})
}

func TestComingBack(t *testing.T) {
	tests := []struct {
		name    string
		forget  bool // the change that recorded the leaving
		seconds int64
	}{
		{"since it left", false, 3600},
		{"since it was last seen", true, 3600 + 30*60},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			h.sweep(answered(macA, ipA))
			h.later(15 * time.Minute)
			h.sweep()
			h.later(15 * time.Minute)
			h.sweep()
			if test.forget {
				h.store.changes = nil
			}
			h.read = len(h.store.changes)
			h.later(time.Hour)
			h.observe(heard(macA, ipA))

			changes := h.newChanges()
			expect(t, "changes", kinds(changes), []string{"d1 came-back"})
			expect(t, "seconds", changes[0].AwaySeconds, test.seconds)
			device := h.device("d1")
			expect(t, "state", device.State, model.StateOnline)
			expect(t, "missed", device.MissedSweeps, 0)
		})
	}
}

func TestAnImportedRunLeavesThePresentAlone(t *testing.T) {
	h := newHarness(t)
	h.sweep(answered(macA, ipA), answered(macB, ipB))
	h.newChanges()

	old := start.Add(-48 * time.Hour)
	past := serving(answered(macA, ipC), ipp)
	past.ObservedAt, past.Gateway = old, true
	h.sweep(past)

	device := h.device("d1")
	expect(t, "first seen", device.FirstSeen, old)
	expect(t, "last seen", device.LastSeen, start)
	expect(t, "addresses", current(device), []string{ipA})
	expect(t, "history", len(device.Addresses), 2)
	expect(t, "services", len(device.Services), 0)
	expect(t, "gateway", device.Gateway, false)
	expect(t, "not missed", h.device("d2").MissedSweeps, 0)
	expect(t, "changes", kinds(h.newChanges()), []string{})
}

func TestTheGatewayMoves(t *testing.T) {
	gateway := func(mac, ip string) model.Observation {
		observation := answered(mac, ip)
		observation.Gateway = true
		return observation
	}
	h := newHarness(t)
	h.sweep(gateway(macA, ipA), answered(macB, ipB))
	h.sweep(answered(macA, ipA), answered(macB, ipB))
	expect(t, "unnamed keeps it", h.device("d1").Gateway, true)

	h.sweep(answered(macA, ipA), gateway(macB, ipB))
	expect(t, "old", h.device("d1").Gateway, false)
	expect(t, "new", h.device("d2").Gateway, true)
}
