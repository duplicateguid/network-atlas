package collector

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const day = 24 * time.Hour

func TestCollectorIsPausedAfterTimeouts(t *testing.T) {
	const name = "bluetooth-controller"
	synctest.Test(t, func(t *testing.T) {
		tools := &fakeTools{answers: map[string]commandResult{"bluetoothctl show": {stdout: "partial", stderr: hangs}}}
		runner := newTestRunner(t, tools)
		start := time.Now()
		// daily runs the inventory at the same time on a day after the start.
		daily := func(after int) model.CollectorState {
			time.Sleep(time.Until(start.Add(time.Duration(after) * day)))
			tools.forget()
			result := mustRun(t, runner, request(inventory))
			ran := len(tools.ran("bluetoothctl show")) == 1
			if hasCapture(result.Directory, name) != ran {
				t.Errorf("day %d: ran %t, which the captures do not show", after, ran)
			}
			checkStatus(t, stateOf(t, result, "bluetooth-paired"), model.CollectorOK, 0)
			return stateOf(t, result, name)
		}
		first := daily(0)
		checkStatus(t, first, model.CollectorTimeout, 1)
		equal(t, "exit code", *first.ExitCode, exitTimeout)
		equal(t, "duration", first.DurationMS, bluetoothTimeout.Milliseconds())
		equal(t, "summary", first.Summary, "No answer within the deadline.")
		checkStatus(t, daily(1), model.CollectorTimeout, 2)

		paused := daily(2)
		checkStatus(t, paused, model.CollectorPaused, 3)
		equal(t, "summary", paused.Summary, "Timed out 3 runs in a row.")
		equal(t, "pause", paused.RetryAfter.Sub(paused.LastRunAt), inventoryPause)
		equal(t, "state while paused", daily(3), paused)
		equal(t, "state while paused", daily(4), paused)

		again := daily(5)
		checkStatus(t, again, model.CollectorPaused, 4)
		equal(t, "longer pause", again.RetryAfter.Sub(again.LastRunAt), 2*inventoryPause)
		equal(t, "state while paused", daily(10), again)

		tools.answers = nil
		checkStatus(t, daily(11), model.CollectorOK, 0)
	})
}

func TestOtherOutcomesEndASeriesOfTimeouts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tools := &fakeTools{answers: map[string]commandResult{"lspci": {stderr: hangs}}}
		runner := newTestRunner(t, tools)
		mustRun(t, runner, request(inventory))
		checkStatus(t, stateOf(t, mustRun(t, runner, request(inventory)), "pci-devices"), model.CollectorTimeout, 2)
		tools.answers["lspci"] = commandResult{exitCode: 1}
		checkStatus(t, stateOf(t, mustRun(t, runner, request(inventory)), "pci-devices"), model.CollectorFailed, 0)
		tools.answers["lspci"] = commandResult{stderr: hangs}
		checkStatus(t, stateOf(t, mustRun(t, runner, request(inventory)), "pci-devices"), model.CollectorTimeout, 1)
	})
}

func TestPauseOutlivesARestart(t *testing.T) {
	tests := []struct {
		name   string
		status model.CollectorStatus
		left   time.Duration
		runs   bool
	}{
		{"paused", model.CollectorPaused, time.Hour, false},
		{"over", model.CollectorPaused, -time.Second, true},
		{"about to be over", model.CollectorPaused, pauseSlack, true},
		{"from a clock that was ahead", model.CollectorPaused, longestPause + time.Hour, true},
		{"not paused", model.CollectorTimeout, time.Hour, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tools := &fakeTools{}
			at := time.Date(2026, 12, 30, 6, 0, 0, 0, time.UTC)
			runner := newTestRunner(t, tools, model.CollectorState{
				Name: hostProbes.name, Status: test.status, ConsecutiveTimeouts: 3, RetryAfter: at.Add(test.left),
			})
			runner.now = func() time.Time { return at }
			result := mustRun(t, runner, request(sweep, home))
			equal(t, "runs", len(tools.ran(toolProbe)) == 1, test.runs)
			equal(t, "probed", len(result.Probed) == 1, test.runs)
			equal(t, "paused", stateOf(t, result, hostProbes.name).Status == model.CollectorPaused, !test.runs)
		})
	}
}

func TestPauseAfter(t *testing.T) {
	tests := []struct {
		tier     model.Tier
		timeouts int
		want     time.Duration
	}{
		{sweep, 3, time.Hour},
		{sweep, 5, 4 * time.Hour},
		{sweep, 1000, longestPause},
		{inventory, 3, 3 * day},
		{inventory, 5, longestPause},
	}
	for _, test := range tests {
		equal(t, string(test.tier), pauseAfter(test.tier, test.timeouts), test.want)
	}
}

func TestToolsOfTheOtherNetworkManager(t *testing.T) {
	const usesNetworkManager = "This machine uses NetworkManager."
	tests := []struct {
		name string
		// states are those of NetworkManager and systemd-networkd.
		states         string
		missing        bool
		nmcli, network string
	}{
		{name: "NetworkManager", states: "active\ninactive\n", network: usesNetworkManager},
		{name: "networkd", states: "inactive\nactive\n", nmcli: "This machine uses systemd-networkd."},
		{name: "neither", states: "unknown\ninactive\n", nmcli: "NetworkManager is not running.", network: "systemd-networkd is not running."},
		{name: "both", states: "active\nactive\n"},
		{name: "failed", states: "active\nfailed\n"},
		{name: "no answer", states: ""},
		{name: "no systemctl", states: "active\ninactive\n", missing: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tools := &fakeTools{answers: map[string]commandResult{"systemctl": {stdout: test.states, exitCode: 3}}}
			if test.missing {
				tools.missing = []string{"systemctl"}
			}
			result := mustRun(t, newTestRunner(t, tools), request(inventory, home))
			for name, reason := range map[string]string{
				"nmcli-status": test.nmcli, "nmcli-device-details": test.nmcli, "networkctl-status": test.network,
			} {
				state, want := stateOf(t, result, name), model.CollectorOK
				if reason != "" {
					want = model.CollectorNotApplicable
				}
				checkStatus(t, state, want, 0)
				equal(t, name+" summary", state.Summary, reason)
				equal(t, name+" has a capture", hasCapture(result.Directory, name), reason == "")
				equal(t, name+" ran", state.LastRunAt.IsZero(), reason != "")
			}
			equal(t, "networkctl runs", len(tools.ran("networkctl")) == 0, test.network != "")
		})
	}
}

func TestLastLine(t *testing.T) {
	for text, want := range map[string]string{
		"":                       "",
		"one\ntwo\n\n":           "two",
		"bad\xff \x07byte":       "bad byte",
		strings.Repeat("é", 300): strings.Repeat("é", maxSummary),
	} {
		equal(t, "last line", lastLine(text), want)
	}
}
