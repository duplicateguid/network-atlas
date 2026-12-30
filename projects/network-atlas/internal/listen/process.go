package listen

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unicode"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/parse"
)

const (
	// maxErrorText bounds what is kept of the error output, of which the end
	// matters, and maxReason what a state says of it.
	maxErrorText = 4096
	maxReason    = 200
)

// outcome says how a run of a tool ended.
type outcome struct {
	reason   string // why it ended, with the last line of its error output
	exitCode *int   // nil when the tool did not start or was killed
}

// run runs the tool once and delivers what it says. It calls started once the
// tool runs, and returns when the tool, its children and everything that reads
// from them are done.
func (l *listener) run(ctx context.Context, path string, target *delivery, started func()) outcome {
	seen := make(chan model.Observation, maxBatch)
	stderr := &tail{limit: maxErrorText}
	command := exec.CommandContext(ctx, path, l.command[1:]...)
	// Writers instead of pipes let Wait do the reading, so that it can give up
	// on output that a child of the tool holds open.
	command.Stdout = &lineWriter{limit: maxLine, take: func(line string) error {
		observation, ok := l.parse(line, parse.Capture{Tier: model.TierListen, At: l.now()})
		if !ok {
			return nil
		}
		select {
		case seen <- observation:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	command.Stderr = stderr
	// A process group of its own lets the tool be stopped with its children.
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return signalGroup(command, syscall.SIGTERM) }
	command.WaitDelay = l.grace
	if err := command.Start(); err != nil {
		return outcome{reason: err.Error()}
	}

	var err error
	go func() {
		// Closing the channel ends the delivery below, after the last writer.
		defer close(seen)
		err = command.Wait()
		// Children that outlived the tool go too. There are none as a rule.
		_ = signalGroup(command, syscall.SIGKILL)
	}()
	started()
	target.deliver(ctx, seen)
	return outcomeOf(command, err, stderr.lastLine())
}

// signalGroup signals the tool and its children.
func signalGroup(command *exec.Cmd, signal syscall.Signal) error {
	err := syscall.Kill(-command.Process.Pid, signal)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}

func outcomeOf(command *exec.Cmd, err error, said string) outcome {
	reason := "it ended"
	if err != nil {
		reason = err.Error()
	}
	if said != "" {
		reason += "; " + said
	}
	result := outcome{reason: reason}
	if code := command.ProcessState.ExitCode(); code >= 0 {
		result.exitCode = &code
	}
	return result
}

// tail is a writer that keeps the end of what it is given.
type tail struct {
	limit int
	held  []byte
}

func (t *tail) Write(data []byte) (int, error) {
	t.held = append(t.held, data...)
	if extra := len(t.held) - t.limit; extra > 0 {
		t.held = append(t.held[:0], t.held[extra:]...)
	}
	return len(data), nil
}

// lastLine is the last line that says something, fit to be shown. A device may
// have worded part of it.
func (t *tail) lastLine() string {
	text := strings.TrimSpace(string(t.held))
	text = text[strings.LastIndexByte(text, '\n')+1:]
	text = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, strings.ToValidUTF8(text, ""))
	if runes := []rune(text); len(runes) > maxReason {
		text = string(runes[:maxReason])
	}
	return strings.TrimSpace(text)
}
