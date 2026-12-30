package collector

import (
	"context"
	"os/exec"
	"path/filepath"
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
