package identity

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// bindSeparator joins the bind addresses of a change of exposure.
const bindSeparator = ", "

// changesOf compares a device with how it was stored.
func (m *Merger) changesOf(ctx context.Context, r *round, d *draft) ([]model.Change, error) {
	at := cmp.Or(presenceOf(d.batch).last, r.at)
	base := describe(d.after, at)
	if d.before == nil {
		base.Kind, base.SeenBy = model.ChangeJoined, slices.Clone(d.after.LastSeenBy)
		return []model.Change{base}, nil
	}
	var changes []model.Change
	switch {
	case d.before.State == model.StateAway && d.after.State == model.StateOnline:
		back, err := m.cameBack(ctx, *d.before, base)
		if err != nil {
			return nil, err
		}
		changes = append(changes, back)
	case d.before.State == model.StateOnline && d.after.State == model.StateAway:
		away := base
		away.Kind = model.ChangeWentAway
		changes = append(changes, away)
	}
	if moved, ok := addressChange(d, base); ok {
		changes = append(changes, moved)
	}
	return append(changes, serviceChanges(d, base)...), nil
}

// describe starts a change about a device.
func describe(device model.Device, at time.Time) model.Change {
	address := currentAddress(device)
	return model.Change{
		At: at, DeviceID: device.ID, ThisMachine: device.ThisMachine, Address: address,
		DeviceName: cmp.Or(resolved(device.Facts, model.FieldName),
			resolved(device.Facts, model.FieldHostname), address, device.MAC),
		Vendor: resolved(device.Facts, model.FieldVendor),
	}
}

// currentAddress is the first address a device holds, which is an IPv4 one
// when it has any.
func currentAddress(device model.Device) string {
	for _, address := range device.Addresses {
		if address.Current {
			return address.IP
		}
	}
	return ""
}

// cameBack counts the time away from the change that recorded the leaving.
func (m *Merger) cameBack(ctx context.Context, before model.Device, change model.Change) (model.Change, error) {
	left, err := m.store.Changes(ctx, model.ChangeFilter{
		DeviceID: before.ID, Kinds: []model.ChangeKind{model.ChangeWentAway}, Limit: 1,
	})
	if err != nil {
		return model.Change{}, err
	}
	since := before.LastSeen
	if len(left) > 0 {
		since = left[0].At
	}
	change.Kind = model.ChangeCameBack
	change.AwaySeconds = max(0, int64(change.At.Sub(since)/time.Second))
	return change, nil
}

// addressChange reports an IPv4 address that another one replaced.
func addressChange(d *draft, change model.Change) (model.Change, bool) {
	var old, held []model.Address
	for _, address := range d.after.Addresses {
		was := indexOfAddress(d.before.Addresses, address.IP)
		switch {
		case address.Family != model.FamilyIPv4:
		case address.Current:
			held = append(held, address)
		case was >= 0 && d.before.Addresses[was].Current:
			old = append(old, address)
		}
	}
	if len(old) == 0 || len(held) == 0 {
		return change, false
	}
	// The one that is new to the device, or else the last seen, is where it went.
	to := slices.MaxFunc(held, func(a, b model.Address) int {
		return cmp.Or(
			cmp.Compare(boolRank(d.heldBefore(a.IP)), boolRank(d.heldBefore(b.IP))),
			a.LastSeen.Compare(b.LastSeen),
		)
	})
	change.Kind, change.From, change.To, change.Address = model.ChangeAddressChanged, old[0].IP, to.IP, to.IP
	return change, true
}

// serviceChanges reports what a device offers now that it did not, and the other
// way around.
func serviceChanges(d *draft, base model.Change) []model.Change {
	var changes []model.Change
	add := func(kind model.ChangeKind, service model.Service) {
		change := base
		change.Kind, change.Service = kind, &service
		changes = append(changes, change)
	}
	for _, service := range d.after.Services {
		index := indexOfService(d.before.Services, identifyService(service))
		switch {
		case index < 0:
			if !expected(d, base.At, service) {
				add(model.ChangeServiceAdded, service)
			}
		case d.after.ThisMachine && exposureMoved(d.before.Services[index].Exposure, service.Exposure):
			add(model.ChangeServiceExposure, service)
			last := &changes[len(changes)-1]
			last.From = strings.Join(d.before.Services[index].Binds, bindSeparator)
			last.To = strings.Join(service.Binds, bindSeparator)
		}
	}
	for _, service := range d.before.Services {
		if indexOfService(d.after.Services, identifyService(service)) < 0 {
			add(model.ChangeServiceRemoved, service)
		}
	}
	return changes
}

// expected reports whether a service that was not stored is no news.
func expected(d *draft, at time.Time, service model.Service) bool {
	if d.inherited[identifyService(service)] || at.Sub(d.before.FirstSeen) < model.NewWindow {
		return true
	}
	return service.Source == model.SourceSockets &&
		!slices.ContainsFunc(d.before.Services, func(held model.Service) bool {
			return held.Source == model.SourceSockets
		})
}

// exposureMoved reports a move between loopback and the network.
func exposureMoved(from, to model.Exposure) bool {
	return from != to && from != model.ExposureUnknown && to != model.ExposureUnknown
}
