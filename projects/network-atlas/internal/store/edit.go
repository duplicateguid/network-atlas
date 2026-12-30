package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// fieldEdit is the new value of one field. An empty one removes the user's edit.
type fieldEdit struct {
	field model.Field
	value string
}

// EditDevice stores an edit. A ChangeEdited runs from the value that was shown
// before to the one shown after, so an edit that repeats what was discovered is
// kept but records no change.
func (s *Store) EditDevice(
	ctx context.Context, id string, edit model.DeviceEdit, at time.Time,
) (model.Device, error) {
	var after model.Device
	err := s.update(ctx, func(ctx context.Context, tx *sql.Tx) error {
		edits, err := fieldEdits(edit)
		if err != nil {
			return err
		}
		if edit.Known != nil {
			if _, err := tx.ExecContext(ctx, "UPDATE devices SET known = ? WHERE id = ?", *edit.Known, id); err != nil {
				return err
			}
		}
		after, err = applyEdits(ctx, tx, id, edits, at)
		return err
	})
	if err != nil {
		return model.Device{}, fmt.Errorf("edit a device: %w", err)
	}
	return after, nil
}

func fieldEdits(edit model.DeviceEdit) ([]fieldEdit, error) {
	var edits []fieldEdit
	add := func(field model.Field, value string) {
		edits = append(edits, fieldEdit{field, strings.TrimSpace(value)})
	}
	if edit.Name != nil {
		add(model.FieldName, *edit.Name)
	}
	if edit.Type != nil {
		add(model.FieldType, string(*edit.Type))
	}
	if edit.Model != nil {
		add(model.FieldModel, *edit.Model)
	}
	if edit.Tags != nil {
		for _, tag := range *edit.Tags {
			if strings.Contains(tag, tagSeparator) {
				return nil, invalid("tag %q contains a comma", tag)
			}
		}
		add(model.FieldTags, strings.Join(splitTags(strings.Join(*edit.Tags, tagSeparator)), tagSeparator))
	}
	if edit.Note != nil {
		add(model.FieldNote, *edit.Note)
	}
	return edits, nil
}

// applyEdits stores the edits, records what they changed and returns the device
// as it is afterwards.
func applyEdits(
	ctx context.Context, tx *sql.Tx, id string, edits []fieldEdit, at time.Time,
) (model.Device, error) {
	before, err := loadDevice(ctx, tx, id)
	if err != nil {
		return model.Device{}, err
	}
	for _, edit := range edits {
		if err := setYours(ctx, tx, id, edit.field, edit.value, at); err != nil {
			return model.Device{}, err
		}
	}
	after, err := loadDevice(ctx, tx, id)
	if err != nil {
		return model.Device{}, err
	}
	for _, edit := range edits {
		from, to := resolved(before.Facts, edit.field), resolved(after.Facts, edit.field)
		if from == to {
			continue
		}
		if err := recordEdit(ctx, tx, after, edit.field, from, to, at); err != nil {
			return model.Device{}, err
		}
	}
	return after, nil
}

func recordEdit(
	ctx context.Context, tx *sql.Tx, device model.Device, field model.Field, from, to string, at time.Time,
) error {
	change := model.Change{
		At: at, Kind: model.ChangeEdited, DeviceID: device.ID, ThisMachine: device.ThisMachine,
		Address: currentAddress(device), Field: field, From: from, To: to,
	}
	describe(&change, device)
	return insertChange(ctx, tx, &change)
}
