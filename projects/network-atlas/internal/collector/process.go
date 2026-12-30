package collector

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	// stopGrace is how long a tool has to exit once it was asked to, and how
	// long a child of it may hold on to its output, before both are killed.
	stopGrace = 2 * time.Second

	exitUnknown = 1
	// exitSignal is what a shell adds to the number of the signal that ended a
	// command.
	exitSignal = 128
)

// commandResult is what a command printed and its exit status, which is not 0
// for one that was stopped.
type commandResult struct {
	stdout   string
	stderr   string
	exitCode int
}

// executor finds and runs commands. It is safe for concurrent use.
type executor interface {
	lookPath(name string) (string, error)
	// run stops the command when ctx ends.
	run(ctx context.Context, path string, args ...string) commandResult
}

type systemExecutor struct{ grace time.Duration }

func (systemExecutor) lookPath(name string) (string, error) { return exec.LookPath(name) }

func (s systemExecutor) run(ctx context.Context, path string, args ...string) commandResult {
	command := exec.CommandContext(ctx, path, args...)
	var stdout, stderr strings.Builder
	command.Stdout, command.Stderr = &stdout, &stderr
	// A process group of its own lets the tool be stopped with its children. It
	// is asked first, so that it can still print what it has.
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return signalGroup(command, syscall.SIGTERM) }
	command.WaitDelay = s.grace
	err := command.Run()
	if command.Process != nil {
		// Children that outlived the tool go too. There are none as a rule.
		_ = signalGroup(command, syscall.SIGKILL)
	}
	if err != nil && stderr.Len() == 0 && ctx.Err() == nil {
		stderr.WriteString(err.Error())
	}
	return commandResult{stdout: stdout.String(), stderr: stderr.String(), exitCode: exitCodeOf(command, err)}
}

func exitCodeOf(command *exec.Cmd, err error) int {
	if err == nil {
		return 0
	}
	if command.ProcessState == nil {
		return exitUnknown
	}
	if status, ok := command.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return exitSignal + int(status.Signal())
	}
	return max(command.ProcessState.ExitCode(), exitUnknown)
}

// signalGroup signals a tool and its children.
func signalGroup(command *exec.Cmd, signal syscall.Signal) error {
	err := syscall.Kill(-command.Process.Pid, signal)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}
