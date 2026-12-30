package enrich

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// DefaultSettle is how long after a scan a request starts, so that a sweep and
// an inventory that end together share one.
const DefaultSettle = 10 * time.Second

var (
	errIncomplete = errors.New("enrich: a store, settings, an enricher and an event bus are needed")
	errStarted    = errors.New("enrich: the queue was already started")
	errStopped    = errors.New("enrich: the queue has stopped")
)

// Store is the part of model.Store that a Queue uses.
type Store interface {
	Devices(ctx context.Context) ([]model.Device, error)
	Device(ctx context.Context, id string) (model.Device, error)
	AddSuggestions(ctx context.Context, deviceID string, facts []model.Fact) error
	SaveEnrichments(ctx context.Context, states []model.Enrichment) error
	Enrichments(ctx context.Context) ([]model.Enrichment, error)
	SaveAIRun(ctx context.Context, run model.AIRun) error
	AIRuns(ctx context.Context, since time.Time) ([]model.AIRun, error)
}

// Settings is the part of model.SettingsStore that a Queue uses. The settings
// are read again for each run.
type Settings interface {
	Settings(ctx context.Context) (model.Settings, error)
}

// Options are the parts a Queue works with. All but Settle and Log are needed.
type Options struct {
	Store    Store
	Settings Settings
	Enricher model.Enricher
	Events   model.EventBus
	// Username is the name of the local account, which is removed from every
	// request.
	Username string
	// Settle is DefaultSettle when zero.
	Settle time.Duration
	// Log receives what went wrong, without anything about a device but its ID.
	Log io.Writer
}

// Queue implements model.EnrichQueue. At most one request is out at a time.
type Queue struct {
	store    Store
	settings Settings
	enricher model.Enricher
	events   model.EventBus
	redact   redactor
	settle   time.Duration

	// life ends with Run and is what a request runs under, since the caller of
	// RunNow does not wait for it.
	life context.Context
	end  context.CancelFunc
	sent sync.WaitGroup

	logMu sync.Mutex
	log   io.Writer

	// mu guards the fields below and is held through every change of the stored
	// enrichment state, but not while a request is out.
	mu        sync.Mutex
	started   bool
	stopped   bool
	recovered bool
	batch     *batch // the request that is out, or nil
}

var _ model.EnrichQueue = (*Queue)(nil)

// New returns a Queue. RunNow and Status work at once; Run makes it follow the
// scans.
func New(options Options) (*Queue, error) {
	if options.Store == nil || options.Settings == nil || options.Enricher == nil || options.Events == nil {
		return nil, errIncomplete
	}
	redact, err := newRedactor(options.Username)
	if err != nil {
		return nil, err
	}
	if options.Settle <= 0 {
		options.Settle = DefaultSettle
	}
	if options.Log == nil {
		options.Log = io.Discard
	}
	life, end := context.WithCancel(context.Background())
	return &Queue{
		store: options.Store, settings: options.Settings, enricher: options.Enricher, events: options.Events,
		redact: redact, settle: options.Settle, log: options.Log, life: life, end: end,
	}, nil
}

// Run starts a request a settle time after each sweep or inventory, until ctx
// ends. It then cancels a request that is out and returns once its outcome is
// stored, so the Store can be closed. A Queue runs once.
func (q *Queue) Run(ctx context.Context) error {
	if err := q.markStarted(); err != nil {
		return err
	}
	defer q.stop()
	scans := make(chan struct{}, 1)
	events := q.events.Subscribe(ctx)
	var watcher sync.WaitGroup
	watcher.Go(func() { q.watch(ctx, events, scans) })
	defer watcher.Wait()

	q.refresh(ctx)
	var settled <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-scans:
			q.refresh(ctx)
			settled = time.After(q.settle)
		case <-settled:
			settled = q.runSettled()
		}
	}
}

func (q *Queue) markStarted() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.started {
		return errStarted
	}
	q.started = true
	return nil
}

func (q *Queue) stop() {
	q.mu.Lock()
	q.stopped = true
	q.mu.Unlock()
	q.end()
	q.sent.Wait()
}

// watch signals scans whenever a scan ends. When the bus drops the
// subscription, the end of a scan may have been missed, so it subscribes again
// and signals.
func (q *Queue) watch(ctx context.Context, events <-chan model.Event, scans chan<- struct{}) {
	for {
		for event := range events {
			if endsScan(event) {
				signal(scans)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(q.settle):
		}
		events = q.events.Subscribe(ctx)
		signal(scans)
	}
}

func signal(channel chan<- struct{}) {
	select {
	case channel <- struct{}{}:
	default:
	}
}

// endsScan reports whether an event is the end of a sweep or inventory. One
// that failed or was cancelled counts, since what it saw is merged too.
func endsScan(event model.Event) bool {
	return event.Type == model.EventScanProgress && event.Scan != nil &&
		event.Scan.Status != model.ScanRunning && event.Scan.Tier != model.TierListen
}

// refresh marks the devices that are waiting now.
func (q *Queue) refresh(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.markWaiting(ctx)
}

// runSettled starts the request that follows a scan. When one is still out it
// returns a channel that says when to try again.
func (q *Queue) runSettled() <-chan time.Time {
	err := q.start("")
	switch {
	case errors.Is(err, model.ErrBusy):
		return time.After(q.settle)
	case err == nil, errors.Is(err, model.ErrDisabled), errors.Is(err, model.ErrDailyLimit):
	default:
		q.logf("starting a request: %v", err)
	}
	return nil
}

// RunNow implements model.EnrichQueue. When no device is waiting it sends
// nothing and returns nil. The request outlives ctx and ends with Run.
func (q *Queue) RunNow(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return q.start("")
}

// RunDevice implements model.EnrichQueue. The request outlives ctx and ends
// with Run.
func (q *Queue) RunDevice(ctx context.Context, deviceID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if deviceID == "" {
		return model.ErrNotFound
	}
	return q.start(deviceID)
}

func (q *Queue) logf(format string, arguments ...any) {
	q.logMu.Lock()
	defer q.logMu.Unlock()
	_, _ = fmt.Fprintf(q.log, "AI enrichment: "+format+"\n", arguments...)
}
