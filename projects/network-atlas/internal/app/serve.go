package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"udit.ca/network-atlas/internal/agentcli"
	"udit.ca/network-atlas/internal/enrich"
	"udit.ca/network-atlas/internal/listen"
	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/server"
)

const (
	// pruneInterval is how often a server that runs no scan still deletes old
	// raw captures.
	pruneInterval = time.Hour

	notListening = "Not listening: the server is not running."

	// serveLockName is the file in the data root whose lock a server holds.
	serveLockName = "atlas.serve.lock"
)

var errServed = errors.New("another Network Atlas server is using this data directory")

// Serve listens, scans on schedule, enriches and serves the atlas until ctx
// ends or one of them fails, and returns once all of them have stopped. The
// store may then be closed. It sets the Backend of options and adds to its
// Hostnames. Only one server at a time serves a data root, as two would listen
// and scan twice and each would record over what the other does.
func (a *App) Serve(ctx context.Context, options server.Options) error {
	release, err := lockFile(filepath.Join(a.root, serveLockName), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return fmt.Errorf("%w: %s", errServed, a.root)
	}
	if err != nil {
		return err
	}
	defer release()
	// What is written as Serve starts and stops is written also when ctx ends.
	kept := context.WithoutCancel(ctx)
	cli := agentcli.New(a.settings)
	// Requests that wait for a CLI end with it, so that the server can stop.
	defer cli.Close()
	stop := context.AfterFunc(ctx, cli.Close)
	defer stop()
	queue, err := enrich.New(enrich.Options{
		Store: a.store, Settings: a.settings, Enricher: enrich.NewCLIEnricher(cli), Events: a.bus,
		Username: username(), Log: a.log,
	})
	if err != nil {
		return err
	}
	options.Backend = &server.Backend{
		Store: a.store, Scheduler: a.scheduler, Queue: queue, CLI: cli, Events: a.bus,
		Settings: a.settings, Remover: a.merger,
	}
	options.Hostnames = append(slices.Clone(options.Hostnames), hostnames(options)...)
	options.Log = a.log
	if err := a.retireListeners(kept); err != nil {
		return err
	}
	a.prune()
	parts := []func(context.Context) error{
		a.scheduler.Run,
		queue.Run,
		func(ctx context.Context) error { return server.Serve(ctx, options) },
		a.pruneRegularly,
	}
	listening := listen.Options{Log: a.log}
	for _, listener := range []model.Listener{listen.NewNeighbour(listening), listen.NewMDNS(listening)} {
		parts = append(parts, func(ctx context.Context) error { return listener.Listen(ctx, sink{a}) })
	}
	return errors.Join(together(ctx, parts), a.retireListeners(kept))
}

// together runs the parts until ctx ends. A part that fails stops the others,
// while one that has nothing more to do, such as a listener without its tool,
// does not.
func together(ctx context.Context, parts []func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	failures := make([]error, len(parts))
	var running sync.WaitGroup
	for index, part := range parts {
		running.Go(func() {
			if failures[index] = part(ctx); failures[index] != nil {
				cancel()
			}
		})
	}
	running.Wait()
	return errors.Join(failures...)
}

func (a *App) pruneRegularly(ctx context.Context) error {
	ticker := time.NewTicker(pruneInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			a.prune()
		}
	}
}

// retireListeners records that no listener is up. One reports that it is while
// it runs, and nothing when it stops.
func (a *App) retireListeners(ctx context.Context) error {
	states, err := a.store.CollectorStates(ctx)
	if err != nil {
		return err
	}
	states = slices.DeleteFunc(states, func(state model.CollectorState) bool { return state.Tier != model.TierListen })
	for index := range states {
		states[index].Status, states[index].Summary = model.CollectorNotApplicable, notListening
		states[index].RetryAfter, states[index].ExitCode = time.Time{}, nil
	}
	return a.store.SaveCollectorStates(ctx, states)
}

// username is the name of the user, which is never sent to a model.
func username() string {
	if current, err := user.Current(); err == nil && current.Username != "" {
		return current.Username
	}
	return os.Getenv("USER")
}
