package schedule

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func TestOnlyApprovedSubnetsAreProbed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		defer h.follow(t)()
		pass(interval)
		for _, request := range h.runner.ran(model.TierSweep) {
			if len(request.Subnets) != 1 || request.Subnets[0].CIDR != homeSubnet || !request.Subnets[0].Approved {
				t.Fatalf("unexpected subnets: %+v", request.Subnets)
			}
		}
		if got := strings.Count(h.log.String(), guestSubnet); got != 1 {
			t.Fatalf("the waiting subnet was logged %d times: %s", got, h.log)
		}
		// An approval counts from the next run, without a Reload.
		h.settings.set(func(s *fakeSettings) { s.value.ApprovedSubnets = []string{homeSubnet, "192.168.60.1/24"} })
		pass(interval)
		if last := h.runner.ran(model.TierSweep)[2]; len(last.Subnets) != 2 {
			t.Fatalf("unexpected subnets: %+v", last.Subnets)
		}
	})
}

func TestSubnets(t *testing.T) {
	h := newHarness(t)
	// Whatever the source says, only the settings approve, and nothing public
	// is listed.
	h.subnets.subnets = []model.Subnet{
		{CIDR: "192.168.50.7/24", Interface: "eth0"},
		{CIDR: guestSubnet, Interface: "wlan0", Approved: true},
		{CIDR: "192.0.2.0/24", Interface: "eth1", Approved: true},
		{CIDR: "nonsense"},
	}
	h.settings.value.ApprovedSubnets = []string{homeSubnet, "192.0.2.0/24"}
	got, err := h.Subnets(t.Context())
	want := []model.Subnet{
		{CIDR: homeSubnet, Interface: "eth0", Approved: true},
		{CIDR: guestSubnet, Interface: "wlan0"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if h.approved(nil) == nil {
		t.Fatal("no approved subnets should be an empty list")
	}
	h.settings.err = errTest
	if _, err := h.Subnets(t.Context()); !errors.Is(err, errTest) {
		t.Fatalf("settings failure: %v", err)
	}
}

func TestTiersFromEarlierRuns(t *testing.T) {
	h := newHarness(t)
	at := time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC)
	for index, run := range []model.ScanRun{
		{Status: model.ScanRunning},
		{Status: model.ScanCancelled, DurationMS: 1},
		{Status: model.ScanFailed, DurationMS: 2},
		{Status: model.ScanOK, DurationMS: 14_000},
		{Status: model.ScanOK, DurationMS: 90_000},
		{Status: model.ScanOK, DurationMS: 13_000},
		{Status: model.ScanOK, DurationMS: 1, Trigger: model.TriggerImport},
	} {
		run.ID, run.Tier, run.StartedAt = string(rune('a'+index)), model.TierSweep, at.Add(-time.Duration(index)*time.Hour)
		h.store.runs = append(h.store.runs, run)
	}
	want := model.TierStatus{
		Tier: model.TierSweep, LastAt: at.Add(-2 * time.Hour), LastDurationMS: 2, TypicalDurationMS: 14_000,
	}
	if got := h.status(t, model.TierSweep); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if got := h.status(t, model.TierInventory); got != (model.TierStatus{Tier: model.TierInventory}) {
		t.Fatalf("a tier that never ran: %+v", got)
	}
	h.store.fail(nil, errTest)
	if _, err := h.Tiers(t.Context()); !errors.Is(err, errTest) {
		t.Fatalf("store failure: %v", err)
	}
}
