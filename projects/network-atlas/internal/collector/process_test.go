package collector

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSystemExecutor(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is unavailable")
	}
	missing := filepath.Join(t.TempDir(), "missing")
	tests := []struct {
		name, path, script string
		want               commandResult
	}{
		{"succeeds", shell, "printf output", commandResult{stdout: "output"}},
		{"fails", shell, "printf output; printf error >&2; exit 3", commandResult{stdout: "output", stderr: "error", exitCode: 3}},
		{"is killed", shell, "kill -9 $$", commandResult{stderr: "signal: killed", exitCode: 137}},
		{"does not start", missing, "", commandResult{stderr: "fork/exec " + missing + ": no such file or directory", exitCode: 1}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := systemExecutor{grace: stopGrace}.run(t.Context(), test.path, "-c", test.script)
			equal(t, "result", got, test.want)
		})
	}
}

// A script that would run for a minute, and children that hold on to its
// output, must not keep the executor. The test times out if they do.
func TestSystemExecutorStops(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is unavailable")
	}
	executor := systemExecutor{grace: 20 * time.Millisecond}
	for name, script := range map[string]string{
		"asked to":        "sleep 60",
		"deaf to signals": "trap '' TERM; sleep 60 & wait; sleep 60",
		"exits cleanly":   "trap 'exit 0' TERM; sleep 60 & wait",
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer cancel()
			began := time.Now()
			if result := executor.run(ctx, shell, "-c", script); result.exitCode == 0 {
				t.Errorf("a stopped command succeeded: %+v", result)
			}
			if took := time.Since(began); took > 30*time.Second {
				t.Errorf("it took %s", took)
			}
		})
	}
	t.Run("child keeps the output", func(t *testing.T) {
		if result := executor.run(t.Context(), shell, "-c", "sleep 60 & exit 0"); result.exitCode == 0 {
			t.Errorf("output that was cut off counts as whole: %+v", result)
		}
	})
}

// A child that no longer holds the output does not keep the executor waiting,
// so only the last signal to the group removes it.
func TestSystemExecutorKillsLeftovers(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is unavailable")
	}
	result := systemExecutor{grace: stopGrace}.run(t.Context(), shell, "-c", "sleep 60 >/dev/null 2>&1 & echo $!")
	pid, err := strconv.Atoi(strings.TrimSpace(result.stdout))
	if err != nil {
		t.Fatalf("no child pid in %+v: %v", result, err)
	}
	// The signal takes effect a moment after it is sent.
	for deadline := time.Now().Add(10 * time.Second); running(t, pid); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("child %d outlived its command", pid)
		}
	}
}

// running reports whether a process exists and has not exited. One that nothing
// has reaped yet has exited.
func running(t *testing.T, pid int) bool {
	t.Helper()
	stat, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	// The state follows the name, which is in parentheses and may hold any.
	state := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
	return len(state) > 0 && state[0] != "Z" && state[0] != "X"
}
