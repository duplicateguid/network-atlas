package schedule

import (
	"time"

	"udit.ca/network-atlas/internal/config"
	"udit.ca/network-atlas/internal/model"
)

// timetable says when the tiers run.
type timetable struct {
	interval     time.Duration // zero: sweep only on request
	daily        bool          // false: inventory only on request
	hour, minute int
}

func newTimetable(settings model.ScheduleSettings) (timetable, error) {
	scan, err := config.ScanFromSettings(settings)
	if err != nil {
		return timetable{}, err
	}
	table := timetable{interval: scan.SweepInterval}
	if scan.InventoryAt == "" {
		return table, nil
	}
	table.daily = true
	table.hour, table.minute, err = config.ParseTimeOfDay(scan.InventoryAt)
	return table, err
}

// after returns the first time after a moment that a tier is due, or zero when
// it runs only on request.
func (t timetable) after(tier model.Tier, moment time.Time) time.Time {
	switch tier {
	case model.TierSweep:
		if t.interval > 0 {
			return moment.Add(t.interval)
		}
	case model.TierInventory:
		if t.daily {
			return t.nextTimeOfDay(moment)
		}
	case model.TierListen: // not scheduled
	}
	return time.Time{}
}

// nextTimeOfDay works in the location of moment. Where the clocks skip the time
// of day, time.Date can name an earlier day than the one asked for, so each
// candidate is checked against moment.
func (t timetable) nextTimeOfDay(moment time.Time) time.Time {
	year, month, day := moment.Date()
	for offset := 0; ; offset++ {
		due := time.Date(year, month, day+offset, t.hour, t.minute, 0, 0, moment.Location())
		if due.After(moment) {
			return due
		}
	}
}

// earlier returns the earlier of two times, where zero is never.
func earlier(a, b time.Time) time.Time {
	if a.IsZero() || (!b.IsZero() && b.Before(a)) {
		return b
	}
	return a
}

// wallNow is the wall clock without its monotonic reading, which stands still
// while the machine is suspended.
func wallNow() time.Time { return time.Now().Round(0) }
