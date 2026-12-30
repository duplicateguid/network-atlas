package events

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"

	"udit.ca/network-atlas/internal/model"
)

func numbered(number int) model.Event {
	return model.Event{Type: model.EventDeviceRemoved, DeviceID: strconv.Itoa(number)}
}

func publish(bus *Bus, count int) {
	for number := range count {
		bus.Publish(numbered(number))
	}
}

// expect reads count events, numbered from zero.
func expect(t *testing.T, events <-chan model.Event, count int) {
	t.Helper()
	for number := range count {
		event, open := <-events
		if !open || event != numbered(number) {
			t.Fatalf("event %d: got %+v, open %t", number, event, open)
		}
	}
}

func expectClosed(t *testing.T, events <-chan model.Event) {
	t.Helper()
	if event, open := <-events; open {
		t.Fatalf("got %+v from a subscription that ended", event)
	}
}

func (b *Bus) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subscribers)
}

func TestEverySubscriberGetsTheEventsInOrder(t *testing.T) {
	bus := New()
	bus.Publish(numbered(99)) // nobody listens yet
	first, second := bus.Subscribe(t.Context()), bus.Subscribe(t.Context())
	publish(bus, 3)
	expect(t, first, 3)
	expect(t, second, 3)
}

func TestSlowSubscriberIsDroppedAlone(t *testing.T) {
	bus := New()
	slow, fast := bus.Subscribe(t.Context()), bus.Subscribe(t.Context())
	publish(bus, buffer)
	expect(t, fast, buffer)
	if bus.count() != 2 {
		t.Fatal("a subscriber was dropped before its buffer overflowed")
	}
	bus.Publish(numbered(0))
	expect(t, fast, 1)
	expect(t, slow, buffer)
	expectClosed(t, slow)
	if bus.count() != 1 {
		t.Fatalf("%d subscribers left, want the fast one", bus.count())
	}
}

func TestSubscriptionEndsWithItsContext(t *testing.T) {
	for name, endedBefore := range map[string]bool{"while subscribed": false, "before subscribing": true} {
		t.Run(name, func(t *testing.T) {
			bus := New()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if endedBefore {
				cancel()
			}
			events := bus.Subscribe(ctx)
			cancel()
			expectClosed(t, events)
			if bus.count() != 0 {
				t.Fatal("the subscriber is still registered")
			}
			bus.Publish(numbered(0))
		})
	}
}

func TestContextEndingAfterADropIsHarmless(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bus := New()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		events := bus.Subscribe(ctx)
		publish(bus, buffer+1)
		cancel()
		synctest.Wait()
		expect(t, events, buffer)
		expectClosed(t, events)
	})
}

// The race detector and a panic on a closed channel are what this test checks.
func TestPublishingWhileSubscribersComeAndGo(t *testing.T) {
	bus := New()
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() { publish(bus, 2*buffer) })
	}
	for range 50 {
		group.Go(func() {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			events := bus.Subscribe(ctx)
			bus.Publish(numbered(0))
			<-events
			cancel()
			for range events {
			}
		})
	}
	group.Wait()
	if bus.count() != 0 {
		t.Fatalf("%d subscribers left", bus.count())
	}
}
