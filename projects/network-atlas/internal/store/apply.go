package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// Apply writes an Update in one transaction. The rows of the update that name a
// merged device go to its survivor. An update that names a device which is
// neither stored nor in update.Devices fails whole with ErrNotFound, and one that
// gives two devices the same MAC address with ErrInvalid.
//
// A returned change carries the device's current name and vendor, as Changes
// does.
func (s *Store) Apply(ctx context.Context, update model.Update) ([]model.Change, error) {
	var changes []model.Change
	err := s.update(ctx, func(ctx context.Context, tx *sql.Tx) (err error) {
		changes, err = s.applyUpdate(ctx, tx, update)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("apply an update: %w", err)
	}
	s.scrub(ctx)
	return changes, nil
}

func (s *Store) applyUpdate(ctx context.Context, tx *sql.Tx, update model.Update) ([]model.Change, error) {
	target, err := survivors(update.Merged)
	if err != nil {
		return nil, err
	}
	if err := saveDevices(ctx, tx, update, target); err != nil {
		return nil, err
	}
	if err := mergeDevices(ctx, tx, update, target); err != nil {
		return nil, err
	}
	if len(target) > 0 {
		// A merged device takes the rows its survivor already had with it.
		s.scrubPending.Store(true)
	}
	if err := s.saveEvidence(ctx, tx, update.Evidence, target); err != nil {
		return nil, err
	}
	if err := saveSightings(ctx, tx, update.Sightings, target); err != nil {
		return nil, err
	}
	changes, err := recordChanges(ctx, tx, update.Changes, target)
	if err != nil {
		return nil, err
	}
	return changes, s.expire(ctx, tx)
}

// saveDevices writes the discovered state of every device that is not merged
// into another. All their MAC addresses are released first, so that one can pass
// from one device to another within an update.
func saveDevices(ctx context.Context, tx *sql.Tx, update model.Update, target redirects) error {
	release := func(id string) error {
		_, err := tx.ExecContext(ctx, "UPDATE devices SET mac = '' WHERE id = ?", id)
		return err
	}
	for id := range update.Merged {
		if err := release(id); err != nil {
			return err
		}
	}
	for _, device := range update.Devices {
		if device.ID == "" {
			return invalid("a device has no ID")
		}
		if err := release(device.ID); err != nil {
			return err
		}
	}
	for _, device := range update.Devices {
		if target.of(device.ID) != device.ID {
			continue
		}
		if err := saveDevice(ctx, tx, device); err != nil {
			return aboutDevice(device.ID, err)
		}
	}
	return nil
}

func saveDevice(ctx context.Context, tx *sql.Tx, device model.Device) error {
	lastSeenBy, err := jsonValue(device.LastSeenBy)
	if err != nil {
		return err
	}
	peripherals, err := jsonValue(device.Peripherals)
	if err != nil {
		return err
	}
	// Known is left out: only the user sets it.
	_, err = tx.ExecContext(ctx, `INSERT INTO devices (id, mac, private_mac, this_machine, gateway, state, reach,
			first_seen, last_seen, last_seen_by_json, peripherals_json, missed_sweeps, evidence_hash)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET mac = excluded.mac, private_mac = excluded.private_mac,
			this_machine = excluded.this_machine, gateway = excluded.gateway, state = excluded.state,
			reach = excluded.reach, first_seen = excluded.first_seen, last_seen = excluded.last_seen,
			last_seen_by_json = excluded.last_seen_by_json, peripherals_json = excluded.peripherals_json,
			missed_sweeps = excluded.missed_sweeps, evidence_hash = excluded.evidence_hash`,
		device.ID, device.MAC, device.PrivateMAC, device.ThisMachine, device.Gateway, device.State, device.Reach,
		nanos(device.FirstSeen), nanos(device.LastSeen), lastSeenBy, peripherals, device.MissedSweeps,
		device.EvidenceHash)
	if err != nil {
		return err
	}
	if err := replaceAddresses(ctx, tx, device); err != nil {
		return err
	}
	if err := replaceServices(ctx, tx, device); err != nil {
		return err
	}
	return replaceDiscoveredFacts(ctx, tx, device)
}

func replaceAddresses(ctx context.Context, tx *sql.Tx, device model.Device) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM addresses WHERE device_id = ?", device.ID); err != nil {
		return err
	}
	for position, address := range device.Addresses {
		_, err := tx.ExecContext(ctx, `INSERT INTO addresses
			(device_id, position, ip, family, interface, current, first_seen, last_seen)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			device.ID, position, address.IP, address.Family, address.Interface, address.Current,
			nanos(address.FirstSeen), nanos(address.LastSeen))
		if err != nil {
			return err
		}
	}
	return nil
}

func replaceServices(ctx context.Context, tx *sql.Tx, device model.Device) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM services WHERE device_id = ?", device.ID); err != nil {
		return err
	}
	type identity struct {
		name, protocol string
		port           int
	}
	services := latest(device.Services,
		func(service model.Service) identity { return identity{service.Name, service.Protocol, service.Port} },
		func(service model.Service) time.Time { return service.LastSeen })
	for position, service := range services {
		binds, err := jsonValue(service.Binds)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO services (device_id, position, name, instance, label, protocol,
			port, source, exposure, binds_json, process, first_seen, last_seen)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			device.ID, position, service.Name, service.Instance, service.Label, service.Protocol, service.Port,
			service.Source, service.Exposure, binds, service.Process, nanos(service.FirstSeen), nanos(service.LastSeen))
		if err != nil {
			return err
		}
	}
	return nil
}

// saveSightings stores each sighting once. One that is already stored is left as
// it is, so importing a run again adds none.
func saveSightings(ctx context.Context, tx *sql.Tx, sightings []model.Sighting, target redirects) error {
	for _, sighting := range sightings {
		_, err := tx.ExecContext(ctx, `INSERT INTO sightings (device_id, at, tier, source, address, reach)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (device_id, at, tier, source, address) DO NOTHING`,
			target.of(sighting.DeviceID), nanos(sighting.At), sighting.Tier, sighting.Source, sighting.Address,
			sighting.Reach)
		if err != nil {
			return fmt.Errorf("sighting of %q: %w", sighting.DeviceID, err)
		}
	}
	return nil
}

func recordChanges(
	ctx context.Context, tx *sql.Tx, changes []model.Change, target redirects,
) ([]model.Change, error) {
	recorded := make([]model.Change, 0, len(changes))
	devices := map[string]model.Device{}
	for _, change := range changes {
		change.DeviceID = target.of(change.DeviceID)
		device, loaded := devices[change.DeviceID]
		if !loaded {
			var err error
			if device, err = loadDevice(ctx, tx, change.DeviceID); err != nil {
				return nil, err
			}
			devices[change.DeviceID] = device
		}
		describe(&change, device)
		if err := insertChange(ctx, tx, &change); err != nil {
			return nil, err
		}
		recorded = append(recorded, change)
	}
	return recorded, nil
}
