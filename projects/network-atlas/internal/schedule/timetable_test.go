package schedule

import (
	"testing"
	"time"
	_ "time/tzdata" // the test needs a real zone on any machine

	"udit.ca/network-atlas/internal/model"
)

func TestNextInventory(t *testing.T) {
	// UTC-5, as a zone that needs no time zone database.
	zone := time.FixedZone("test", -5*60*60)
	table := timetable{daily: true, hour: 6}
	for name, test := range map[string]struct{ moment, want time.Time }{
		"later today":   {time.Date(2026, 12, 29, 5, 59, 59, 0, zone), time.Date(2026, 12, 29, 6, 0, 0, 0, zone)},
		"at that time":  {time.Date(2026, 12, 29, 6, 0, 0, 0, zone), time.Date(2026, 12, 30, 6, 0, 0, 0, zone)},
		"over new year": {time.Date(2026, 12, 31, 7, 0, 0, 0, zone), time.Date(2027, 1, 1, 6, 0, 0, 0, zone)},
	} {
		if got := table.after(model.TierInventory, test.moment); !got.Equal(test.want) {
			t.Errorf("%s: got %s, want %s", name, got, test.want)
		}
	}
	if got := table.after(model.TierListen, time.Now()); !got.IsZero() {
		t.Errorf("the listen tier is due at %s", got)
	}
}

// Cuba's clocks jump from 00:00 to 01:00 on 2026-03-08, and time.Date puts the
// missing midnight at 23:00 the day before.
func TestNextInventoryWhereMidnightIsSkipped(t *testing.T) {
	zone, err := time.LoadLocation("America/Havana")
	if err != nil {
		t.Fatal(err)
	}
	moment := time.Date(2026, 3, 7, 23, 0, 0, 0, zone)
	want := time.Date(2026, 3, 9, 0, 0, 0, 0, zone)
	if got := (timetable{daily: true}).after(model.TierInventory, moment); !got.Equal(want) {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// Timers stand still while the machine is suspended, so the schedule must look
// at the wall clock again soon, however far off the next run is.
func TestWaitIsBounded(t *testing.T) {
	h := newHarness(t)
	h.tiers[model.TierSweep].next = wallNow().Add(6 * time.Hour)
	if wait := h.untilNext(); wait != maxWait {
		t.Fatalf("waits %s, want %s", wait, maxWait)
	}
}

// A monotonic reading would make comparisons ignore the time spent suspended.
func TestWallNowHasNoMonotonicReading(t *testing.T) {
	// == also compares the monotonic reading, which Round(0) strips.
	if now := wallNow(); now != now.Round(0) {
		t.Fatalf("%s has a monotonic reading", now)
	}
}

func TestFirstDue(t *testing.T) {
	zone := time.FixedZone("test", -5*60*60)
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, zone)
	table := timetable{interval: interval, daily: true, hour: 6}
	for name, test := range map[string]struct {
		table timetable
		tier  model.Tier
		last  time.Time
		want  time.Time
	}{
		"only on request": {tier: model.TierSweep, last: now},
		"never ran":       {table: table, tier: model.TierInventory, want: now},
		// 10:30 UTC is 05:30 here, so today's 06:00 was missed.
		"missed today": {
			table: table, tier: model.TierInventory,
			last: time.Date(2026, 12, 29, 10, 30, 0, 0, time.UTC), want: time.Date(2026, 12, 29, 6, 0, 0, 0, zone),
		},
		"ran today": {
			table: table, tier: model.TierInventory,
			last: time.Date(2026, 12, 29, 11, 0, 0, 0, time.UTC), want: time.Date(2026, 12, 30, 6, 0, 0, 0, zone),
		},
		"clock was set back": {table: table, tier: model.TierSweep, last: now.Add(48 * time.Hour), want: now.Add(interval)},
	} {
		if got := firstDue(test.table, test.tier, test.last, now); !got.Equal(test.want) {
			t.Errorf("%s: got %s, want %s", name, got, test.want)
		}
	}
}

func TestClockSetBackWhileWaiting(t *testing.T) {
	h := newHarness(t)
	h.table = timetable{interval: interval}
	h.tiers[model.TierSweep].next = wallNow().Add(48 * time.Hour)
	if h.isDue(model.TierSweep) {
		t.Fatal("due at once")
	}
	if next := h.tiers[model.TierSweep].next; next.After(wallNow().Add(interval)) {
		t.Fatalf("still waiting until %s", next)
	}
}
