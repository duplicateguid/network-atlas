package store

import (
	"context"
	"database/sql"
	"fmt"

	"udit.ca/network-atlas/internal/model"
)

// errNoRunID refuses a run that could not be replaced later.
var errNoRunID = invalid("a run has no ID")

// SaveScanRun inserts or replaces a run by its ID.
func (s *Store) SaveScanRun(ctx context.Context, run model.ScanRun) error {
	err := s.update(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if run.ID == "" {
			return errNoRunID
		}
		progress, err := jsonValue(run.Progress)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO scans
			(id, tier, trigger, status, started_at, finished_at, duration_ms, progress_json, error)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.ID, run.Tier, run.Trigger, run.Status, nanos(run.StartedAt), nanos(run.FinishedAt), run.DurationMS,
			progress, run.Error)
		return err
	})
	if err != nil {
		return fmt.Errorf("save a scan run: %w", err)
	}
	return nil
}

// ScanRuns returns the runs that started at or after filter.Since, newest first.
func (s *Store) ScanRuns(ctx context.Context, filter model.ScanFilter) ([]model.ScanRun, error) {
	var where conditions
	where.add(filter.Tier != "", ofTier, filter.Tier)
	where.add(!filter.Since.IsZero(), "started_at >= ?", nanos(filter.Since))
	runs, err := collect(ctx, s.reader, func(rows *sql.Rows) (model.ScanRun, error) {
		var run model.ScanRun
		err := rows.Scan(&run.ID, &run.Tier, &run.Trigger, &run.Status, timeColumn{&run.StartedAt},
			timeColumn{&run.FinishedAt}, &run.DurationMS, jsonColumn{&run.Progress}, &run.Error)
		return run, err
	}, `SELECT id, tier, trigger, status, started_at, finished_at, duration_ms, progress_json, error FROM scans`+
		where.where()+" ORDER BY started_at DESC, id DESC"+limitClause(filter.Limit), where.args...)
	if err != nil {
		return nil, fmt.Errorf("read the scan runs: %w", err)
	}
	return runs, nil
}

// SaveCollectorStates inserts or replaces states by name.
func (s *Store) SaveCollectorStates(ctx context.Context, states []model.CollectorState) error {
	err := s.update(ctx, func(ctx context.Context, tx *sql.Tx) error {
		for _, state := range states {
			if state.Name == "" {
				return invalid("a collector has no name")
			}
			_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO collector_states
				(name, label, tier, status, last_run_at, duration_ms, summary, consecutive_timeouts, retry_after,
				source_file, exit_code) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				state.Name, state.Label, state.Tier, state.Status, nanos(state.LastRunAt), state.DurationMS,
				state.Summary, state.ConsecutiveTimeouts, nanos(state.RetryAfter), state.SourceFile, state.ExitCode)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("save the collector states: %w", err)
	}
	return nil
}

// CollectorStates returns the states by name.
func (s *Store) CollectorStates(ctx context.Context) ([]model.CollectorState, error) {
	states, err := collect(ctx, s.reader, func(rows *sql.Rows) (model.CollectorState, error) {
		var state model.CollectorState
		err := rows.Scan(&state.Name, &state.Label, &state.Tier, &state.Status, timeColumn{&state.LastRunAt},
			&state.DurationMS, &state.Summary, &state.ConsecutiveTimeouts, timeColumn{&state.RetryAfter},
			&state.SourceFile, &state.ExitCode)
		return state, err
	}, `SELECT name, label, tier, status, last_run_at, duration_ms, summary, consecutive_timeouts, retry_after,
		source_file, exit_code FROM collector_states ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("read the collector states: %w", err)
	}
	return states, nil
}
