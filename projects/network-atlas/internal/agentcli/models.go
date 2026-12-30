package agentcli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	// listLifetime is how long the models of copilot are kept.
	listLifetime = time.Hour
	// listRetry is how long after a failure the models are not read again
	// unasked.
	listRetry = 5 * time.Minute
)

// copilotFallback stands in for the models of copilot until they were read. It
// is the only list of versions, and needs a release to change.
var copilotFallback = []model.AIModel{
	{ID: CopilotAuto, Name: "Auto"},
	{ID: "claude-opus-5", Name: "Claude Opus 5"},
	{ID: "claude-sonnet-5", Name: "Claude Sonnet 5"},
	{ID: "claude-haiku-4.5", Name: "Claude Haiku 4.5"},
	{ID: "gpt-5.6-sol", Name: "GPT-5.6 Sol"},
	{ID: "gemini-3.7-flash", Name: "Gemini 3.7 Flash"},
}

// catalogue holds the models that copilot listed last.
type catalogue struct {
	mu       sync.Mutex
	models   []model.AIModel
	readAt   time.Time
	failedAt time.Time
	// running is the listing in flight, if there is one.
	running *listingRun
}

// listingRun is one time that copilot is asked for its models.
type listingRun struct {
	done chan struct{} // closed when it ended
	err  error         // to be read only after done
}

// list returns the best list there is without asking copilot.
func (c *catalogue) list(now time.Time) model.ModelList {
	c.mu.Lock()
	defer c.mu.Unlock()
	result := model.ModelList{CLI: string(Copilot), Source: model.ModelsFromFallback, Models: slices.Clone(copilotFallback)}
	if len(c.models) > 0 {
		result.Source, result.Models = model.ModelsFromStale, slices.Clone(c.models)
	}
	if c.fresh(now) {
		result.Source = model.ModelsFromCLI
	}
	return result
}

// fresh reports whether the list is the current one of copilot. The caller holds
// the lock.
func (c *catalogue) fresh(now time.Time) bool {
	return len(c.models) > 0 && c.failedAt.IsZero() && now.Sub(c.readAt) < listLifetime
}

// join returns the listing that a caller has to wait for, or nil when the list
// there is will do. It is the one in flight if there is one, else one that start
// begins: always for a refresh, and otherwise when the list is not current and
// no listing failed a short while ago.
func (c *catalogue) join(now time.Time, refresh bool, start func(*listingRun)) *listingRun {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !refresh && c.fresh(now) {
		return nil
	}
	if c.running == nil {
		if !refresh && !c.failedAt.IsZero() && now.Sub(c.failedAt) < listRetry {
			return nil
		}
		c.running = &listingRun{done: make(chan struct{})}
		go start(c.running)
	}
	return c.running
}

// finish keeps the outcome of the listing in flight and wakes those who wait.
func (c *catalogue) finish(run *listingRun, models []model.AIModel, err error, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.storeLocked(models, err, now)
	c.running, run.err = nil, err
	close(run.done)
}

// storeLocked keeps the outcome of reading the models.
func (c *catalogue) storeLocked(models []model.AIModel, err error, now time.Time) {
	if err != nil {
		c.failedAt = now
		return
	}
	c.models, c.readAt, c.failedAt = models, now, time.Time{}
}

// Models implements model.AgentCLI. The models of claude are its aliases. Those
// of copilot are read from the CLI when AI is on and the list is older than an
// hour or refresh is set; otherwise the last list answers, or the fallback. A
// caller that needs a listing while one is in flight waits for that one. A
// caller that gives up does not stop it.
//
// A refresh returns model.ErrDisabled while AI is off, and an error that wraps
// context.DeadlineExceeded, together with the list there is, when copilot took
// too long. Any other failure to read only shows in the source of the list.
func (s *Service) Models(ctx context.Context, name string, refresh bool) (model.ModelList, error) {
	configured, settings, err := s.configured(ctx)
	if err != nil && (name == "" || !errors.Is(err, model.ErrInvalid)) {
		return model.ModelList{}, err
	}
	cli, known := Parse(name)
	switch {
	case name == "":
		cli = configured
	case !known:
		return model.ModelList{}, fmt.Errorf("%w: unknown agent CLI", model.ErrInvalid)
	}
	if refresh && !settings.Enabled {
		return model.ModelList{}, model.ErrDisabled
	}
	if cli == Claude {
		return model.ModelList{CLI: string(cli), Source: model.ModelsFromCLI, Models: slices.Clone(claudeModels)}, nil
	}
	if !settings.Enabled {
		return s.catalogue.list(s.now()), nil
	}
	err = s.readModels(ctx, refresh)
	return s.catalogue.list(s.now()), err
}

// readModels has copilot asked for its models, if that is needed, and waits.
// Its error is one that the caller should see.
func (s *Service) readModels(ctx context.Context, refresh bool) error {
	if ctx.Err() != nil {
		return gaveUp(ctx)
	}
	timeout := s.listTimeout
	run := s.catalogue.join(s.now(), refresh, func(run *listingRun) {
		// The listing is for every caller, so none of them can stop it. Close does.
		models, err := s.listWithin(context.WithoutCancel(ctx), timeout)
		s.catalogue.finish(run, models, err, s.now())
	})
	if run == nil {
		return nil
	}
	select {
	case <-run.done:
	case <-ctx.Done():
		return gaveUp(ctx)
	}
	if refresh && errors.Is(run.err, context.DeadlineExceeded) {
		return run.err
	}
	return nil
}

// listWithin asks copilot for its models, for at most timeout.
func (s *Service) listWithin(ctx context.Context, timeout time.Duration) ([]model.AIModel, error) {
	ctx, release, err := s.hold(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return listCopilotModels(ctx)
}

func gaveUp(ctx context.Context) error {
	return fmt.Errorf("waiting for the models of copilot: %w", ctx.Err())
}

func listCopilotModels(ctx context.Context) ([]model.AIModel, error) {
	start, done, err := prepare(Copilot)
	if err != nil {
		return nil, err
	}
	defer done()
	return start.copilotModels(ctx)
}
