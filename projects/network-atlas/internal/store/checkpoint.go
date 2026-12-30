package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// checkpointTimeout is how long a checkpoint waits for reads to finish. It is
// shorter than busyTimeout, since no other write can start meanwhile.
const checkpointTimeout = time.Second

// scrub empties the -wal file when it may hold deleted text. It follows a write
// that has committed, so it reports no failure: scrubPending stays set, and a
// later call tries again.
func (s *Store) scrub(ctx context.Context) {
	// Holding the only write connection first means that a caller returns only
	// after a checkpoint that another one started is over.
	conn, err := s.writer.Conn(ctx)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	if !s.scrubPending.Swap(false) {
		return
	}
	if !truncateWAL(ctx, conn) {
		s.scrubPending.Store(true)
	}
}

// truncateWAL reports whether all of the -wal file reached the database and the
// file was emptied.
func truncateWAL(ctx context.Context, conn *sql.Conn) bool {
	const setTimeout = "PRAGMA busy_timeout = %d"
	if _, err := conn.ExecContext(ctx, fmt.Sprintf(setTimeout, checkpointTimeout.Milliseconds())); err != nil {
		return false
	}
	defer func() {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), fmt.Sprintf(setTimeout, busyTimeout.Milliseconds()))
	}()
	var busy, logged, checkpointed int
	err := conn.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logged, &checkpointed)
	return err == nil && busy == 0
}
