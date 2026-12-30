package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// currentSchema is the user_version of a database that this program has opened.
const currentSchema = 2

// rebuildDevices replaces the devices table the way SQLite asks for: a new one,
// a copy, a drop and a rename.
const rebuildDevices = `
CREATE TABLE devices_new (
	id TEXT PRIMARY KEY, mac TEXT NOT NULL, private_mac INTEGER NOT NULL, this_machine INTEGER NOT NULL,
	gateway INTEGER NOT NULL, known INTEGER NOT NULL DEFAULT 0, state TEXT NOT NULL, reach TEXT NOT NULL,
	first_seen INTEGER NOT NULL, last_seen INTEGER NOT NULL, last_seen_by_json TEXT NOT NULL,
	peripherals_json TEXT NOT NULL, missed_sweeps INTEGER NOT NULL, evidence_hash TEXT NOT NULL
) STRICT;
INSERT INTO devices_new SELECT * FROM devices;
DROP TABLE devices;
ALTER TABLE devices_new RENAME TO devices;
CREATE UNIQUE INDEX devices_mac ON devices (mac COLLATE NOCASE) WHERE mac <> '';
`

var dependentTables = []string{"addresses", "facts", "sightings", "evidence", "services", "enrichments"}

func rowCounts(t *testing.T, s *Store) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, table := range dependentTables {
		var count int
		must(t, s.reader.QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&count))
		counts[table] = count
	}
	return counts
}

func dependentFixture(t *testing.T) *Store {
	t.Helper()
	s := openTest(t)
	device := router(stated(model.FieldName, "Gateway"))
	device.Services = []model.Service{{Name: "domain"}}
	apply(t, s, model.Update{
		Devices:   []model.Device{device},
		Sightings: []model.Sighting{sightingOf(routerID, testNow)},
		Evidence:  map[string][]model.Evidence{routerID: {evidenceAt(testNow, "raw")}},
	})
	must(t, s.SaveEnrichments(t.Context(), []model.Enrichment{{DeviceID: routerID, Status: model.EnrichmentQueued}}))
	return s
}

func wantForeignKeysOn(t *testing.T, s *Store) {
	t.Helper()
	var on int
	must(t, s.writer.QueryRowContext(t.Context(), "PRAGMA foreign_keys").Scan(&on))
	if on != 1 {
		t.Error("foreign keys were left off")
	}
}

func TestMigrateRebuildingATableKeepsTheRowsThatReferToIt(t *testing.T) {
	s := dependentFixture(t)
	want := rowCounts(t, s)
	for table, count := range want {
		if count == 0 {
			t.Fatalf("the fixture has no rows in %s", table)
		}
	}
	must(t, migrate(t.Context(), s.writer, migrationsOf(t, map[string]string{"0003_rebuild.sql": rebuildDevices})))
	wantEqual(t, "rows", rowCounts(t, s), want)
	wantForeignKeysOn(t, s)
	must(t, s.DeleteDevice(t.Context(), routerID))
	if got := rowCounts(t, s); got["evidence"] != 0 || got["addresses"] != 0 {
		t.Errorf("the rows no longer cascade: %v", got)
	}
}

func TestMigrateRefusesDanglingReferences(t *testing.T) {
	s := dependentFixture(t)
	want := rowCounts(t, s)
	err := migrate(t.Context(), s.writer, migrationsOf(t, map[string]string{"0003_orphan.sql": "DELETE FROM devices;"}))
	wantError(t, err, errDanglingRows)
	version, err := schemaVersion(t.Context(), s.writer)
	must(t, err)
	if version != currentSchema {
		t.Errorf("version = %d", version)
	}
	deviceOf(t, s, routerID)
	wantEqual(t, "rows", rowCounts(t, s), want)
	wantForeignKeysOn(t, s)
}

// A connection that a migration failed on may still have foreign keys off, so
// the pool must not hand it out again.
func TestMigrateDiscardsTheConnectionOfAFailedMigration(t *testing.T) {
	const marker, endless = 1234, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n)
		SELECT count(*) FROM n;`
	for name, test := range map[string]struct {
		script  string
		timeout time.Duration
		want    error
	}{
		"a refused migration":   {"DELETE FROM devices;", time.Minute, errDanglingRows},
		"a cancelled migration": {endless, 500 * time.Millisecond, context.DeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			s := dependentFixture(t)
			_, err := s.writer.ExecContext(t.Context(), fmt.Sprintf("PRAGMA cache_size = %d", marker))
			must(t, err)
			ctx, cancel := context.WithTimeout(t.Context(), test.timeout)
			defer cancel()
			err = migrate(ctx, s.writer, migrationsOf(t, map[string]string{"0003_fails.sql": test.script}))
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			var size int
			must(t, s.writer.QueryRowContext(t.Context(), "PRAGMA cache_size").Scan(&size))
			if size == marker {
				t.Error("the connection went back to the pool")
			}
			wantForeignKeysOn(t, s)
		})
	}
}

// versionOneRows are what a release at schema 1 left in a database.
const versionOneRows = `
INSERT INTO devices (id, mac, private_mac, this_machine, gateway, known, state, reach, first_seen, last_seen,
	last_seen_by_json, peripherals_json, missed_sweeps, evidence_hash)
	VALUES ('router', '00:00:5e:00:53:01', 0, 0, 1, 1, 'online', 'answered', 0, 0, '', '', 0, 'hash');
INSERT INTO facts (device_id, field, source, level, port, value, observed_at, detail, suggestion_json)
	VALUES ('router', 'name', 'you', 'yours', 0, 'Hallway', 0, '', '');
INSERT INTO enrichments (device_id, evidence_hash, status, updated_at, error)
	VALUES ('router', 'hash', 'done', 0, '');
`

// openAtSchemaOne writes a database with rows as schema 1 had it.
func openAtSchemaOne(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open(driverName, dataSource(path))
	must(t, err)
	defer func() { must(t, db.Close()) }()
	must(t, migrate(t.Context(), db, releasedMigrations(t, 1)))
	_, err = db.ExecContext(t.Context(), versionOneRows)
	must(t, err)
}

func TestOpenUpgradesSchemaOneAndKeepsItsRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	openAtSchemaOne(t, path)
	s := openAt(t, path)

	version, err := schemaVersion(t.Context(), s.reader)
	must(t, err)
	if version != currentSchema {
		t.Errorf("version = %d", version)
	}
	device := deviceOf(t, s, routerID)
	if device.Name != "Hallway" || !device.Known || device.Enrichment != model.EnrichmentDone {
		t.Errorf("device = %+v", device)
	}
	states, err := s.Enrichments(t.Context())
	must(t, err)
	wantEqual(t, "states", states, []model.Enrichment{
		{DeviceID: routerID, EvidenceHash: "hash", Status: model.EnrichmentDone},
	})
}

func TestMigrationNumbersMatchTheirPositions(t *testing.T) {
	for name, files := range map[string][]string{
		"a gap": {"0001_a.sql", "0003_b.sql"}, "a repeat": {"0001_a.sql", "0001_b.sql"},
		"no number": {"0001_a.sql", "colour.sql"}, "not from one": {"0002_a.sql"},
	} {
		t.Run(name, func(t *testing.T) {
			s := openAt(t, filepath.Join(t.TempDir(), FileName))
			migrations := fstest.MapFS{}
			for _, file := range files {
				migrations["migrations/"+file] = &fstest.MapFile{Data: []byte("SELECT 1;")}
			}
			wantError(t, migrate(t.Context(), s.writer, migrations), errMigrationNumber)
		})
	}
}
