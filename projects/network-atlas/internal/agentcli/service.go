package agentcli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	// AskTimeout bounds one prompt. Two of them, with the time a CLI has to
	// stop, stay below the two minutes that a request to the server may take.
	AskTimeout = 55 * time.Second
	// listTimeout bounds reading the models.
	listTimeout = 30 * time.Second

	// MaxPrompt is the longest accepted prompt in bytes. Linux passes no
	// argument of 128 KiB or more.
	MaxPrompt = 128<<10 - 1

	checkPrompt = "Reply with the word OK and nothing else."

	// What a run leaves behind is for this user only.
	privateDir  = 0o700
	privateFile = 0o600
)

var (
	errNotFound = errors.New("not found on PATH")
	errSilent   = errors.New("it printed nothing")
	errClosed   = errors.New("the program is shutting down")
)

// Settings is the part of model.SettingsStore that a Service uses. The settings
// are read again for each call.
type Settings interface {
	Settings(ctx context.Context) (model.Settings, error)
}

// Reply is what a CLI answered. CLI and Model are set when Ask fails too.
type Reply struct {
	CLI   string
	Model string
	Text  string
	// Started is whether the CLI ran, so that a prompt may have been sent.
	Started bool
}

// history is what is known about the use of a CLI since the process started.
type history struct {
	check   *model.CLICheck
	success time.Time
}

// Service implements model.AgentCLI over the configured CLI.
type Service struct {
	settings    Settings
	askTimeout  time.Duration
	listTimeout time.Duration
	now         func() time.Time

	mu      sync.Mutex
	history map[CLI]history

	catalogue catalogue

	// life ends with Close, and running counts the CLIs that are out. closing
	// guards the start of each against Close.
	life    context.Context
	end     context.CancelFunc
	closing sync.Mutex
	running sync.WaitGroup
}

var _ model.AgentCLI = (*Service)(nil)

// New returns a Service. It starts no CLI.
func New(settings Settings) *Service {
	life, end := context.WithCancel(context.Background())
	return &Service{
		settings: settings, askTimeout: AskTimeout, listTimeout: listTimeout, now: time.Now,
		history: map[CLI]history{}, life: life, end: end,
	}
}

// Close stops every CLI that is running, those that list models too, and
// returns once they are gone and their directories are removed. No CLI starts
// after it.
func (s *Service) Close() {
	s.closing.Lock()
	s.end()
	s.closing.Unlock()
	s.running.Wait()
}

// hold returns a context for running a CLI, which also ends with Close, and the
// function that says the CLI is gone. It fails once the Service is closed.
func (s *Service) hold(ctx context.Context) (context.Context, func(), error) {
	s.closing.Lock()
	defer s.closing.Unlock()
	if s.life.Err() != nil {
		return nil, nil, errClosed
	}
	s.running.Add(1)
	held, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.life, cancel)
	return held, func() {
		stop()
		cancel()
		s.running.Done()
	}, nil
}

// configured reads which CLI and model to use and whether AI is on.
func (s *Service) configured(ctx context.Context) (CLI, model.AISettings, error) {
	settings, err := s.settings.Settings(ctx)
	if err != nil {
		return "", model.AISettings{}, err
	}
	cli, known := Parse(settings.AI.CLI)
	if !known {
		return "", settings.AI, fmt.Errorf("%w: unknown agent CLI", model.ErrInvalid)
	}
	return cli, settings.AI, nil
}

// find returns the absolute path of the CLI. It runs nothing.
func (c CLI) find() (string, error) {
	path, err := exec.LookPath(string(c))
	if err != nil {
		return "", fmt.Errorf("%s: %w", c, errNotFound)
	}
	return filepath.Abs(path)
}

// Info implements model.AgentCLI. It only looks for the program: starting it,
// even for its version, could make it connect.
func (s *Service) Info(ctx context.Context) model.CLIInfo {
	cli, settings, err := s.configured(ctx)
	if err != nil {
		return model.CLIInfo{CLI: settings.CLI}
	}
	info := model.CLIInfo{CLI: string(cli)}
	if path, err := cli.find(); err == nil {
		info.Path, info.Found = path, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	known := s.history[cli]
	info.LastSuccessAt = known.success
	if known.check != nil {
		check := *known.check
		info.LastCheck = &check
	}
	return info
}

// Check implements model.AgentCLI. When the CLI took too long it returns the
// failed CLICheck together with an error that wraps context.DeadlineExceeded. A
// check that the caller gave up on is not kept.
func (s *Service) Check(ctx context.Context) (model.CLICheck, error) {
	cli, settings, err := s.enabled(ctx)
	if err != nil {
		return model.CLICheck{}, err
	}
	started := s.now()
	_, err = s.ask(ctx, cli, settings.Model, checkPrompt)
	if ctx.Err() != nil && err != nil {
		return model.CLICheck{}, err
	}
	check := model.CLICheck{At: started, OK: err == nil, DurationMS: s.now().Sub(started).Milliseconds()}
	if err != nil {
		check.Error = err.Error()
	}
	s.mu.Lock()
	known := s.history[cli]
	known.check = &check
	s.history[cli] = known
	s.mu.Unlock()
	if errors.Is(err, context.DeadlineExceeded) {
		return check, err
	}
	return check, nil
}

// Ask runs one prompt and returns what the CLI printed. It returns
// model.ErrDisabled while AI is off. The prompt must not start with a hyphen.
func (s *Service) Ask(ctx context.Context, prompt string) (Reply, error) {
	cli, settings, err := s.enabled(ctx)
	if err != nil {
		return Reply{}, err
	}
	return s.ask(ctx, cli, settings.Model, prompt)
}

func (s *Service) enabled(ctx context.Context) (CLI, model.AISettings, error) {
	cli, settings, err := s.configured(ctx)
	if err == nil && !settings.Enabled {
		err = model.ErrDisabled
	}
	return cli, settings, err
}

func (s *Service) ask(ctx context.Context, cli CLI, name, prompt string) (Reply, error) {
	reply := Reply{CLI: string(cli), Model: cli.sanitizeModel(name)}
	if prompt == "" || prompt[0] == '-' || len(prompt) > MaxPrompt || strings.ContainsRune(prompt, 0) {
		return reply, fmt.Errorf("%w: the prompt cannot be passed to %s", model.ErrInvalid, cli)
	}
	ctx, release, err := s.hold(ctx)
	if err != nil {
		return reply, err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, s.askTimeout)
	defer cancel()
	start, done, err := prepare(cli)
	if err != nil {
		return reply, err
	}
	defer done()
	reply.Text, reply.Started, err = start.run(ctx, start.promptArguments(prompt, reply.Model))
	if err == nil && strings.TrimSpace(reply.Text) == "" {
		err = start.failure(ctx, errSilent, "")
	}
	if err != nil {
		return reply, err
	}
	s.succeeded(cli)
	return reply, nil
}

func (s *Service) succeeded(cli CLI) {
	s.mu.Lock()
	defer s.mu.Unlock()
	known := s.history[cli]
	known.success = s.now()
	s.history[cli] = known
}

// prepare finds the CLI and makes the directories for a run. done removes them
// with everything the run left in them.
func prepare(cli CLI) (start invocation, done func(), err error) {
	start = invocation{cli: cli}
	if start.path, err = cli.find(); err != nil {
		return start, nil, err
	}
	root, err := os.MkdirTemp("", "network-atlas-ai-")
	if err != nil {
		return start, nil, err
	}
	done = func() { _ = os.RemoveAll(root) }
	if err = start.furnish(root); err != nil {
		done()
		return start, nil, err
	}
	return start, done, nil
}

// furnish makes the directories of a run below root.
func (i *invocation) furnish(root string) error {
	i.dir = filepath.Join(root, "work")
	if err := os.Mkdir(i.dir, privateDir); err != nil {
		return err
	}
	if i.cli != Copilot {
		return nil
	}
	i.home = filepath.Join(root, "home")
	return makeCopilotHome(i.home)
}
