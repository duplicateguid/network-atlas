package store

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func TestOpenCreatesPrivateFiles(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "new", "data")
	path := filepath.Join(directory, FileName)
	s := openAt(t, path)
	applyDevices(t, s, router())
	for name, want := range map[string]fs.FileMode{
		directory: directoryMode | fs.ModeDir, path: fileMode, path + walSuffix: fileMode, path + shmSuffix: fileMode,
	} {
		info, err := os.Stat(name)
		must(t, err)
		if info.Mode() != want {
			t.Errorf("%s has mode %v, want %v", name, info.Mode(), want)
		}
	}
}

func TestOpenClosesAnExistingFileToOthers(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	must(t, os.WriteFile(path, nil, 0o644))
	openAt(t, path)
	info, err := os.Stat(path)
	must(t, err)
	if info.Mode() != fileMode {
		t.Errorf("mode = %v", info.Mode())
	}
}

func TestOpenAcceptsAnyPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a b?c%20d#e", FileName)
	s := openAt(t, path)
	applyDevices(t, s, router())
	must(t, s.Close())
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		t.Errorf("the database is not at its path: %v", err)
	}
}

func TestOpenFails(t *testing.T) {
	directory := t.TempDir()
	file := filepath.Join(directory, "file")
	must(t, os.WriteFile(file, []byte("this is a text file and not a database at all"), fileMode))
	for name, path := range map[string]string{
		"below a file": filepath.Join(file, FileName), "a directory": directory, "not a database": file,
	} {
		t.Run(name, func(t *testing.T) {
			if s, err := Open(t.Context(), path); err == nil {
				_ = s.Close()
				t.Error("Open succeeded")
			}
		})
	}
}

func TestConnectionSettings(t *testing.T) {
	s := openTest(t)
	for pragma, want := range map[string]string{
		"journal_mode": walMode, "foreign_keys": "1", "secure_delete": "1", "busy_timeout": "10000",
		"user_version": "2",
	} {
		var got string
		must(t, s.writer.QueryRowContext(t.Context(), "PRAGMA "+pragma).Scan(&got))
		if got != want {
			t.Errorf("%s = %s, want %s", pragma, got, want)
		}
	}
	if _, err := s.reader.ExecContext(t.Context(), "DELETE FROM devices"); err == nil {
		t.Error("a reader can write")
	}
}

func TestReopenKeepsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s := openAt(t, path)
	applyDevices(t, s, router(stated(model.FieldName, "Gateway")))
	want := deviceOf(t, s, routerID)
	must(t, s.Close())
	wantEqual(t, "device", deviceOf(t, openAt(t, path), routerID), want)
}

func TestOpenRefusesANewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s := openAt(t, path)
	_, err := s.writer.ExecContext(t.Context(), "PRAGMA user_version = 99")
	must(t, err)
	must(t, s.Close())
	_, err = Open(t.Context(), path)
	wantError(t, err, ErrNewerSchema)
}

// migrationsOf returns the released migrations with more added after them.
func migrationsOf(t *testing.T, more map[string]string) fstest.MapFS {
	t.Helper()
	files := releasedMigrations(t, currentSchema)
	for name, script := range more {
		files["migrations/"+name] = &fstest.MapFile{Data: []byte(script)}
	}
	return files
}

// releasedMigrations returns the first count migrations of the program.
func releasedMigrations(t *testing.T, count int) fstest.MapFS {
	t.Helper()
	names, err := migrationNames(migrationFiles)
	must(t, err)
	files := fstest.MapFS{}
	for _, name := range names[:count] {
		script, err := migrationFiles.ReadFile(name)
		must(t, err)
		files[name] = &fstest.MapFile{Data: script}
	}
	return files
}

func TestMigrateUpgradesAnExistingDatabase(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router())
	files := migrationsOf(t, map[string]string{
		"0003_colour.sql": "ALTER TABLE devices ADD COLUMN colour TEXT NOT NULL DEFAULT 'aqua';",
		"0004_amber.sql":  "UPDATE devices SET colour = colour || ' amber';",
	})
	for range 2 { // the second time there is nothing left to apply
		must(t, migrate(t.Context(), s.writer, files))
	}
	var colour string
	must(t, s.reader.QueryRowContext(t.Context(), "SELECT colour FROM devices").Scan(&colour))
	if colour != "aqua amber" {
		t.Errorf("colour = %q", colour)
	}
}

func TestMigrateRollsBackAFailedMigration(t *testing.T) {
	s := openTest(t)
	files := migrationsOf(t, map[string]string{"0003_broken.sql": "CREATE TABLE half (id INTEGER); SELECT * FROM nowhere;"})
	if err := migrate(t.Context(), s.writer, files); err == nil {
		t.Fatal("a broken migration was applied")
	}
	version, err := schemaVersion(t.Context(), s.writer)
	must(t, err)
	var tables int
	must(t, s.reader.QueryRowContext(t.Context(), "SELECT count(*) FROM sqlite_master WHERE name = 'half'").Scan(&tables))
	if version != currentSchema || tables != 0 {
		t.Errorf("version %d with %d tables of the failed migration", version, tables)
	}
}

// writeRuns opens its own store on the file and saves runs into it.
func writeRuns(ctx context.Context, path string, index, writes int) error {
	s, err := Open(ctx, path, WithClock(testClock))
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	for write := range writes {
		if err := s.SaveScanRun(ctx, model.ScanRun{ID: fmt.Sprintf("%d-%d", index, write)}); err != nil {
			return err
		}
	}
	return nil
}

// Several stores in one process open and write one file at once. Separate
// processes, whose file locks work differently, are not exercised.
func TestConcurrentOpenAndWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	const stores, writes = 6, 10
	failures := make(chan error, stores)
	var group sync.WaitGroup
	for index := range stores {
		group.Go(func() { failures <- writeRuns(t.Context(), path, index, writes) })
	}
	group.Wait()
	close(failures)
	for err := range failures {
		must(t, err)
	}
	if runs := read(t, openAt(t, path).ScanRuns, model.ScanFilter{}); len(runs) != stores*writes {
		t.Errorf("%d runs, want %d", len(runs), stores*writes)
	}
}

func TestConcurrentUse(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router())
	const rounds = 25
	work := []func(context.Context, int) error{
		func(ctx context.Context, round int) error {
			at := testNow.Add(time.Duration(round) * time.Second)
			_, err := s.Apply(ctx, model.Update{
				Devices:   []model.Device{router(stated(model.FieldModel, fmt.Sprint(round)))},
				Sightings: []model.Sighting{sightingOf(routerID, at)},
				Changes:   []model.Change{{At: at, Kind: model.ChangeCameBack, DeviceID: routerID}},
			})
			return err
		},
		func(ctx context.Context, round int) error {
			note := fmt.Sprint(round)
			_, err := s.EditDevice(ctx, routerID, model.DeviceEdit{Note: &note}, testNow)
			return err
		},
		func(ctx context.Context, round int) error {
			return s.AddSuggestions(ctx, routerID, []model.Fact{suggested(model.FieldName, fmt.Sprint(round))})
		},
		func(ctx context.Context, _ int) error { _, err := s.Devices(ctx); return err },
		func(ctx context.Context, _ int) error { _, err := s.Changes(ctx, model.ChangeFilter{}); return err },
		func(ctx context.Context, _ int) error { _, err := s.Sightings(ctx, model.SightingFilter{}); return err },
		func(ctx context.Context, _ int) error { _, err := s.Stats(ctx); return err },
	}
	failures := make(chan error, 2*len(work)*rounds)
	var group sync.WaitGroup
	for _, task := range append(work, work...) {
		group.Go(func() {
			for round := range rounds {
				failures <- task(t.Context(), round)
			}
		})
	}
	group.Wait()
	close(failures)
	for err := range failures {
		must(t, err)
	}
	if got := read(t, s.Sightings, model.SightingFilter{}); len(got) != rounds {
		t.Errorf("%d sightings, want %d", len(got), rounds)
	}
}

func TestReadsGoOnDuringAWrite(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router())
	must(t, s.update(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if err := deleteDevice(ctx, tx, routerID); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		devices, err := s.Devices(ctx)
		if len(devices) != 1 {
			t.Errorf("a read during the write sees %d devices", len(devices))
		}
		return err
	}))
	if devices, err := s.Devices(t.Context()); err != nil || len(devices) != 0 {
		t.Errorf("after the write: %d devices, %v", len(devices), err)
	}
}

func TestAWaitingWriteStopsWithItsContext(t *testing.T) {
	s := openTest(t)
	must(t, s.update(t.Context(), func(ctx context.Context, _ *sql.Tx) error {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
		defer cancel()
		wantError(t, s.SaveHost(ctx, model.Host{}), context.DeadlineExceeded)
		return nil
	}))
}

func TestOpenWaitsForALockAndStopsWithItsContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	other, err := sql.Open(driverName, dataSource(path))
	must(t, err)
	defer func() { _ = other.Close() }()
	lock, err := other.BeginTx(t.Context(), nil)
	must(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	_, err = Open(ctx, path)
	wantError(t, err, context.DeadlineExceeded)

	time.AfterFunc(50*time.Millisecond, func() { _ = lock.Rollback() })
	openAt(t, path)
}

func TestStats(t *testing.T) {
	s := openTest(t)
	apply(t, s, model.Update{
		Devices:   []model.Device{router(), printer()},
		Sightings: []model.Sighting{sightingOf(routerID, testNow)},
		Changes:   []model.Change{{DeviceID: routerID}, {DeviceID: routerID}, {DeviceID: printerID}},
	})
	stats, err := s.Stats(t.Context())
	must(t, err)
	if stats.DatabaseBytes <= 0 {
		t.Error("the database has no size")
	}
	stats.DatabaseBytes = 0
	wantEqual(t, "stats", stats, model.StorageStats{Devices: 2, Sightings: 1, Changes: 3})
}

// Every method reports a failing database.
func TestEveryMethodFailsOnAClosedStore(t *testing.T) {
	s := openTest(t)
	must(t, s.Close())
	must(t, s.Close())
	ctx := t.Context()
	for name, call := range map[string]func() error{
		"Devices":             func() error { _, err := s.Devices(ctx); return err },
		"Device":              func() error { _, err := s.Device(ctx, routerID); return err },
		"Evidence":            func() error { _, err := s.Evidence(ctx, routerID); return err },
		"Apply":               func() error { _, err := s.Apply(ctx, model.Update{}); return err },
		"EditDevice":          func() error { _, err := s.EditDevice(ctx, routerID, model.DeviceEdit{}, testNow); return err },
		"DeleteDevice":        func() error { return s.DeleteDevice(ctx, routerID) },
		"Host":                func() error { _, err := s.Host(ctx); return err },
		"SaveHost":            func() error { return s.SaveHost(ctx, model.Host{}) },
		"Changes":             func() error { _, err := s.Changes(ctx, model.ChangeFilter{}); return err },
		"Sightings":           func() error { _, err := s.Sightings(ctx, model.SightingFilter{}); return err },
		"PruneSightings":      func() error { _, err := s.PruneSightings(ctx, testNow); return err },
		"SaveScanRun":         func() error { return s.SaveScanRun(ctx, model.ScanRun{ID: "r"}) },
		"ScanRuns":            func() error { _, err := s.ScanRuns(ctx, model.ScanFilter{}); return err },
		"SaveCollectorStates": func() error { return s.SaveCollectorStates(ctx, nil) },
		"CollectorStates":     func() error { _, err := s.CollectorStates(ctx); return err },
		"AddSuggestions":      func() error { return s.AddSuggestions(ctx, routerID, nil) },
		"ResolveSuggestion": func() error {
			_, err := s.ResolveSuggestion(ctx, routerID, "1", model.SuggestionAccept, testNow)
			return err
		},
		"ClearSuggestions": func() error { _, err := s.ClearSuggestions(ctx); return err },
		"SaveEnrichments":  func() error { return s.SaveEnrichments(ctx, nil) },
		"Enrichments":      func() error { _, err := s.Enrichments(ctx); return err },
		"SaveAIRun":        func() error { return s.SaveAIRun(ctx, model.AIRun{ID: "r"}) },
		"AIRuns":           func() error { _, err := s.AIRuns(ctx, testNow); return err },
		"Stats":            func() error { _, err := s.Stats(ctx); return err },
	} {
		if call() == nil {
			t.Errorf("%s succeeded on a closed store", name)
		}
	}
}

// Every read reports a value it cannot decode instead of leaving it out.
func TestReadsReportDamagedRows(t *testing.T) {
	const broken = "{"
	for name, statement := range map[string]string{
		"device":   "UPDATE devices SET last_seen_by_json = ?",
		"service":  "UPDATE services SET binds_json = ?",
		"fact":     "UPDATE facts SET suggestion_json = ?",
		"change":   "UPDATE changes SET service_json = ?",
		"scan run": "UPDATE scans SET progress_json = ?",
		"AI run":   "UPDATE ai_runs SET device_ids_json = ?",
	} {
		t.Run(name, func(t *testing.T) {
			s := openTest(t)
			device := router(stated(model.FieldName, "Gateway"))
			device.Services = []model.Service{{Name: "domain"}}
			apply(t, s, model.Update{Devices: []model.Device{device}, Changes: []model.Change{{DeviceID: routerID}}})
			must(t, s.SaveScanRun(t.Context(), model.ScanRun{ID: "r"}))
			must(t, s.SaveAIRun(t.Context(), model.AIRun{ID: "r"}))
			_, err := s.writer.ExecContext(t.Context(), statement, broken)
			must(t, err)
			_, changesErr := s.Changes(t.Context(), model.ChangeFilter{})
			_, scansErr := s.ScanRuns(t.Context(), model.ScanFilter{})
			_, runsErr := s.AIRuns(t.Context(), time.Time{})
			if changesErr == nil && scansErr == nil && runsErr == nil {
				t.Error("no read failed")
			}
		})
	}
}
