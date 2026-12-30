package identity

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// applyAttempts is how often a round is built again when the Store no longer
// has a device that it names.
const applyAttempts = 3

var errIncomplete = errors.New("identity: a store, a classifier and an event bus are needed")

// Store is the part of model.Store that a Merger uses.
type Store interface {
	Devices(ctx context.Context) ([]model.Device, error)
	Device(ctx context.Context, id string) (model.Device, error)
	Apply(ctx context.Context, update model.Update) ([]model.Change, error)
	DeleteDevice(ctx context.Context, id string) error
	Host(ctx context.Context) (model.Host, error)
	Changes(ctx context.Context, filter model.ChangeFilter) ([]model.Change, error)
}

// Options are the parts a Merger works with. Store, Classifier and Events are
// needed.
type Options struct {
	Store      Store
	Classifier model.Classifier
	Events     model.EventBus
	// Now is time.Now when nil.
	Now func() time.Time
	// NewID returns the ID of a new device, which is random when nil.
	NewID func() string
	// Log receives what went wrong after an update was applied.
	Log io.Writer
}

// Merger implements model.Merger.
type Merger struct {
	store      Store
	classifier model.Classifier
	events     model.EventBus
	now        func() time.Time
	newID      func() string
	log        io.Writer

	// mu is held from reading the devices until the events of a round are
	// published.
	mu sync.Mutex
}

var (
	_ model.Merger = (*Merger)(nil)
	_ Store        = model.Store(nil)
)

// New returns a Merger.
func New(options Options) (*Merger, error) {
	if options.Store == nil || options.Classifier == nil || options.Events == nil {
		return nil, errIncomplete
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.NewID == nil {
		options.NewID = rand.Text
	}
	if options.Log == nil {
		options.Log = io.Discard
	}
	return &Merger{
		store: options.Store, classifier: options.Classifier, events: options.Events,
		now: options.Now, newID: options.NewID, log: options.Log,
	}, nil
}

// Observe merges what was seen. It never counts a device as missed.
func (m *Merger) Observe(ctx context.Context, observations []model.Observation) error {
	if len(observations) == 0 {
		return nil
	}
	return m.merge(ctx, nil, observations)
}

// FinishSweep merges everything a successful sweep saw and counts the misses.
func (m *Merger) FinishSweep(
	ctx context.Context, request model.ScanRequest, observations []model.Observation,
) error {
	return m.merge(ctx, &request, observations)
}

// DeleteDevice forgets a device between two rounds of merging, and publishes
// that it is gone. Callers use it instead of the Store's method, which could run
// between a round reading a device and writing it back, so that the device would
// return without what the user said about it.
func (m *Merger) DeleteDevice(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.store.DeleteDevice(ctx, id); err != nil {
		return fmt.Errorf("identity: forget a device: %w", err)
	}
	m.publishRemoved(id)
	return nil
}

func (m *Merger) merge(ctx context.Context, sweep *model.ScanRequest, observations []model.Observation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var err error
	for range applyAttempts {
		if err = m.mergeOnce(ctx, sweep, observations); !errors.Is(err, model.ErrNotFound) {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("identity: merge observations: %w", err)
	}
	return nil
}

func (m *Merger) mergeOnce(ctx context.Context, sweep *model.ScanRequest, observations []model.Observation) error {
	devices, err := m.store.Devices(ctx)
	if err != nil {
		return err
	}
	host, err := m.store.Host(ctx)
	if err != nil {
		return err
	}
	round := newRound(devices, host, sweep, m.now(), m.newID)
	round.fold(clean(observations, round.now))
	update, err := m.update(ctx, round)
	if err != nil || isEmpty(update) {
		return err
	}
	changes, err := m.store.Apply(ctx, update)
	if err != nil {
		return err
	}
	m.publish(context.WithoutCancel(ctx), update, changes)
	return nil
}

func isEmpty(update model.Update) bool {
	return len(update.Devices) == 0 && len(update.Sightings) == 0 && len(update.Evidence) == 0
}

// publish reports an applied update. A device that cannot be read again is left
// out, since the update is stored either way.
func (m *Merger) publish(ctx context.Context, update model.Update, changes []model.Change) {
	for old := range update.Merged {
		m.publishRemoved(old)
	}
	for _, written := range update.Devices {
		device, err := m.store.Device(ctx, written.ID)
		if err != nil {
			_, _ = fmt.Fprintf(m.log, "identity: read device %s to publish it: %v\n", written.ID, err)
			continue
		}
		m.events.Publish(model.Event{
			Type: model.EventDeviceChanged, At: m.now(), DeviceID: device.ID, Device: &device,
		})
	}
	for _, change := range changes {
		m.events.Publish(model.Event{
			Type: model.EventChangeRecorded, At: m.now(), DeviceID: change.DeviceID, Change: &change,
		})
	}
}

func (m *Merger) publishRemoved(id string) {
	m.events.Publish(model.Event{Type: model.EventDeviceRemoved, At: m.now(), DeviceID: id})
}
