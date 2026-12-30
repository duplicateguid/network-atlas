package identity

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// listenBucket is what the times of listen sightings are rounded down to.
const listenBucket = 10 * time.Minute

// localDataFile names the user, so it is never kept as evidence.
const localDataFile = "metadata.txt"

// update turns a folded round into what the Store is to write.
func (m *Merger) update(ctx context.Context, r *round) (model.Update, error) {
	update := model.Update{Evidence: map[string][]model.Evidence{}, Merged: maps.Clone(r.merged)}
	for _, d := range r.records(func(*draft) bool { return true }) {
		if len(d.batch) > 0 || d.survivor {
			m.classify(d)
		}
		update.Sightings = append(update.Sightings, sightingsOf(d)...)
		if evidence := evidenceOf(d); len(evidence) > 0 {
			update.Evidence[d.after.ID] = evidence
		}
		if d.before != nil && !d.survivor && sameDiscovered(*d.before, d.after) {
			continue
		}
		changes, err := m.changesOf(ctx, r, d)
		if err != nil {
			return model.Update{}, err
		}
		update.Devices = append(update.Devices, d.after)
		update.Changes = append(update.Changes, changes...)
	}
	return update, nil
}

// classify adds the derived facts and labels, and hashes the outcome.
func (m *Merger) classify(d *draft) {
	classified := m.classifier.Classify(cloneDevice(d.after))
	d.after.Facts, d.after.Services = classified.Facts, classified.Services
	d.after.EvidenceHash = evidenceHash(d.after)
}

// sameDiscovered reports whether a round left a device as it was stored. Fact
// IDs are the Store's, and the order of facts and services carries nothing.
func sameDiscovered(a, b model.Device) bool {
	return reflect.DeepEqual(normalized(a), normalized(b))
}

func normalized(device model.Device) model.Device {
	device = cloneDevice(device)
	for index := range device.Facts {
		device.Facts[index].ID = ""
	}
	slices.SortStableFunc(device.Facts, func(a, b model.Fact) int {
		return strings.Compare(factKey(a), factKey(b))
	})
	slices.SortStableFunc(device.Services, func(a, b model.Service) int {
		return strings.Compare(serviceKey(a), serviceKey(b))
	})
	device.LastSeenBy = nilWhenEmpty(device.LastSeenBy)
	device.Addresses = nilWhenEmpty(device.Addresses)
	device.Services = nilWhenEmpty(device.Services)
	device.Facts = nilWhenEmpty(device.Facts)
	device.Peripherals = nilWhenEmpty(device.Peripherals)
	return device
}

func nilWhenEmpty[T any](list []T) []T {
	if len(list) == 0 {
		return nil
	}
	return list
}

func factKey(fact model.Fact) string {
	return strings.Join([]string{string(fact.Field), fact.Source, string(fact.Level), strconv.Itoa(fact.Port)}, "\x00")
}

func serviceKey(service model.Service) string {
	return strings.Join([]string{service.Name, service.Protocol, strconv.Itoa(service.Port)}, "\x00")
}

// sightingsOf records where and by what a device was seen present.
func sightingsOf(d *draft) []model.Sighting {
	var result []model.Sighting
	recorded := map[model.Sighting]bool{}
	for _, one := range d.batch {
		if !one.present() {
			continue
		}
		at := one.ObservedAt
		if one.Tier == model.TierListen {
			at = at.Truncate(listenBucket)
		}
		for _, address := range sightedAt(one) {
			sighting := model.Sighting{
				DeviceID: d.after.ID, At: at, Tier: one.Tier, Source: one.Source, Address: address,
			}
			if recorded[sighting] {
				continue
			}
			recorded[sighting] = true
			sighting.Reach = one.Reach
			result = append(result, sighting)
		}
	}
	return result
}

// sightedAt is the addresses of a sighting, or one empty one without any.
func sightedAt(one *observation) []string {
	if len(one.ips) == 0 {
		return []string{""}
	}
	result := make([]string, len(one.ips))
	for index, ip := range one.ips {
		result[index] = ip.String()
	}
	return result
}

// evidenceOf joins the raw text of a batch by source.
func evidenceOf(d *draft) []model.Evidence {
	var result []model.Evidence
	for _, one := range d.batch {
		if one.Evidence == nil {
			continue
		}
		evidence := *one.Evidence
		if evidence.Source == "" {
			evidence.Source = one.Source
		}
		if evidence.Source == model.SourceMetadata || strings.HasSuffix(evidence.SourceFile, localDataFile) {
			continue
		}
		if evidence.Tier == "" {
			evidence.Tier = one.Tier
		}
		if evidence.ObservedAt.IsZero() {
			evidence.ObservedAt = one.ObservedAt
		}
		index := slices.IndexFunc(result, func(held model.Evidence) bool { return held.Source == evidence.Source })
		if index < 0 {
			result = append(result, evidence)
			continue
		}
		evidence.Text = joinTexts(result[index].Text, evidence.Text)
		result[index] = evidence
	}
	return result
}

func joinTexts(held, more string) string {
	if strings.Contains(held, more) {
		return held
	}
	return strings.TrimSuffix(held, "\n") + "\n" + more
}
