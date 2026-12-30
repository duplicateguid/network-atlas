package store

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"path"
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	// SightingRetention is how long a sighting is kept.
	SightingRetention = 90 * 24 * time.Hour
	// EvidenceRetention is how long the evidence behind a device is kept after
	// it was observed. Evidence.Text is a piece of a raw capture, so it lives as
	// long as raw captures do. The facts drawn from it stay, with their source
	// and time.
	EvidenceRetention = 7 * 24 * time.Hour

	// listenDeference is how long the evidence of a sweep or inventory is kept
	// in place of a newer one from a listener. A listener hears one service at a
	// time, so what it heard is less than what an inventory, which runs daily,
	// listed.
	listenDeference = 48 * time.Hour

	// metadataFile is the capture that contains the local username.
	metadataFile = "metadata.txt"

	deleteSightingsBefore = "DELETE FROM sightings WHERE at < ?"
)

func (s *Store) evidenceCutoff() time.Time {
	return s.now().Add(-EvidenceRetention)
}

// expire deletes what is past its retention.
func (s *Store) expire(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, deleteSightingsBefore, nanos(s.now().Add(-SightingRetention)))
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM evidence WHERE observed_at < ?", nanos(s.evidenceCutoff()))
	if err != nil {
		return err
	}
	removed, err := result.RowsAffected()
	if removed > 0 {
		s.scrubPending.Store(true)
	}
	return err
}

// Evidence returns the latest evidence of each source, by source. Evidence past
// EvidenceRetention is left out even when no Apply has deleted it yet.
func (s *Store) Evidence(ctx context.Context, deviceID string) ([]model.Evidence, error) {
	var evidence []model.Evidence
	err := s.view(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := loadDevice(ctx, tx, deviceID); err != nil {
			return err
		}
		var err error
		evidence, err = collect(ctx, tx, func(rows *sql.Rows) (model.Evidence, error) {
			var item model.Evidence
			err := rows.Scan(&item.Source, &item.SourceFile, &item.Tier, timeColumn{&item.ObservedAt}, &item.Text)
			return item, err
		}, `SELECT source, source_file, tier, observed_at, text FROM evidence
			WHERE device_id = ? AND observed_at >= ? ORDER BY source`, deviceID, nanos(s.evidenceCutoff()))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the evidence: %w", err)
	}
	return evidence, nil
}

// saveEvidence keeps the latest evidence of each source, so importing an old run
// does not replace what a later scan found. A listener's evidence replaces that
// of a sweep or inventory only once the latter is listenDeference old. Of two
// observed at the same time, the survivor of a merge wins over a device merged
// into it, so evidence of a merged device has to be newer to replace any.
// Evidence from metadata.txt is dropped.
func (s *Store) saveEvidence(
	ctx context.Context, tx *sql.Tx, evidence map[string][]model.Evidence, target redirects,
) error {
	// In order, so that map order does not choose between two merged devices.
	for _, deviceID := range slices.Sorted(maps.Keys(evidence)) {
		own := target.of(deviceID) == deviceID
		for _, item := range evidence[deviceID] {
			if item.Source == model.SourceMetadata || path.Base(item.SourceFile) == metadataFile {
				continue
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO evidence (device_id, source, source_file, tier, observed_at, text)
				VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (device_id, source) DO UPDATE SET source_file = excluded.source_file,
				tier = excluded.tier, observed_at = excluded.observed_at, text = excluded.text
				WHERE (excluded.observed_at > evidence.observed_at OR (excluded.observed_at = evidence.observed_at AND ?))
				AND NOT (excluded.tier = ? AND evidence.tier <> ? AND excluded.observed_at - evidence.observed_at < ?)`,
				target.of(deviceID), item.Source, item.SourceFile, item.Tier, nanos(item.ObservedAt), item.Text, own,
				model.TierListen, model.TierListen, int64(listenDeference))
			if err != nil {
				return fmt.Errorf("evidence of %q: %w", deviceID, err)
			}
		}
	}
	return nil
}
