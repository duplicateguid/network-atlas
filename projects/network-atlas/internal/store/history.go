package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// Changes returns the newest first. Since and Until are both included. A device
// that is unknown, or was forgotten, is not an error: its changes are still
// here.
func (s *Store) Changes(ctx context.Context, filter model.ChangeFilter) ([]model.Change, error) {
	var where conditions
	where.add(filter.DeviceID != "", ofDevice, filter.DeviceID)
	where.add(!filter.Since.IsZero(), atSince, nanos(filter.Since))
	where.add(!filter.Until.IsZero(), atUntil, nanos(filter.Until))
	kinds := make([]any, len(filter.Kinds))
	for index, kind := range filter.Kinds {
		kinds[index] = kind
	}
	where.add(len(kinds) > 0, "kind IN ("+placeholders(len(kinds))+")", kinds...)

	var changes []model.Change
	err := s.view(ctx, func(ctx context.Context, tx *sql.Tx) (err error) {
		changes, err = collect(ctx, tx, scanChange, `SELECT id, at, kind, device_id, device_name, this_machine,
			vendor, address, seen_by_json, field, from_value, to_value, service_json, away_seconds
			FROM changes`+where.where()+" ORDER BY at DESC, id DESC"+limitClause(filter.Limit), where.args...)
		if err != nil {
			return err
		}
		return describeAll(ctx, tx, changes, filter.DeviceID)
	})
	if err != nil {
		return nil, fmt.Errorf("read the changes: %w", err)
	}
	return changes, nil
}

func scanChange(rows *sql.Rows) (model.Change, error) {
	var change model.Change
	err := rows.Scan(&change.ID, timeColumn{&change.At}, &change.Kind, &change.DeviceID, &change.DeviceName,
		&change.ThisMachine, &change.Vendor, &change.Address, jsonColumn{&change.SeenBy}, &change.Field,
		&change.From, &change.To, jsonColumn{&change.Service}, &change.AwaySeconds)
	return change, err
}

// describeAll gives the changes the current names of the devices that are still
// stored. All the changes are about deviceID, unless that is empty.
func describeAll(ctx context.Context, q querier, changes []model.Change, deviceID string) error {
	if len(changes) == 0 {
		return nil
	}
	devices, err := loadDevices(ctx, q, deviceID)
	if err != nil {
		return err
	}
	byID := make(map[string]model.Device, len(devices))
	for _, device := range devices {
		byID[device.ID] = device
	}
	for index := range changes {
		describe(&changes[index], byID[changes[index].DeviceID])
	}
	return nil
}

// insertChange stores a change and gives it its ID.
func insertChange(ctx context.Context, tx *sql.Tx, change *model.Change) error {
	seenBy, err := jsonValue(change.SeenBy)
	if err != nil {
		return err
	}
	service, err := jsonValue(change.Service)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO changes (at, kind, device_id, device_name, this_machine, vendor,
		address, seen_by_json, field, from_value, to_value, service_json, away_seconds)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		nanos(change.At), change.Kind, change.DeviceID, change.DeviceName, change.ThisMachine, change.Vendor,
		change.Address, seenBy, change.Field, change.From, change.To, service, change.AwaySeconds)
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	change.ID = strconv.FormatInt(id, 10)
	return err
}

// Sightings returns the oldest first. Since and Until are both included.
func (s *Store) Sightings(ctx context.Context, filter model.SightingFilter) ([]model.Sighting, error) {
	var where conditions
	where.add(filter.DeviceID != "", ofDevice, filter.DeviceID)
	where.add(filter.Tier != "", ofTier, filter.Tier)
	where.add(!filter.Since.IsZero(), atSince, nanos(filter.Since))
	where.add(!filter.Until.IsZero(), atUntil, nanos(filter.Until))
	sightings, err := collect(ctx, s.reader, func(rows *sql.Rows) (model.Sighting, error) {
		var sighting model.Sighting
		err := rows.Scan(&sighting.DeviceID, timeColumn{&sighting.At}, &sighting.Tier, &sighting.Source,
			&sighting.Address, &sighting.Reach)
		return sighting, err
	}, "SELECT device_id, at, tier, source, address, reach FROM sightings"+where.where()+
		" ORDER BY at, device_id, tier, source, address", where.args...)
	if err != nil {
		return nil, fmt.Errorf("read the sightings: %w", err)
	}
	return sightings, nil
}

// PruneSightings deletes sightings before a time and returns how many. Those
// past SightingRetention go without it.
func (s *Store) PruneSightings(ctx context.Context, before time.Time) (int, error) {
	count, err := s.deleteRows(ctx, deleteSightingsBefore, nanos(before))
	if err != nil {
		return 0, fmt.Errorf("prune the sightings: %w", err)
	}
	return count, nil
}
