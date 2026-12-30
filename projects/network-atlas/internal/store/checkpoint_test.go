package store

import (
	"bytes"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const secretText = "text-that-must-not-linger"

// onDisk reports whether the database or its -wal file holds the secret.
func onDisk(t *testing.T, s *Store) bool {
	t.Helper()
	for _, name := range []string{s.path, s.path + walSuffix} {
		content, err := os.ReadFile(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		must(t, err)
		if bytes.Contains(content, []byte(secretText)) {
			return true
		}
	}
	return false
}

func secretStore(t *testing.T) *Store {
	t.Helper()
	s := openTest(t)
	apply(t, s, model.Update{
		Devices:  []model.Device{router()},
		Evidence: map[string][]model.Evidence{routerID: {evidenceAt(testNow, secretText)}},
	})
	if !onDisk(t, s) {
		t.Fatal("the secret was not written")
	}
	return s
}

func TestDeletedTextLeavesTheFiles(t *testing.T) {
	later := testNow.Add(EvidenceRetention + time.Second)
	for name, remove := range map[string]func(*testing.T, *Store){
		"forgotten device": func(t *testing.T, s *Store) { must(t, s.DeleteDevice(t.Context(), routerID)) },
		"expired on apply": func(t *testing.T, s *Store) {
			WithClock(func() time.Time { return later })(s)
			apply(t, s, model.Update{})
		},
		"expired before open": func(t *testing.T, s *Store) {
			// The first store stays open, so closing does not remove the -wal file.
			openAt(t, s.path, WithClock(func() time.Time { return later }))
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := secretStore(t)
			remove(t, s)
			if onDisk(t, s) {
				t.Error("the deleted text is still on disk")
			}
		})
	}
}

func TestABusyCheckpointIsTriedAgain(t *testing.T) {
	s := secretStore(t)
	reading, err := s.reader.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	must(t, err)
	defer func() { _ = reading.Rollback() }()
	var devices int
	must(t, reading.QueryRowContext(t.Context(), "SELECT count(*) FROM devices").Scan(&devices))

	must(t, s.DeleteDevice(t.Context(), routerID))
	if !s.scrubPending.Load() || !onDisk(t, s) {
		t.Fatal("the read did not hold the checkpoint back")
	}
	var timeout int64
	must(t, s.writer.QueryRowContext(t.Context(), "PRAGMA busy_timeout").Scan(&timeout))
	if timeout != busyTimeout.Milliseconds() {
		t.Errorf("busy_timeout was left at %d", timeout)
	}
	must(t, reading.Rollback())
	apply(t, s, model.Update{})
	if s.scrubPending.Load() || onDisk(t, s) {
		t.Error("the deleted text is still on disk")
	}
}
