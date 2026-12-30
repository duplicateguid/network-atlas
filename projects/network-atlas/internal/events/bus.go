// Package events carries live updates from the parts that make them to the
// clients that follow them, within the process.
package events

import (
	"context"
	"sync"

	"udit.ca/network-atlas/internal/model"
)

// buffer is how many events may wait for one subscriber. The first scan of a
// /24 reports a changed device and a recorded change for up to 254 devices at
// once, which a subscriber that keeps reading must survive.
const buffer = 1024

// Bus implements model.EventBus. Each subscriber gets the events in the order
// in which they were published.
type Bus struct {
	// mu also guards every send and close, so nothing is sent on a closed
	// channel. No send under it blocks.
	mu          sync.Mutex
	subscribers map[*subscriber]struct{}
}

type subscriber struct {
	events chan model.Event
	// release stops waiting for the end of the subscriber's context.
	release func() bool
}

var _ model.EventBus = (*Bus)(nil)

// New returns a Bus without subscribers. It has nothing to close: each
// subscription ends with its own context.
func New() *Bus {
	return &Bus{subscribers: map[*subscriber]struct{}{}}
}

// Publish hands event to every subscriber. One whose buffer is full is dropped
// instead of waited for.
func (b *Bus) Publish(event model.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for sub := range b.subscribers {
		select {
		case sub.events <- event:
		default:
			b.drop(sub)
		}
	}
}

// Subscribe returns the events published from now on. The channel is closed
// when ctx ends or when the subscriber is dropped; what was already waiting in
// it can still be read.
func (b *Bus) Subscribe(ctx context.Context) <-chan model.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	sub := &subscriber{events: make(chan model.Event, buffer)}
	b.subscribers[sub] = struct{}{}
	sub.release = context.AfterFunc(ctx, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.drop(sub)
	})
	return sub.events
}

// drop ends a subscription that has not ended yet. The caller holds mu.
func (b *Bus) drop(sub *subscriber) {
	if _, found := b.subscribers[sub]; !found {
		return
	}
	delete(b.subscribers, sub)
	close(sub.events)
	sub.release()
}
