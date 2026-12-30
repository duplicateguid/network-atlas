package agentcli

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

var errTest = errors.New("test failure")

func TestClaudeCommandLine(t *testing.T) {
	for name, want := range map[string][]string{
		"default": nil,
		"haiku":   {modelFlag, "haiku"},
		"--evil":  nil,
		"auto":    nil,
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.install(Claude, "echo 'It is a lamp.'")
			hostile := question + ` $(touch /x) "; --tools default` + "\nline two"
			reply, err := New(using(Claude, name)).Ask(t.Context(), hostile)
			if err != nil || strings.TrimSpace(reply.Text) != "It is a lamp." || !reply.Started || reply.CLI != string(Claude) {
				t.Fatalf("reply = %+v, %v", reply, err)
			}
			expected := append([]string{promptFlag, hostile}, want...)
			expected = append(expected,
				"--system-prompt", systemPrompt, "--tools", "", "--disallowedTools", "mcp__*", "--strict-mcp-config",
				"--setting-sources", "", "--safe-mode", "--disable-slash-commands", "--no-chrome",
				"--permission-prompts", "none", "--no-session-persistence")
			if got := m.arguments(Claude); !slices.Equal(got, expected) {
				t.Errorf("arguments = %q\nwant %q", got, expected)
			}
			m.expectCleanTemp()
		})
	}
}

func TestCopilotCommandLine(t *testing.T) {
	m := newMachine(t)
	m.install(Copilot, sayOK)
	reply, err := New(using(Copilot, "haiku")).Ask(t.Context(), question)
	if err != nil || reply.Model != CopilotAuto {
		t.Fatalf("reply = %+v, %v", reply, err)
	}
	want := []string{
		promptFlag, question, modelFlag, CopilotAuto, "--silent",
		"--available-tools=" + noSuchTool, "--deny-tool=shell", "--deny-tool=write", "--deny-tool=read",
		"--deny-tool=url", "--deny-tool=memory",
		"--disallow-temp-dir", "--no-ask-user", "--no-custom-instructions", "--no-auto-update", "--sync-session=off",
		"--log-dir=" + m.directory(Copilot), "--disable-builtin-mcps",
	}
	if got := m.arguments(Copilot); !slices.Equal(got, want) {
		t.Errorf("arguments = %q\nwant %q", got, want)
	}
	m.expectCleanTemp()
}

func TestEnvironment(t *testing.T) {
	m := newMachine(t)
	t.Setenv("PWD", "/home/someone")
	t.Setenv("COPILOT_ALLOW_ALL", "true")
	t.Setenv("COPILOT_CUSTOM_INSTRUCTIONS_DIRS", "/x")
	t.Setenv("COPILOT_SKILLS_DIRS", "/y")
	t.Setenv("COPILOT_PROVIDERS_CONFIG", "/z")
	t.Setenv("CLAUDECODE", "1")
	for cli, testCase := range map[CLI]struct{ set, unset []string }{
		Claude: {[]string{"DISABLE_AUTOUPDATER", "ENABLE_CLAUDEAI_MCP_SERVERS"}, []string{"CLAUDECODE"}},
		Copilot: {
			[]string{"COPILOT_ALLOW_PROCESS_SPAWN", "COPILOT_AUTO_UPDATE", "COPILOT_PLUGIN_DIR_ONLY"},
			[]string{"COPILOT_CUSTOM_INSTRUCTIONS_DIRS", "COPILOT_SKILLS_DIRS", "COPILOT_PROVIDERS_CONFIG"},
		},
	} {
		m.install(cli, sayOK)
		if _, err := New(using(cli, "")).Ask(t.Context(), question); err != nil {
			t.Fatal(err)
		}
		environment := m.read(cli, ".env")
		for _, name := range testCase.set {
			if !strings.Contains(environment, " "+name+"=") {
				t.Errorf("%s: %s is not set", cli, name)
			}
		}
		for _, name := range testCase.unset {
			if strings.Contains(environment, " "+name+"=") {
				t.Errorf("%s: %s is set", cli, name)
			}
		}
		if strings.Contains(environment, "/home/someone") {
			t.Errorf("%s: PWD was passed on", cli)
		}
		if dir := m.directory(cli); !strings.HasPrefix(dir, m.temp) {
			t.Errorf("%s ran in %s", cli, dir)
		}
	}
	if strings.Contains(m.read(Copilot, ".env"), `COPILOT_ALLOW_ALL='true'`) ||
		strings.Contains(m.read(Copilot, ".env"), `COPILOT_ALLOW_ALL="true"`) {
		t.Error("the tools are allowed")
	}
}

func TestAskFailures(t *testing.T) {
	for name, testCase := range map[string]struct {
		script, prompt string
		started        bool
		want           string
	}{
		"exit status":          {"echo out; echo first >&2; echo 'Not signed in' >&2; exit 3", question, true, "claude failed: exit status 3; Not signed in"},
		"error on output":      {"echo 'API Error'; exit 1", question, true, "claude failed: exit status 1; API Error"},
		"nothing printed":      {"echo", question, true, "claude failed: it printed nothing"},
		"prompt like a flag":   {sayOK, "--help", false, "cannot be passed"},
		"empty prompt":         {sayOK, "", false, "cannot be passed"},
		"prompt with a zero":   {sayOK, "a\x00b", false, "cannot be passed"},
		"prompt that is large": {sayOK, strings.Repeat("a", MaxPrompt+1), false, "cannot be passed"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.install(Claude, testCase.script)
			service := New(using(Claude, ""))
			reply, err := service.Ask(t.Context(), testCase.prompt)
			if err == nil || !strings.Contains(err.Error(), testCase.want) || reply.Started != testCase.started {
				t.Errorf("reply = %+v, %v", reply, err)
			}
			if info := service.Info(t.Context()); !info.LastSuccessAt.IsZero() {
				t.Errorf("info = %+v", info)
			}
			m.expectCleanTemp()
		})
	}
}

func TestLongestPromptIsPassed(t *testing.T) {
	m := newMachine(t)
	m.install(Claude, sayOK)
	if _, err := New(using(Claude, "")).Ask(t.Context(), strings.Repeat("a", MaxPrompt)); err != nil {
		t.Fatal(err)
	}
}

func TestAskStopsAtTheDeadline(t *testing.T) {
	m := newMachine(t)
	m.install(Claude, hang)
	service := New(using(Claude, ""))
	service.askTimeout = 200 * time.Millisecond
	if _, err := service.Ask(t.Context(), question); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v", err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if reply, err := service.Ask(cancelled, question); !errors.Is(err, context.Canceled) || reply.Started {
		t.Errorf("cancelled: %+v, %v", reply, err)
	}
	m.expectCleanTemp()
}

func TestTwoPromptsStayBelowTheServerTimeout(t *testing.T) {
	if total := 2 * (AskTimeout + stopGrace); total >= 2*time.Minute {
		t.Errorf("a prompt and its retry may take %v", total)
	}
}

func TestNothingStartsWhileAIIsOff(t *testing.T) {
	for _, cli := range []CLI{Claude, Copilot} {
		m := newMachine(t)
		m.install(cli, sayOK)
		settings := using(cli, "")
		settings.value.Enabled = false
		service := New(settings)
		if _, err := service.Ask(t.Context(), question); !errors.Is(err, model.ErrDisabled) {
			t.Errorf("Ask: %v", err)
		}
		if _, err := service.Check(t.Context()); !errors.Is(err, model.ErrDisabled) {
			t.Errorf("Check: %v", err)
		}
		if _, err := service.Models(t.Context(), "", true); !errors.Is(err, model.ErrDisabled) {
			t.Errorf("refresh: %v", err)
		}
		if list, err := service.Models(t.Context(), "", false); err != nil || len(list.Models) == 0 {
			t.Errorf("Models: %+v, %v", list, err)
		}
		if info := service.Info(t.Context()); !info.Found {
			t.Errorf("info = %+v", info)
		}
		if got := m.starts(cli); got != 0 {
			t.Errorf("%s was started %d times", cli, got)
		}
	}
}

func TestInfoFindsTheCLIWithoutStartingIt(t *testing.T) {
	m := newMachine(t)
	service := New(using(Claude, ""))
	if info := service.Info(t.Context()); info.Found || info.Path != "" || info.CLI != string(Claude) {
		t.Errorf("info = %+v", info)
	}
	if reply, err := service.Ask(t.Context(), question); !errors.Is(err, errNotFound) || reply.Started {
		t.Errorf("reply = %+v, %v", reply, err)
	}
	m.install(Claude, sayOK)
	if info := service.Info(t.Context()); !info.Found || info.Path != filepath.Join(m.bin, "claude") || info.LastCheck != nil {
		t.Errorf("info = %+v", info)
	}
	if m.starts(Claude) != 0 {
		t.Error("the CLI was started")
	}
	for _, settings := range []*fakeSettings{{err: errTest}, using("other", "")} {
		if info := New(settings).Info(t.Context()); info.Found {
			t.Errorf("info = %+v", info)
		}
		if _, err := New(settings).Ask(t.Context(), question); err == nil {
			t.Error("Ask did not fail")
		}
	}
}

func TestCheckIsRemembered(t *testing.T) {
	m := newMachine(t)
	settings := using(Claude, "")
	service := New(settings)
	at := newClock(service)
	m.install(Claude, sayOK)
	good, err := service.Check(t.Context())
	if err != nil || !good.OK || !good.At.Equal(at.at) || good.Error != "" {
		t.Fatalf("check = %+v, %v", good, err)
	}
	worked := at.at
	at.at = at.at.Add(time.Hour)
	m.install(Claude, "echo 'signed out' >&2; exit 1")
	bad, err := service.Check(t.Context())
	if err != nil || bad.OK || !strings.Contains(bad.Error, "signed out") {
		t.Fatalf("check = %+v, %v", bad, err)
	}
	if info := service.Info(t.Context()); *info.LastCheck != bad || !info.LastSuccessAt.Equal(worked) {
		t.Errorf("info = %+v", info)
	}
	settings.value.CLI = string(Copilot)
	if info := service.Info(t.Context()); info.LastCheck != nil || !info.LastSuccessAt.IsZero() {
		t.Errorf("the other CLI has %+v", info)
	}
}

func TestCheckThatTakesTooLong(t *testing.T) {
	m := newMachine(t)
	m.install(Claude, hang)
	service := New(using(Claude, ""))
	service.askTimeout = 200 * time.Millisecond
	check, err := service.Check(t.Context())
	if !errors.Is(err, context.DeadlineExceeded) || check.OK || check.Error == "" {
		t.Errorf("check = %+v, %v", check, err)
	}
	if info := service.Info(t.Context()); info.LastCheck == nil || *info.LastCheck != check {
		t.Errorf("info = %+v", info)
	}
	service = New(using(Claude, ""))
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := service.Check(cancelled); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	if info := service.Info(t.Context()); info.LastCheck != nil {
		t.Errorf("a check that was given up on is kept: %+v", info.LastCheck)
	}
}

func TestSanitizeModel(t *testing.T) {
	for _, testCase := range []struct {
		cli        CLI
		name, want string
	}{
		{Claude, " opus ", "opus"}, {Claude, "", ClaudeDefault}, {Claude, "a b", ClaudeDefault},
		{Claude, CopilotAuto, ClaudeDefault}, {Claude, strings.Repeat("a", maxModelLength+1), ClaudeDefault},
		{Copilot, "gpt-5.6-sol", "gpt-5.6-sol"}, {Copilot, "opus", CopilotAuto}, {Copilot, "-x", CopilotAuto},
		{Copilot, ClaudeDefault, CopilotAuto},
	} {
		if got := testCase.cli.sanitizeModel(testCase.name); got != testCase.want {
			t.Errorf("%s: sanitizeModel(%q) = %q, want %q", testCase.cli, testCase.name, got, testCase.want)
		}
	}
}

func TestCloseStopsRunningCLIsAndStartsNoMore(t *testing.T) {
	m := newMachine(t)
	m.install(Claude, hang)
	service := New(using(Claude, ""))
	asked := make(chan error, 1)
	go func() {
		_, err := service.Ask(context.Background(), question)
		asked <- err
	}()
	for deadline := time.After(time.Minute); m.starts(Claude) == 0; {
		select {
		case <-deadline:
			t.Fatal("the CLI did not start")
		case <-time.After(5 * time.Millisecond):
		}
	}
	service.Close()
	// Close returns only once the run is over, so its directory is gone too.
	m.expectCleanTemp()
	if err := <-asked; !errors.Is(err, context.Canceled) {
		t.Errorf("Ask() = %v", err)
	}
	if _, err := service.Ask(context.Background(), question); !errors.Is(err, errClosed) {
		t.Errorf("Ask() after Close = %v", err)
	}
	if _, err := service.listWithin(context.Background(), time.Second); !errors.Is(err, errClosed) {
		t.Errorf("listing after Close = %v", err)
	}
}
