package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// AddSuggestions stores facts at LevelSuggested, whatever level they name. A
// suggestion that repeats the stored one keeps its ID; any other replaces it
// under a new ID, so that accepting the old ID fails.
func (s *Store) AddSuggestions(ctx context.Context, deviceID string, facts []model.Fact) error {
	err := s.update(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := loadDevice(ctx, tx, deviceID); err != nil {
			return err
		}
		for _, fact := range facts {
			if fact.Field == "" || fact.Value == "" {
				return invalid("a suggestion needs a field and a value")
			}
			fact.Level = model.LevelSuggested
			if err := replaceSuggestion(ctx, tx, deviceID, fact); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("add suggestions: %w", err)
	}
	return nil
}

func replaceSuggestion(ctx context.Context, tx *sql.Tx, deviceID string, fact model.Fact) error {
	fact.ID = ""
	err := tx.QueryRowContext(ctx, `SELECT id FROM facts WHERE device_id = ? AND level = ? AND field = ?
		AND source = ? AND port = ? AND value = ?`,
		deviceID, fact.Level, fact.Field, fact.Source, fact.Port, fact.Value).Scan(&fact.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.ExecContext(ctx, deleteFactsAbout,
		deviceID, fact.Level, fact.Field)
	if err != nil {
		return err
	}
	return insertFact(ctx, tx, deviceID, fact)
}

// ResolveSuggestion accepts or dismisses a suggestion. Accepting suggested tags
// adds them to the ones the device shows. The ID of any other fact, or of another
// device's suggestion, is ErrNotFound.
func (s *Store) ResolveSuggestion(
	ctx context.Context, deviceID, factID string, action model.SuggestionAction, at time.Time,
) (model.Device, error) {
	var device model.Device
	err := s.update(ctx, func(ctx context.Context, tx *sql.Tx) (err error) {
		device, err = resolveSuggestion(ctx, tx, deviceID, factID, action, at)
		return err
	})
	if err != nil {
		return model.Device{}, fmt.Errorf("resolve a suggestion: %w", err)
	}
	return device, nil
}

func resolveSuggestion(
	ctx context.Context, tx *sql.Tx, deviceID, factID string, action model.SuggestionAction, at time.Time,
) (model.Device, error) {
	before, err := loadDevice(ctx, tx, deviceID)
	if err != nil {
		return model.Device{}, err
	}
	suggestion, found := findSuggestion(before.Facts, factID)
	if !found {
		return model.Device{}, notFound("suggestion", factID)
	}
	accepted := false
	switch action {
	case model.SuggestionAccept:
		accepted = true
		suggestion.Value = acceptedValue(before.Facts, suggestion)
		if err := setYours(ctx, tx, deviceID, suggestion.Field, suggestion.Value, at); err != nil {
			return model.Device{}, err
		}
	case model.SuggestionDismiss:
	default:
		return model.Device{}, invalid("unknown action %q", action)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM facts WHERE id = ?", factID); err != nil {
		return model.Device{}, err
	}
	after, err := loadDevice(ctx, tx, deviceID)
	if err != nil || !accepted {
		return after, err
	}
	from, to := resolved(before.Facts, suggestion.Field), resolved(after.Facts, suggestion.Field)
	if from == to {
		return after, nil
	}
	return after, recordEdit(ctx, tx, after, suggestion.Field, from, to, at)
}

// acceptedValue is what accepting a suggestion stores. Suggested tags are added
// after the ones that the device shows, while there is room under model.MaxTags,
// and never replace them.
func acceptedValue(facts []model.Fact, suggestion model.Fact) string {
	if suggestion.Field != model.FieldTags {
		return suggestion.Value
	}
	shown := resolved(facts, model.FieldTags)
	union := splitTags(shown + tagSeparator + suggestion.Value)
	limit := max(len(splitTags(shown)), model.MaxTags)
	union = union[:min(len(union), limit)]
	return strings.Join(union, tagSeparator)
}

func findSuggestion(facts []model.Fact, id string) (model.Fact, bool) {
	for _, fact := range facts {
		if fact.ID == id && fact.Level == model.LevelSuggested {
			return fact, true
		}
	}
	return model.Fact{}, false
}

// ClearSuggestions removes every suggestion and returns how many.
func (s *Store) ClearSuggestions(ctx context.Context) (int, error) {
	count, err := s.deleteRows(ctx, "DELETE FROM facts WHERE level = ?", model.LevelSuggested)
	if err != nil {
		return 0, fmt.Errorf("clear the suggestions: %w", err)
	}
	return count, nil
}

// deleteRows runs one DELETE and returns how many rows it removed.
func (s *Store) deleteRows(ctx context.Context, statement string, args ...any) (int, error) {
	var count int64
	err := s.update(ctx, func(ctx context.Context, tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, statement, args...)
		if err != nil {
			return err
		}
		count, err = result.RowsAffected()
		return err
	})
	return int(count), err
}

// SaveEnrichments stores all the states or none: one for an unknown device fails
// the call.
func (s *Store) SaveEnrichments(ctx context.Context, states []model.Enrichment) error {
	err := s.update(ctx, func(ctx context.Context, tx *sql.Tx) error {
		for _, state := range states {
			if err := saveEnrichment(ctx, tx, state); err != nil {
				return aboutDevice(state.DeviceID, err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("save the enrichment states: %w", err)
	}
	return nil
}

func saveEnrichment(ctx context.Context, tx *sql.Tx, state model.Enrichment) error {
	names, err := jsonValue(state.ProposedNames)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO enrichments
		(device_id, evidence_hash, status, updated_at, error, proposed_names_json) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (device_id) DO UPDATE SET evidence_hash = excluded.evidence_hash, status = excluded.status,
		updated_at = excluded.updated_at, error = excluded.error, proposed_names_json = excluded.proposed_names_json`,
		state.DeviceID, state.EvidenceHash, state.Status, nanos(state.UpdatedAt), state.Error, names)
	return err
}

// Enrichments returns the states by device ID. Like Device.Enrichment, a state
// is EnrichmentDone when it was saved as EnrichmentSuggested and no suggestion
// is left.
func (s *Store) Enrichments(ctx context.Context) ([]model.Enrichment, error) {
	states, err := loadEnrichments(ctx, s.reader, conditions{})
	if err != nil {
		return nil, fmt.Errorf("read the enrichment states: %w", err)
	}
	return states, nil
}

func loadEnrichments(ctx context.Context, q querier, filter conditions) ([]model.Enrichment, error) {
	args := append([]any{model.EnrichmentSuggested, model.LevelSuggested, model.EnrichmentDone}, filter.args...)
	return collect(ctx, q, func(rows *sql.Rows) (model.Enrichment, error) {
		var state model.Enrichment
		err := rows.Scan(&state.DeviceID, &state.EvidenceHash, &state.Status, timeColumn{&state.UpdatedAt},
			&state.Error, jsonColumn{&state.ProposedNames})
		if len(state.ProposedNames) == 0 {
			state.ProposedNames = nil // "[]", the default of the column, is none too
		}
		return state, err
	}, `SELECT device_id, evidence_hash, CASE WHEN status = ? AND NOT EXISTS (SELECT 1 FROM facts
			WHERE facts.device_id = enrichments.device_id AND facts.level = ?) THEN ? ELSE status END,
		updated_at, error, proposed_names_json FROM enrichments`+filter.where()+" ORDER BY device_id", args...)
}

// SaveAIRun inserts or replaces a run by its ID.
func (s *Store) SaveAIRun(ctx context.Context, run model.AIRun) error {
	err := s.update(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if run.ID == "" {
			return errNoRunID
		}
		devices, err := jsonValue(run.DeviceIDs)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO ai_runs
			(id, sent_at, finished_at, cli, model, device_ids_json, calls, error) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			run.ID, nanos(run.SentAt), nanos(run.FinishedAt), run.CLI, run.Model, devices, run.Calls, run.Error)
		return err
	})
	if err != nil {
		return fmt.Errorf("save an AI run: %w", err)
	}
	return nil
}

// AIRuns returns the runs sent at or after a time, newest first.
func (s *Store) AIRuns(ctx context.Context, since time.Time) ([]model.AIRun, error) {
	var filter conditions
	filter.add(!since.IsZero(), "sent_at >= ?", nanos(since))
	runs, err := collect(ctx, s.reader, func(rows *sql.Rows) (model.AIRun, error) {
		run := model.AIRun{DeviceIDs: []string{}}
		err := rows.Scan(&run.ID, timeColumn{&run.SentAt}, timeColumn{&run.FinishedAt}, &run.CLI, &run.Model,
			jsonColumn{&run.DeviceIDs}, &run.Calls, &run.Error)
		return run, err
	}, "SELECT id, sent_at, finished_at, cli, model, device_ids_json, calls, error FROM ai_runs"+
		filter.where()+" ORDER BY sent_at DESC, id DESC", filter.args...)
	if err != nil {
		return nil, fmt.Errorf("read the AI runs: %w", err)
	}
	return runs, nil
}
