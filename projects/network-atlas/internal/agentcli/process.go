package agentcli

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	// stopGrace is how long a CLI has to exit once it was asked to, and how long
	// a child of it may hold on to its output, before both are killed.
	stopGrace = 2 * time.Second

	maxOutput = 256 << 10
	// maxLine bounds one ACP message. The one that lists the models also
	// describes every skill.
	maxLine = 8 << 20
	// maxReason bounds what an error says of the output of a CLI.
	maxReason = 200
)

// command prepares a start of the CLI in a process group of its own, so that it
// can be stopped with its children.
func (i invocation) command(ctx context.Context, arguments []string) *exec.Cmd {
	command := exec.CommandContext(ctx, i.path, arguments...)
	command.Dir, command.Env = i.dir, i.environment()
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return signalGroup(command, syscall.SIGTERM) }
	command.WaitDelay = stopGrace
	return command
}

// run runs the CLI and returns what it printed. started says whether there was
// anything to run.
func (i invocation) run(ctx context.Context, arguments []string) (output string, started bool, err error) {
	command := i.command(ctx, arguments)
	stdout, stderr := &capped{limit: maxOutput}, &capped{limit: maxOutput}
	command.Stdout, command.Stderr = stdout, stderr
	err = command.Run()
	if command.Process == nil {
		return "", false, i.failure(ctx, err, "")
	}
	// Children that outlived the CLI go too. There are none as a rule.
	_ = signalGroup(command, syscall.SIGKILL)
	// Output that a child held on to is no failure, unless the CLI was stopped.
	if err != nil && (ctx.Err() != nil || !errors.Is(err, exec.ErrWaitDelay)) {
		return "", true, i.failure(ctx, err, reason(stderr.String(), stdout.String()))
	}
	return stdout.String(), true, nil
}

// converse sends input to the CLI, hands each line of its output to read until
// that returns true, and stops the CLI.
func (i invocation) converse(ctx context.Context, arguments []string, input string, read func(line []byte) bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	command := i.command(ctx, arguments)
	stderr := &capped{limit: maxOutput}
	command.Stderr = stderr
	stdin, err := command.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return err
	}
	if err := command.Start(); err != nil {
		return i.failure(ctx, err, "")
	}
	// A CLI that never answers may leave a child holding the pipe open.
	unblock := context.AfterFunc(ctx, func() { _ = stdout.Close() })
	defer unblock()
	_, writeErr := io.WriteString(stdin, input)
	found, readErr := scan(stdout, read)
	failure := i.failure(ctx, cmp.Or(readErr, writeErr, errNoAnswer), "")
	cancel()
	_ = stdin.Close()
	_ = command.Wait()
	_ = signalGroup(command, syscall.SIGKILL)
	if found {
		return nil
	}
	if text := reason(stderr.String()); text != "" {
		return fmt.Errorf("%w; %s", failure, text)
	}
	return failure
}

var errNoAnswer = errors.New("it ended without an answer")

func scan(output io.Reader, read func(line []byte) bool) (bool, error) {
	scanner := bufio.NewScanner(output)
	scanner.Buffer(nil, maxLine)
	for scanner.Scan() {
		if read(scanner.Bytes()) {
			return true, nil
		}
	}
	return false, scanner.Err()
}

// failure describes why a CLI gave no answer. When ctx ended, that is the
// reason, and the error wraps ctx.Err().
func (i invocation) failure(ctx context.Context, err error, said string) error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("%s did not answer in time: %w", i.cli, ctx.Err())
	case ctx.Err() != nil:
		return fmt.Errorf("%s was stopped: %w", i.cli, ctx.Err())
	case said != "":
		return fmt.Errorf("%s failed: %w; %s", i.cli, err, said)
	}
	return fmt.Errorf("%s failed: %w", i.cli, err)
}

// signalGroup signals the CLI and its children.
func signalGroup(command *exec.Cmd, signal syscall.Signal) error {
	err := syscall.Kill(-command.Process.Pid, signal)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}

// capped keeps the start of what is written to it and drops the rest.
type capped struct {
	limit int
	held  bytes.Buffer
}

func (c *capped) Write(data []byte) (int, error) {
	c.held.Write(data[:min(len(data), c.limit-c.held.Len())])
	return len(data), nil
}

func (c *capped) String() string { return c.held.String() }

// reason is the last line of the first output that says anything, fit to be
// shown.
func reason(outputs ...string) string {
	for _, output := range outputs {
		text := strings.TrimSpace(strings.ToValidUTF8(output, ""))
		text = text[strings.LastIndexByte(text, '\n')+1:]
		text = strings.Map(func(r rune) rune {
			if unicode.IsPrint(r) {
				return r
			}
			return -1
		}, text)
		if runes := []rune(text); len(runes) > maxReason {
			text = string(runes[:maxReason])
		}
		if text != "" {
			return text
		}
	}
	return ""
}
