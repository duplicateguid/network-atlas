// Package app wires the parts of Network Atlas together. It opens the store of
// a data root and, over it, runs the scan tiers, the listeners, the enrichment
// queue and the server.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sync"
	"time"

	"udit.ca/network-atlas/internal/collector"
	"udit.ca/network-atlas/internal/config"
	"udit.ca/network-atlas/internal/events"
	"udit.ca/network-atlas/internal/identity"
	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/rules"
	"udit.ca/network-atlas/internal/schedule"
	"udit.ca/network-atlas/internal/store"
)

// Options are the parts of an App. Only DataRoot is needed.
type Options struct {
	// DataRoot holds the database and the raw captures.
	DataRoot string
	// ConfigPath is the configuration file, config.Path when empty.
	ConfigPath string
	// Log receives what went wrong and what was collected.
	Log io.Writer
	// Probers returns what asks devices about themselves in a tier. The probers
	// that send to the network are used when it is nil.
	Probers func(model.Tier) []model.Prober
}

// App is everything that works on one data root.
type App struct {
	root       string
	configPath string
	log        io.Writer
	now        func() time.Time
	probers    func(model.Tier) []model.Prober

	store     *store.Store
	bus       *events.Bus
	merger    *lockedMerger
	settings  *settingsStore
	subnets   model.SubnetSource
	runner    *collector.Runner
	scheduler *schedule.Scheduler
}

var _ model.TierRunner = (*App)(nil)

// Open opens the store of a data root, creating it when there is none. Close
// closes it.
func Open(ctx context.Context, options Options) (*App, error) {
	if options.ConfigPath == "" {
		options.ConfigPath = config.Path()
	}
	if options.Log == nil {
		options.Log = io.Discard
	}
	if options.Probers == nil {
		options.Probers = networkProbers
	}
	database, err := store.Open(ctx, filepath.Join(options.DataRoot, store.FileName))
	if err != nil {
		return nil, err
	}
	app := &App{
		root: options.DataRoot, configPath: options.ConfigPath, log: &syncWriter{writer: options.Log},
		now: time.Now, probers: options.Probers, store: database, bus: events.New(), subnets: routeSubnets{},
	}
	if err := app.assemble(ctx); err != nil {
		return nil, errors.Join(err, database.Close())
	}
	return app, nil
}

// assemble builds what works on the store.
func (a *App) assemble(ctx context.Context) error {
	states, err := a.store.CollectorStates(ctx)
	if err != nil {
		return err
	}
	classifier, err := rules.New()
	if err != nil {
		return err
	}
	merger, err := identity.New(identity.Options{Store: a.store, Classifier: classifier, Events: a.bus, Log: a.log})
	if err != nil {
		return err
	}
	a.merger = &lockedMerger{merger: merger, path: filepath.Join(a.root, mergeLockName)}
	a.settings = &settingsStore{path: a.configPath, subnets: a.subnets}
	a.runner = collector.New(collector.Options{Root: a.root, Log: a.log, States: states})
	a.scheduler, err = schedule.New(schedule.Options{
		Runner: a, Subnets: a.subnets, Settings: a.settings, Store: a.store, Events: a.bus, Log: a.log,
	})
	return err
}

// Close closes the store. Nothing may be running.
func (a *App) Close() error { return a.store.Close() }

// prune deletes the raw captures that are old enough. A failure only leaves
// them for the next time.
func (a *App) prune() {
	removed, err := collector.Prune(a.root, a.now().Add(-collector.RawRetention))
	for _, run := range removed {
		a.logf("Deleted the raw captures of %s", run)
	}
	if err != nil {
		a.logf("deleting old raw captures: %v", err)
	}
}

func (a *App) logf(format string, arguments ...any) {
	_, _ = fmt.Fprintf(a.log, format+"\n", arguments...)
}

// syncWriter lets every part write to one log.
type syncWriter struct {
	mu     sync.Mutex
	writer io.Writer
}

func (w *syncWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writer.Write(data)
}
