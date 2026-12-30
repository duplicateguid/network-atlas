package listen

import (
	"context"
	"slices"

	"udit.ca/network-atlas/internal/model"
)

// maxBatch bounds how many observations wait for the Sink and how many it is
// given at once. A tool that fills it waits until the Sink catches up.
const maxBatch = 256

// delivery passes observations on to a Sink.
type delivery struct {
	sink model.Sink
	logf func(format string, arguments ...any)
	// lost counts the observations dropped since the Sink last took any.
	lost int
}

// deliver passes on what is seen until the channel is closed. What arrived while
// the Sink was busy goes to it together, since every call may read and write
// all the devices.
func (d *delivery) deliver(ctx context.Context, seen <-chan model.Observation) {
	for first := range seen {
		for _, batch := range batches(waiting(first, seen)) {
			d.observe(ctx, batch)
		}
	}
}

// observe hands over one batch. A failure is logged when it starts and when it
// ends, not for each event in between.
func (d *delivery) observe(ctx context.Context, batch []model.Observation) {
	if ctx.Err() != nil {
		return
	}
	err := d.sink.Observe(ctx, batch)
	switch {
	case err == nil && d.lost > 0:
		d.logf("storing works again, %d observations were lost", d.lost)
		d.lost = 0
	case err != nil && ctx.Err() == nil:
		if d.lost == 0 {
			d.logf("dropping what it hears until storing works again: %v", err)
		}
		d.lost += len(batch)
	}
}

// waiting returns the first observation and those that already wait behind it.
func waiting(first model.Observation, seen <-chan model.Observation) []model.Observation {
	result := []model.Observation{first}
	for len(result) < maxBatch {
		select {
		case next, open := <-seen:
			if !open {
				return result
			}
			result = append(result, next)
		default:
			return result
		}
	}
	return result
}

// batches splits observations so that no batch says two things of one device.
// A Merger folds a batch as if it were seen at one moment, and would miss that
// a device answered and then left, or that it moved to another address.
func batches(observations []model.Observation) [][]model.Observation {
	var result [][]model.Observation
	start := 0
	for index, one := range observations {
		if slices.ContainsFunc(observations[start:index], func(held model.Observation) bool { return differs(held, one) }) {
			result = append(result, observations[start:index])
			start = index
		}
	}
	return append(result, observations[start:])
}

// differs reports whether two observations share a MAC or an address and
// disagree on the rest of where the device is.
func differs(a, b model.Observation) bool {
	sameMAC := a.MAC == b.MAC
	sameAddresses := slices.Equal(a.Addresses, b.Addresses)
	if !sameAddresses && (!sameMAC || a.MAC == "") {
		return false
	}
	return !sameMAC || !sameAddresses || a.Reach != b.Reach
}
