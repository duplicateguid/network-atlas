package agentcli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	userState = ".copilot/" + copilotState
	secret    = "gho_secret"
	// savedSessions is a file in which copilot saves prompts.
	savedSessions = "session-store.db"

	// keepHome makes a fake copilot record its home, and save in it as the real
	// one does.
	keepHome = `printf '%s' "$COPILOT_HOME" > "$HOME/private"
/bin/stat -c %a "$COPILOT_HOME" > "$HOME/mode"
/bin/cp "$COPILOT_HOME/config.json" "$HOME/copied"
echo "$2" > "$COPILOT_HOME/` + savedSessions + `"
echo OK`
)

// privateHome checks the home that the fake copilot was given, and returns what
// it found in its config.json.
func (m machine) privateHome() map[string]any {
	m.t.Helper()
	home := m.readHome("private")
	if !strings.HasPrefix(home, m.temp) || home == m.directory(Copilot) {
		m.t.Errorf("home = %s", home)
	}
	if mode := strings.TrimSpace(m.readHome("mode")); mode != "700" {
		m.t.Errorf("mode = %s", mode)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		m.t.Errorf("the home was kept: %v", err)
	}
	var copied map[string]any
	if err := json.Unmarshal([]byte(m.readHome("copied")), &copied); err != nil {
		m.t.Fatal(err)
	}
	return copied
}

func TestCopilotHasAHomeOfItsOwn(t *testing.T) {
	const user = `{"host":"https://github.com","login":"someone"}`
	recorded := `// User settings belong in settings.json.
{
	"loggedInUsers": [{"host":"https://github.com","login":"someone","token":"` + secret + `"}],
	"lastLoggedInUser": ` + user + `,
	"copilotTokens": {"https://github.com:someone": "` + secret + `"},
	"trustedFolders": ["/"],
}`
	want := `{"loggedInUsers":[` + user + `],"lastLoggedInUser":` + user + `}`
	for name, testCase := range map[string]struct{ variable, path, recorded, want string }{
		"default home":      {"", userState, recorded, want},
		"home that was set": {"elsewhere", "elsewhere/" + copilotState, recorded, want},
		"nothing recorded":  {"", "", "", "{}"},
		"empty file":        {"", userState, " ", "{}"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.install(Copilot, keepHome)
			if testCase.variable != "" {
				t.Setenv(copilotHomeVariable, filepath.Join(m.home, testCase.variable))
			}
			if testCase.path != "" {
				m.write(testCase.path, testCase.recorded)
			}
			if _, err := New(using(Copilot, "")).Ask(t.Context(), question); err != nil {
				t.Fatal(err)
			}
			var expected map[string]any
			if err := json.Unmarshal([]byte(testCase.want), &expected); err != nil {
				t.Fatal(err)
			}
			if got := m.privateHome(); !reflect.DeepEqual(got, expected) {
				t.Errorf("copied = %v, want %v", got, expected)
			}
			m.expectNothingSaved(filepath.Join(m.home, cmp.Or(testCase.variable, filepath.Dir(userState))))
			m.expectCleanTemp()
		})
	}
}

// expectNothingSaved checks that the home of the user got no sessions.
func (m machine) expectNothingSaved(home string) {
	m.t.Helper()
	if _, err := os.Stat(filepath.Join(home, savedSessions)); !os.IsNotExist(err) {
		m.t.Errorf("saved in the home of the user: %v", err)
	}
}

func TestCopilotStateThatCannotBeRead(t *testing.T) {
	for name, spoil := range map[string]func(m machine){
		"not valid":   func(m machine) { m.write(userState, `{"copilotTokens": "`+secret) },
		"wrong shape": func(m machine) { m.write(userState, `{"loggedInUsers": "`+secret+`"}`) },
		"a directory": func(m machine) { m.write(userState+"/file", "") },
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.install(Copilot, sayOK)
			spoil(m)
			reply, err := New(using(Copilot, "")).Ask(t.Context(), question)
			if err == nil || strings.Contains(err.Error(), secret) || reply.Started || m.starts(Copilot) != 0 {
				t.Errorf("reply = %+v, %v", reply, err)
			}
			m.expectCleanTemp()
		})
	}
}

func TestCopilotHomeIsDeletedWhenACallFails(t *testing.T) {
	const saveAndHang = `echo x > "$COPILOT_HOME/` + savedSessions + `"
` + hang
	for name, script := range map[string]string{
		"exit": `echo x > "$COPILOT_HOME/` + savedSessions + `"; exit 1`,
		"time": saveAndHang,
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.install(Copilot, script)
			service := New(using(Copilot, ""))
			service.askTimeout, service.listTimeout = time.Second, time.Second
			if _, err := service.Ask(t.Context(), question); err == nil {
				t.Error("Ask did not fail")
			}
			m.expectCleanTemp()
			_, _ = service.Models(t.Context(), "", true)
			m.expectCleanTemp()
		})
	}
	m := newMachine(t)
	m.install(Copilot, saveAndHang)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go cancelOnceStarted(ctx, cancel, m)
	if _, err := New(using(Copilot, "")).Ask(ctx, question); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	m.expectCleanTemp()
}

func TestPlainJSON(t *testing.T) {
	for input, want := range map[string]string{
		" ":                           "{}",
		`{"a": "// no, }", /* x */ }`: `{"a": "// no, }"   }`,
		"[1, // one\n]":               "[1 \n]",
	} {
		got := string(plainJSON([]byte(input)))
		if strings.Join(strings.Fields(got), "") != strings.Join(strings.Fields(want), "") {
			t.Errorf("plainJSON(%q) = %q, want %q", input, got, want)
		}
	}
}
