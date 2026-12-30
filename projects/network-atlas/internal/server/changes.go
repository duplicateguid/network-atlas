package server

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	rangeParameter = "range"
	// sweepMargin is how long before a comparison a sweep may have started and
	// still finish inside it.
	sweepMargin = time.Hour
)

var rangeDurations = map[model.ChangeRange]time.Duration{
	model.RangeDay:   24 * time.Hour,
	model.RangeWeek:  7 * 24 * time.Hour,
	model.RangeMonth: 30 * 24 * time.Hour,
}

func (h *handler) changeRoutes(mux *http.ServeMux) {
	mux.HandleFunc(getRoute+apiPrefix+"changes", respond(h, h.changes))
}

// changes answers GET /api/changes.
func (h *handler) changes(r *http.Request) (model.ChangesResponse, error) {
	ctx, now := r.Context(), h.now()
	response := model.ChangesResponse{Range: cmp.Or(model.ChangeRange(r.URL.Query().Get(rangeParameter)), model.RangeDay)}
	length, known := rangeDurations[response.Range]
	if !known {
		return response, fmt.Errorf("unknown range %q: %w", response.Range, model.ErrInvalid)
	}
	var err error
	if err = h.compareSweeps(ctx, now, length, &response); err != nil {
		return response, err
	}
	devices, err := h.backend.Store.Devices(ctx)
	if err != nil {
		return response, err
	}
	response.Attention = attention(devices, now)
	online := periodEnding(now, onlineBlockHours, onlineDays)
	sightings, err := h.backend.Store.Sightings(ctx, model.SightingFilter{Since: online.start})
	if err != nil {
		return response, err
	}
	response.Online = onlineSeries(now, sightings)
	response.Network, err = h.networkStatus(ctx, now)
	return response, err
}

// compareSweeps fills the feed and the comparison of a range. The comparison
// ends at the last successful sweep, or now when there is none.
func (h *handler) compareSweeps(ctx context.Context, now time.Time, length time.Duration, response *model.ChangesResponse) error {
	to, err := h.lastSweepFinish(ctx, now)
	if err != nil {
		return err
	}
	runs, err := h.backend.Store.ScanRuns(ctx, model.ScanFilter{Tier: model.TierSweep, Since: to.Add(-length - sweepMargin)})
	if err != nil {
		return err
	}
	finished := finishTimes(runs)
	since := now.Add(-length)
	from := to.Add(-length)
	// The comparison can start before the feed does.
	earliest := since
	if from.Before(earliest) {
		earliest = from
	}
	changes, err := h.feed(ctx, earliest)
	if err != nil {
		return err
	}
	response.Comparison = comparison(from, to, finished, changes)
	response.Changes = slices.DeleteFunc(slices.Clone(changes), func(change model.Change) bool { return change.At.Before(since) })
	return nil
}

// lastSweepFinish is when the newest successful sweep finished, however long
// ago, or now when there is none. It reads every sweep only when none of the
// newest ones succeeded.
func (h *handler) lastSweepFinish(ctx context.Context, now time.Time) (time.Time, error) {
	for _, limit := range []int{recentRunLimit, 0} {
		runs, err := h.backend.Store.ScanRuns(ctx, model.ScanFilter{Tier: model.TierSweep, Limit: limit})
		if err != nil {
			return time.Time{}, err
		}
		if finished := finishTimes(runs); len(finished) > 0 {
			return finished[len(finished)-1], nil
		}
	}
	return now.UTC(), nil
}

// finishTimes are when the successful runs finished, oldest first.
func finishTimes(runs []model.ScanRun) []time.Time {
	var times []time.Time
	for _, run := range runs {
		if run.Status == model.ScanOK {
			times = append(times, run.FinishedAt)
		}
	}
	slices.SortFunc(times, time.Time.Compare)
	return times
}

// comparison counts the sweeps and changes after from, up to to. A change
// belongs to the first sweep that finishes at or after it.
func comparison(from, to time.Time, finished []time.Time, changes []model.Change) model.Comparison {
	result := model.Comparison{From: from, To: to}
	within := func(at time.Time) bool { return at.After(from) && !at.After(to) }
	for _, at := range finished {
		if within(at) {
			result.Sweeps++
		}
	}
	changed := map[int]bool{}
	for _, change := range changes {
		if !within(change.At) {
			continue
		}
		result.Changes++
		if index, _ := slices.BinarySearchFunc(finished, change.At, time.Time.Compare); index < len(finished) {
			changed[index] = true
		}
	}
	result.SweepsWithChanges = len(changed)
	return result
}

// attention lists the devices that need a look: new and unidentified ones
// first, then ones with a private MAC that the user has not marked as known.
func attention(devices []model.Device, now time.Time) []model.Attention {
	result := []model.Attention{}
	var private []model.Attention
	for _, device := range devices {
		item := model.Attention{DeviceID: device.ID, DeviceName: displayName(device)}
		switch {
		case isNew(device, now) && isUnidentified(device):
			item.Reason = model.AttentionNewUnidentified
			result = append(result, item)
		case needsPrivateMACLook(device, now):
			item.Reason = model.AttentionPrivateMAC
			private = append(private, item)
		}
	}
	return append(result, private...)
}

func needsPrivateMACLook(device model.Device, now time.Time) bool {
	present := device.State == model.StateOnline || awayRecently(device, now)
	return device.PrivateMAC && !device.Known && !device.ThisMachine && present
}

// displayName is what a device is called, as the Store names it in changes.
func displayName(device model.Device) string {
	current := ""
	if index := slices.IndexFunc(device.Addresses, func(address model.Address) bool { return address.Current }); index >= 0 {
		current = device.Addresses[index].IP
	}
	return cmp.Or(device.Name, device.Hostname, current, device.MAC)
}
