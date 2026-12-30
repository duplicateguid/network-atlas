package server

import (
	"math"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	presenceBlockHours = 6
	listPresenceDays   = 7
	devicePresenceDays = 30
	onlineBlockHours   = 4
	onlineDays         = 7
)

// period is a run of equal blocks of time, the last of which holds "now". The
// blocks start at multiples of their length counted from midnight UTC, so the
// length must divide a day.
type period struct {
	start  time.Time
	length time.Duration
	blocks int
}

func periodEnding(now time.Time, blockHours, days int) period {
	length := time.Duration(blockHours) * time.Hour
	blocks := days * 24 / blockHours
	start := now.UTC().Truncate(length).Add(-time.Duration(blocks-1) * length)
	return period{start: start, length: length, blocks: blocks}
}

// index is the block holding a time, if the period holds it.
func (p period) index(at time.Time) (int, bool) {
	if at.Before(p.start) {
		return 0, false
	}
	index := int(at.Sub(p.start) / p.length)
	return index, index < p.blocks
}

// present reports whether a sighting shows that the device was there. A cached
// or lost neighbour entry does not.
func present(reach model.Reach) bool {
	return reach == model.ReachAnswered || reach == model.ReachAdvertised
}

// presenceOf marks the blocks in which the sightings of one device show it.
func presenceOf(p period, firstSeen time.Time, sightings []model.Sighting) model.Presence {
	blocks := make([]byte, p.blocks)
	for index := range blocks {
		blocks[index] = '0'
	}
	for _, sighting := range sightings {
		if index, held := p.index(sighting.At); held && present(sighting.Reach) {
			blocks[index] = '1'
		}
	}
	return model.Presence{
		Start: p.start, BlockHours: int(p.length / time.Hour), Blocks: string(blocks),
		Percent: percentSeen(p, firstSeen, blocks),
	}
}

// percentSeen is the share of seen blocks among those that end after the
// device was first seen.
func percentSeen(p period, firstSeen time.Time, blocks []byte) int {
	seen, total := 0, 0
	for index, block := range blocks {
		if !p.start.Add(p.length * time.Duration(index+1)).After(firstSeen) {
			continue
		}
		total++
		if block == '1' {
			seen++
		}
	}
	if total == 0 {
		return 0
	}
	return int(math.Round(100 * float64(seen) / float64(total)))
}

// onlineSeries is the most devices seen within one hour of each block.
func onlineSeries(now time.Time, sightings []model.Sighting) model.OnlineSeries {
	p := periodEnding(now, onlineBlockHours, onlineDays)
	hours := map[time.Time]map[string]bool{}
	for _, sighting := range sightings {
		if !present(sighting.Reach) {
			continue
		}
		hour := sighting.At.UTC().Truncate(time.Hour)
		if hours[hour] == nil {
			hours[hour] = map[string]bool{}
		}
		hours[hour][sighting.DeviceID] = true
	}
	counts := make([]int, p.blocks)
	for hour, devices := range hours {
		if index, held := p.index(hour); held {
			counts[index] = max(counts[index], len(devices))
		}
	}
	return model.OnlineSeries{Start: p.start, BlockHours: onlineBlockHours, Counts: counts}
}
