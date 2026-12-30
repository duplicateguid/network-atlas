// Package store keeps everything Network Atlas remembers in one SQLite file. It
// implements model.Store.
//
// Writes go through one connection, so they never compete inside the process,
// and each is one transaction. Reads have their own connections and see a
// consistent snapshot while a write is under way.
//
// Retention applies itself when the store is opened and on every Apply:
// sightings are kept for SightingRetention and evidence for EvidenceRetention.
// Changes are kept for good.
//
// What is deleted is overwritten in the database file. The -wal file still holds
// earlier copies of pages until it is checkpointed and truncated, which the store
// does after a device is forgotten or merged away, after evidence expires and at
// Open. A read that is under way, here or in another process, can prevent that
// for as long as it lasts. The deletion stands, and the next Open, Apply or DeleteDevice tries
// again. Text that was replaced by newer text, rather than deleted, stays in the
// -wal file until the next checkpoint.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"modernc.org/sqlite"

	"udit.ca/network-atlas/internal/model"
)

// FileName is the name of the database file in the data root.
const FileName = "atlas.db"

const (
	driverName = "sqlite"
	// maxReaders bounds the connections that read at the same time.
	maxReaders = 8

	// busyTimeout is how long to wait for the lock of another process, and
	// busyRetry how long between tries where SQLite does not wait itself.
	busyTimeout = 10 * time.Second
	busyRetry   = 10 * time.Millisecond
	walMode     = "wal"

	directoryMode = 0o700
	fileMode      = 0o600

	walSuffix = "-wal"
	shmSuffix = "-shm"

	// The result codes of SQLite that the store acts on.
	codeBusy       = 5
	codeForeignKey = 787
	codeUnique     = 2067
)

// Store is a model.Store in one SQLite file.
type Store struct {
	path   string
	now    func() time.Time
	writer *sql.DB
	reader *sql.DB
	// scrubPending is set while the -wal file may hold text that was deleted.
	scrubPending atomic.Bool
}

var _ model.Store = (*Store)(nil)

// Option changes how Open sets up a Store.
type Option func(*Store)

// WithClock replaces the clock that retention is counted from. Tests that store
// data with fixed dates need it, since expired data is not kept.
func WithClock(now func() time.Time) Option {
	return func(s *Store) { s.now = now }
}

// Open opens the database at path, creating it when it does not exist, and
// brings its schema up to date. The file describes the devices of a private
// network, so only its owner can read it.
func Open(ctx context.Context, path string, options ...Option) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve the database path: %w", err)
	}
	if err := prepareFile(absolute); err != nil {
		return nil, fmt.Errorf("prepare the database file: %w", err)
	}
	s := &Store{path: absolute, now: time.Now}
	for _, option := range options {
		option(s)
	}
	// An earlier process may have left deleted text in the -wal file.
	s.scrubPending.Store(true)
	if err := s.connect(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("open %s: %w", absolute, err), s.Close())
	}
	return s, nil
}

// creating keeps another Store from locking a new file while its descriptor is
// still open here: closing a descriptor drops the POSIX locks that the process
// holds on the file, whichever descriptor took them.
var creating sync.Mutex

// prepareFile creates the file before SQLite would, and closes an existing one
// to others. It never opens an existing file, for the reason given at creating.
// SQLite gives its -wal and -shm files the mode of the database.
func prepareFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), directoryMode); err != nil {
		return err
	}
	if err := createFile(path); err != nil {
		return err
	}
	for _, name := range []string{path, path + walSuffix, path + shmSuffix} {
		if err := os.Chmod(name, fileMode); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// createFile creates an empty file, and does nothing when there is one. A
// directory is refused, so that its mode is not changed.
func createFile(path string) error {
	creating.Lock()
	defer creating.Unlock()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fileMode)
	if errors.Is(err, fs.ErrExist) {
		return requireFile(path)
	}
	if err != nil {
		return err
	}
	return file.Close()
}

func requireFile(path string) error {
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return fmt.Errorf("%s is a directory", path)
	}
	return err
}

func (s *Store) connect(ctx context.Context) error {
	var err error
	// secure_delete overwrites what is deleted, so a forgotten device and
	// expired evidence do not linger in unused pages.
	if s.writer, err = sql.Open(driverName, dataSource(s.path,
		"synchronous(NORMAL)", "foreign_keys(1)", "secure_delete(1)")); err != nil {
		return err
	}
	s.writer.SetMaxOpenConns(1)
	if s.reader, err = sql.Open(driverName, dataSource(s.path, "query_only(1)")); err != nil {
		return err
	}
	s.reader.SetMaxOpenConns(maxReaders)
	s.reader.SetMaxIdleConns(maxReaders)
	if err := enableWAL(ctx, s.writer); err != nil {
		return err
	}
	if err := migrate(ctx, s.writer, migrationFiles); err != nil {
		return err
	}
	if err := s.update(ctx, s.expire); err != nil {
		return err
	}
	s.scrub(ctx)
	return nil
}

// enableWAL lets reads go on during a write. The file remembers the mode. SQLite
// does not wait for a lock when it changes the mode, whatever busy_timeout says,
// so when another process is opening the same new file this tries again.
func enableWAL(ctx context.Context, db *sql.DB) error {
	ctx, cancel := context.WithTimeout(ctx, busyTimeout)
	defer cancel()
	for {
		var mode string
		err := db.QueryRowContext(ctx, "PRAGMA journal_mode = WAL").Scan(&mode)
		if err == nil && mode != walMode {
			return fmt.Errorf("the file system does not support WAL mode: journal mode is %q", mode)
		}
		if !isBusy(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(busyRetry):
		}
	}
}

// isBusy reports whether another connection held a lock. The low byte of an
// extended result code is its primary code.
func isBusy(err error) bool {
	var failure *sqlite.Error
	return errors.As(err, &failure) && failure.Code()&0xff == codeBusy
}

// dataSource names the database and the pragmas of each connection. A write
// transaction takes the write lock when it begins, so that it waits for another
// process instead of failing halfway.
func dataSource(path string, pragmas ...string) string {
	query := url.Values{
		"_txlock": {"immediate"},
		"_pragma": append([]string{fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds())}, pragmas...),
	}
	location := url.URL{Scheme: "file", Path: path, RawQuery: query.Encode()}
	return location.String()
}

// Close releases the database. The store cannot be used afterwards.
func (s *Store) Close() error {
	var failures []error
	// The writer goes last, so that it can fold the -wal file into the database.
	for _, db := range []*sql.DB{s.reader, s.writer} {
		if db != nil {
			failures = append(failures, db.Close())
		}
	}
	return errors.Join(failures...)
}

// update runs work in one write transaction.
func (s *Store) update(ctx context.Context, work func(context.Context, *sql.Tx) error) error {
	return inTransaction(ctx, s.writer, nil, work)
}

// view runs work on one consistent snapshot.
func (s *Store) view(ctx context.Context, work func(context.Context, *sql.Tx) error) error {
	return inTransaction(ctx, s.reader, &sql.TxOptions{ReadOnly: true}, work)
}

// beginner is a pool or one connection of it.
type beginner interface {
	BeginTx(ctx context.Context, options *sql.TxOptions) (*sql.Tx, error)
}

func inTransaction(
	ctx context.Context, db beginner, options *sql.TxOptions, work func(context.Context, *sql.Tx) error,
) error {
	tx, err := db.BeginTx(ctx, options)
	if err != nil {
		return err
	}
	// After a commit this does nothing.
	defer func() { _ = tx.Rollback() }()
	if err := work(ctx, tx); err != nil {
		return translate(err)
	}
	return tx.Commit()
}

// translate gives the errors of SQLite that a caller can act on the meaning
// they have in the model: a missing parent row is an unknown device.
func translate(err error) error {
	var failure *sqlite.Error
	if !errors.As(err, &failure) {
		return err
	}
	switch failure.Code() {
	case codeForeignKey:
		return fmt.Errorf("device %w: %w", model.ErrNotFound, err)
	case codeUnique:
		return fmt.Errorf("%w: %w", model.ErrInvalid, err)
	default:
		return err
	}
}

// Stats reports the size of what is kept.
func (s *Store) Stats(ctx context.Context) (model.StorageStats, error) {
	var stats model.StorageStats
	err := s.view(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM devices),
			(SELECT count(*) FROM sightings), (SELECT count(*) FROM changes)`).
			Scan(&stats.Devices, &stats.Sightings, &stats.Changes)
	})
	if err != nil {
		return model.StorageStats{}, fmt.Errorf("count what is stored: %w", err)
	}
	for _, name := range []string{s.path, s.path + walSuffix} {
		info, err := os.Stat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return model.StorageStats{}, fmt.Errorf("measure the database: %w", err)
		}
		stats.DatabaseBytes += info.Size()
	}
	return stats, nil
}
