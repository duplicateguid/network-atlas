package store

import (
	"context"
	"database/sql"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const deleteFactsAbout = "DELETE FROM facts WHERE device_id = ? AND level = ? AND field = ?"

// factIdentity is what a device has at most one fact for.
type factIdentity struct {
	field  model.Field
	source string
	level  model.Level
	port   int
}

func identify(fact model.Fact) factIdentity {
	return factIdentity{fact.Field, fact.Source, fact.Level, fact.Port}
}

// replaceDiscoveredFacts replaces the stated and derived facts of a device. A
// fact that is found again keeps its ID. Facts at the other levels are ignored,
// since the caller only passes on what it read.
func replaceDiscoveredFacts(ctx context.Context, tx *sql.Tx, device model.Device) error {
	stored, err := discoveredFacts(ctx, tx, device.ID)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM facts WHERE device_id = ? AND level IN (?, ?)",
		device.ID, model.LevelStated, model.LevelDerived)
	if err != nil {
		return err
	}
	for _, fact := range latest(device.Facts, identify, func(fact model.Fact) time.Time { return fact.ObservedAt }) {
		switch fact.Level {
		case model.LevelStated, model.LevelDerived:
			fact.ID = stored[identify(fact)]
			fact.Suggestion = nil
			if err := insertFact(ctx, tx, device.ID, fact); err != nil {
				return err
			}
		case model.LevelYours, model.LevelSuggested:
		default:
			return invalid("fact %q has level %q", fact.Field, fact.Level)
		}
	}
	return nil
}

func discoveredFacts(ctx context.Context, q querier, deviceID string) (map[factIdentity]string, error) {
	ids := map[factIdentity]string{}
	err := each(ctx, q, func(rows *sql.Rows) error {
		_, fact, err := scanFact(rows)
		ids[identify(fact)] = fact.ID
		return err
	}, "SELECT "+factColumns+" FROM facts WHERE device_id = ? AND level IN (?, ?)",
		deviceID, model.LevelStated, model.LevelDerived)
	return ids, err
}

// insertFact stores a fact under its ID, or under a new one when it has none.
func insertFact(ctx context.Context, tx *sql.Tx, deviceID string, fact model.Fact) error {
	suggestion, err := jsonValue(fact.Suggestion)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO facts (id, device_id, field, source, level, port, value, observed_at,
		detail, suggestion_json) VALUES (nullif(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		fact.ID, deviceID, fact.Field, fact.Source, fact.Level, fact.Port, fact.Value, nanos(fact.ObservedAt),
		fact.Detail, suggestion)
	return err
}

// setYours stores what the user said about a field, or removes it when value is
// empty. The same value again keeps the time it was first given.
func setYours(
	ctx context.Context, tx *sql.Tx, deviceID string, field model.Field, value string, at time.Time,
) error {
	if value == "" {
		_, err := tx.ExecContext(ctx, deleteFactsAbout,
			deviceID, model.LevelYours, field)
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO facts
		(device_id, field, source, level, port, value, observed_at, detail, suggestion_json)
		VALUES (?, ?, ?, ?, 0, ?, ?, '', '')
		ON CONFLICT (device_id, field, source, level, port) DO UPDATE
		SET value = excluded.value, observed_at = excluded.observed_at WHERE value <> excluded.value`,
		deviceID, field, model.SourceUser, model.LevelYours, value, nanos(at))
	return err
}
