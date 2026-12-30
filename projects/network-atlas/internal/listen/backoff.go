package listen

import (
	"context"
	"time"
)

const (
	firstDelay = time.Second
	maxDelay   = 5 * time.Minute
	// healthyRun is how long a run lasts before the next failure counts as the
	// first one again.
	healthyRun = time.Minute
)

// backoff works out how long to wait before starting a tool again.
type backoff struct{ next time.Duration }

// after returns the delay that follows a run, twice the one before unless the
// run was a healthy one.
func (b *backoff) after(lasted time.Duration) time.Duration {
	if b.next == 0 || lasted >= healthyRun {
		b.next = firstDelay
	}
	delay := b.next
	b.next = min(2*delay, maxDelay)
	return delay
}

// sleep waits for a delay, or returns the error of ctx when that ends first.
func sleep(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
