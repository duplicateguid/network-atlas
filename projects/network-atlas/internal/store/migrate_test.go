package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"udit.ca/network-atlas/internal/model"
)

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
	must(t, migrate(t.Context(), s.writer, migrationsOf(t, map[string]string{"0002_rebuild.sql": rebuildDevices})))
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
	err := migrate(t.Context(), s.writer, migrationsOf(t, map[string]string{"0002_orphan.sql": "DELETE FROM devices;"}))
	wantError(t, err, errDanglingRows)
	version, err := schemaVersion(t.Context(), s.writer)
	must(t, err)
	if version != 1 {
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
			err = migrate(ctx, s.writer, migrationsOf(t, map[string]string{"0002_fails.sql": test.script}))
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
