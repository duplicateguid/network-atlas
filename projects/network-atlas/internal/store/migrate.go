package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
)

// migrationFiles holds the migrations in order. Each name starts with its number
// and an underscore. The first is 0001, none is skipped, and a released one is
// never edited: a schema change is a new file.
//
// Foreign keys are not enforced while a migration runs, so that it can rebuild a
// table without the drop removing the rows that refer to it. Nothing cascades
// either: a migration that removes rows removes the rows that refer to them
// itself, or it fails the check made before it commits.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

// ErrNewerSchema means that a later version of Network Atlas wrote the file.
var ErrNewerSchema = errors.New("the database was written by a newer version of Network Atlas")

var (
	errMigrationNumber = errors.New("a migration is not numbered by its position")
	errDanglingRows    = errors.New("the migration leaves rows that refer to missing rows")
)

const (
	foreignKeysOff = "PRAGMA foreign_keys = OFF"
	foreignKeysOn  = "PRAGMA foreign_keys = ON"
)

// migrate applies the migrations the database has not had. The number applied is
// kept in user_version, and each migration commits together with its number.
func migrate(ctx context.Context, db *sql.DB, files fs.FS) (err error) {
	names, err := migrationNames(files)
	if err != nil {
		return err
	}
	// The pragma belongs to one connection and does nothing inside a
	// transaction, so the same connection is held for all of it.
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { err = releaseMigrationConn(ctx, conn, err) }()
	if _, err := conn.ExecContext(ctx, foreignKeysOff); err != nil {
		return err
	}
	return applyMigrations(ctx, conn, files, names)
}

// releaseMigrationConn returns the connection to the pool with foreign keys
// enforced again, or closes it when the migration failed. After a cancellation
// database/sql may still be rolling back, and the pragma that enforces them does
// nothing inside a transaction.
func releaseMigrationConn(ctx context.Context, conn *sql.Conn, failed error) error {
	if failed == nil {
		// Also when ctx has ended since the last migration.
		_, failed = conn.ExecContext(context.WithoutCancel(ctx), foreignKeysOn)
	}
	if failed == nil {
		return conn.Close()
	}
	// ErrBadConn makes the pool close the connection, once any transaction on it
	// has ended. Raw only returns that same error.
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	return failed
}

// migrationNames returns the migrations in order, once each number is known to
// match its position.
func migrationNames(files fs.FS) ([]string, error) {
	names, err := fs.Glob(files, "migrations/*.sql") // sorted by name
	if err != nil {
		return nil, err
	}
	for index, name := range names {
		prefix, _, _ := strings.Cut(path.Base(name), "_")
		if number, err := strconv.Atoi(prefix); err != nil || number != index+1 {
			return nil, fmt.Errorf("%w: %s is at position %d", errMigrationNumber, name, index+1)
		}
	}
	return names, nil
}

func applyMigrations(ctx context.Context, conn *sql.Conn, files fs.FS, names []string) error {
	for index, name := range names {
		script, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		if err := applyMigration(ctx, conn, index+1, string(script)); err != nil {
			return fmt.Errorf("apply %s: %w", name, err)
		}
	}
	version, err := schemaVersion(ctx, conn)
	if err != nil {
		return err
	}
	if version > len(names) {
		return fmt.Errorf("%w: schema %d, this version knows %d", ErrNewerSchema, version, len(names))
	}
	return nil
}

func applyMigration(ctx context.Context, conn *sql.Conn, number int, script string) error {
	return inTransaction(ctx, conn, nil, func(ctx context.Context, tx *sql.Tx) error {
		// Read inside the transaction: another process may have just applied it.
		version, err := schemaVersion(ctx, tx)
		if err != nil || version >= number {
			return err
		}
		if _, err := tx.ExecContext(ctx, script); err != nil {
			return err
		}
		if err := checkForeignKeys(ctx, tx); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", number))
		return err
	})
}

func checkForeignKeys(ctx context.Context, tx *sql.Tx) error {
	var dangling int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&dangling); err != nil {
		return err
	}
	if dangling > 0 {
		return fmt.Errorf("%w: %d rows", errDanglingRows, dangling)
	}
	return nil
}

func schemaVersion(ctx context.Context, q querier) (int, error) {
	var version int
	err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version)
	return version, err
}
