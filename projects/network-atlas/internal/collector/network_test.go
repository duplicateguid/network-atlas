package collector

import (
	"testing"
	"testing/synctest"

	"udit.ca/network-atlas/internal/model"
)

func TestPrivateNetwork(t *testing.T) {
	for cidr, want := range map[string]string{
		"192.168.4.0/22": "192.168.4.0/22", "10.20.30.0/24": "10.20.30.0/24", "172.16.0.0/16": "172.16.0.0/16",
		"192.168.4.9/24": "192.168.4.0/24",
		"172.32.0.0/16":  "", "8.8.8.0/24": "", "192.0.0.0/8": "", "fdb3::/64": "", "not-a-network": "", "10.0.0.1": "",
	} {
		prefix, private := privateNetwork(cidr)
		equal(t, cidr+" is private", private, want != "")
		if private {
			equal(t, "network", prefix.String(), want)
		}
	}
}

// A runner without subnets must not send anything.
func TestNothingIsSentWithoutSubnets(t *testing.T) {
	for _, tier := range []model.Tier{sweep, inventory} {
		for name, cidrs := range map[string][]string{"none": nil, "public": {"8.8.8.0/24", "fd00::/64", "-iL"}} {
			t.Run(string(tier)+" "+name, func(t *testing.T) {
				tools := &fakeTools{answers: map[string]commandResult{
					"ip -4 route show proto": {stdout: "192.168.50.0/24 dev eth0\n"},
					"ip neigh":               {stdout: "192.168.50.1 dev eth0 REACHABLE\n"},
				}}
				result := mustRun(t, newTestRunner(t, tools), request(tier, cidrs...))
				for _, tool := range []string{toolProbe, "avahi-browse", toolLookup} {
					equalLists(t, tool, tools.ran(tool), nil)
				}
				equal(t, "probed", len(result.Probed), 0)
				skipped := []string{hostProbes.name}
				if tier == inventory {
					skipped = []string{serviceBrowse.name, nameLookups.name}
				}
				for _, name := range skipped {
					state := stateOf(t, result, name)
					checkStatus(t, state, model.CollectorNotApplicable, 0)
					equal(t, "summary", state.Summary, noApprovedSubnets)
				}
				equal(t, "complete", hasCapture(result.Directory, marker), true)
			})
		}
	}
}

func TestOnlyTheGivenSubnetsAreProbed(t *testing.T) {
	tools := &fakeTools{answers: map[string]commandResult{
		"ip -4 route show proto": {stdout: "192.168.99.0/24 dev eth9\n"},
		"nmap":                   {stdout: hostsFound},
	}}
	result := mustRun(t, newTestRunner(t, tools), request(sweep, home, "192.168.50.9/24", "8.8.8.0/24", lab))
	equalLists(t, "scans", tools.ran(toolProbe), []string{
		"nmap -sn -R --max-retries 1 --host-timeout 10s " + lab, "nmap -sn -R --max-retries 1 --host-timeout 10s " + home,
	})
	equalLists(t, "probed", cidrsOf(result.Probed), []string{home, lab})
	contains(t, readCapture(t, result.Directory, "nmap-8.8.8.0_24"), "Skipped non-private")
	state := stateOf(t, result, hostProbes.name)
	checkStatus(t, state, model.CollectorOK, 0)
	equal(t, "summary", state.Summary, "4 answered")
	equal(t, "file", state.SourceFile, "")
}

func TestScansThatFail(t *testing.T) {
	hung, broken := commandResult{stdout: hostsFound, stderr: hangs}, commandResult{stderr: "no route\n", exitCode: 1}
	const onHome, onLab = "nmap -sn -R --max-retries 1 --host-timeout 10s " + home, "nmap -sn -R --max-retries 1 --host-timeout 10s " + lab
	tests := []struct {
		name    string
		answers map[string]commandResult
		missing []string
		status  model.CollectorStatus
		summary string
		probed  []string
	}{
		{
			"one times out", map[string]commandResult{onHome: hung}, nil, model.CollectorFailed,
			"2 answered · 192.168.50.0/24: No answer within the deadline.", []string{lab},
		},
		{
			"one fails", map[string]commandResult{onLab: broken}, nil, model.CollectorFailed,
			"0 answered · 10.20.30.0/24: no route", []string{home},
		},
		{
			"all time out", map[string]commandResult{toolProbe: hung}, nil, model.CollectorTimeout,
			"4 answered · 192.168.50.0/24: No answer within the deadline. · 10.20.30.0/24: No answer within the deadline.", nil,
		},
		{"no nmap", nil, []string{toolProbe}, model.CollectorUnavailable, "nmap is not installed.", nil},
		{"no neighbour table", map[string]commandResult{"ip neigh": broken}, nil, model.CollectorOK, "0 answered", nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tools := &fakeTools{answers: test.answers, missing: test.missing}
				result := mustRun(t, newTestRunner(t, tools), request(sweep, home, lab))
				state := stateOf(t, result, hostProbes.name)
				equal(t, "status", state.Status, test.status)
				equal(t, "summary", state.Summary, test.summary)
				equalLists(t, "probed", cidrsOf(result.Probed), test.probed)
				equal(t, "captures", hasCapture(result.Directory, homeScan) && hasCapture(result.Directory, labScan), true)
			})
		})
	}
}

func TestNameLookups(t *testing.T) {
	const neighbours = "192.168.50.10 dev eth0 lladdr 00:00:5e:00:53:01 STALE\n" +
		"192.168.50.9 dev eth0 lladdr 00:00:5e:00:53:02 REACHABLE\n" +
		"192.168.50.9 dev wlan0 lladdr 00:00:5e:00:53:02 STALE\n" +
		"192.168.50.11 dev eth0 FAILED\n192.168.50.12 dev eth0 INCOMPLETE\n" +
		"172.17.0.2 dev docker0 lladdr 00:00:5e:00:53:03 REACHABLE\nfe80::1 dev eth0 REACHABLE\n"
	refused := commandResult{stderr: "Daemon not running\n", exitCode: 1}
	tests := []struct {
		name    string
		answers map[string]commandResult
		status  model.CollectorStatus
		summary string
		text    string
	}{
		{
			"some are named", map[string]commandResult{
				toolLookup + " 192.168.50.9": {stdout: "192.168.50.9\ttv.local\n"}, toolLookup: {stderr: hangs},
			}, model.CollectorOK, "1 of 2 named",
			"Address: 192.168.50.9\n192.168.50.9\ttv.local\nExit status: 0\n\n" +
				"Address: 192.168.50.10\nTimed out after 2 seconds\nExit status: 124\n\n",
		},
		{
			"none answers", map[string]commandResult{toolLookup: {stderr: hangs}}, model.CollectorOK, "0 of 2 named",
			"Address: 192.168.50.9\nTimed out after 2 seconds\nExit status: 124\n\n" +
				"Address: 192.168.50.10\nTimed out after 2 seconds\nExit status: 124\n\n",
		},
		{
			"all are refused", map[string]commandResult{toolLookup: refused}, model.CollectorFailed, "Daemon not running",
			"Address: 192.168.50.9\nDaemon not running\nExit status: 1\n\n" +
				"Address: 192.168.50.10\nDaemon not running\nExit status: 1\n\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				test.answers["ip neigh"] = commandResult{stdout: neighbours}
				result := mustRun(t, newTestRunner(t, &fakeTools{answers: test.answers}), request(inventory, home))
				state := stateOf(t, result, nameLookups.name)
				checkStatus(t, state, test.status, 0)
				equal(t, "summary", state.Summary, test.summary)
				equal(t, "capture", readCapture(t, result.Directory, nameLookups.name), test.text)
			})
		})
	}
}

func TestShellJoin(t *testing.T) {
	equal(t, "command", shellJoin([]string{"tool", "", "two words", "it's", "plain-1"}), `tool '' 'two words' 'it'\''s' plain-1`)
}
