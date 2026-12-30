package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"

	"udit.ca/network-atlas/internal/model"
)

// redirects maps the ID of each merged device to the device that remains.
type redirects map[string]string

// of returns the ID that rows of a device are stored under.
func (r redirects) of(id string) string {
	if survivor, merged := r[id]; merged {
		return survivor
	}
	return id
}

// survivors follows each merge to its end, since a survivor may itself be merged
// into another device.
func survivors(merged map[string]string) (redirects, error) {
	result := make(redirects, len(merged))
	for id := range merged {
		survivor := id
		for steps := 0; ; steps++ {
			next, more := merged[survivor]
			if !more {
				break
			}
			if steps == len(merged) {
				return nil, invalid("device %q is merged into itself", id)
			}
			survivor = next
		}
		result[id] = survivor
	}
	return result, nil
}

// mergeStatements move what a survivor (?1) takes over from an old device (?2).
// Where both have a row, the old one stays behind and goes with its device.
var mergeStatements = []string{
	`UPDATE facts SET device_id = ?1 WHERE device_id = ?2 AND level IN ('` +
		string(model.LevelYours) + `', '` + string(model.LevelSuggested) + `')
		AND NOT EXISTS (SELECT 1 FROM facts AS own
			WHERE own.device_id = ?1 AND own.level = facts.level AND own.field = facts.field)`,
	"UPDATE OR IGNORE enrichments SET device_id = ?1 WHERE device_id = ?2",
	"UPDATE OR IGNORE evidence SET device_id = ?1 WHERE device_id = ?2",
	"UPDATE OR IGNORE sightings SET device_id = ?1 WHERE device_id = ?2",
	"UPDATE changes SET device_id = ?1 WHERE device_id = ?2",
}

// mergeDevices moves the rows of each merged device to its survivor and deletes
// it. One that is not stored must at least be in update.Devices, as when it was
// found and merged in the same round.
func mergeDevices(ctx context.Context, tx *sql.Tx, update model.Update, target redirects) error {
	for _, old := range slices.Sorted(maps.Keys(target)) {
		if err := mergeDevice(ctx, tx, target[old], old); err != nil {
			return fmt.Errorf("merge %q into %q: %w", old, target[old], err)
		}
		brought := slices.ContainsFunc(update.Devices, func(device model.Device) bool { return device.ID == old })
		if err := deleteDevice(ctx, tx, old); err != nil && !(brought && errors.Is(err, model.ErrNotFound)) {
			return err
		}
	}
	return nil
}

func mergeDevice(ctx context.Context, tx *sql.Tx, survivor, old string) error {
	result, err := tx.ExecContext(ctx, `UPDATE devices SET known = max(known,
		coalesce((SELECT known FROM devices WHERE id = ?2), 0)) WHERE id = ?1`, survivor, old)
	if err != nil {
		return err
	}
	if err := requireRow(result, deviceNoun, survivor); err != nil {
		return err
	}
	for _, statement := range mergeStatements {
		if _, err := tx.ExecContext(ctx, statement, survivor, old); err != nil {
			return err
		}
	}
	return nil
}
