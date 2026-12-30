package agentcli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// The fake CLIs are shell scripts that use only what is built into the shell,
// since PATH holds nothing else. Some wait in /bin/sleep until they are stopped.
const (
	sayOK    = "echo OK"
	hang     = "exec /bin/sleep 600"
	question = "What is it?"
)

// machine is a home directory and a PATH with only fake CLIs on it.
type machine struct {
	t    *testing.T
	bin  string
	home string
	temp string
}

func newMachine(t *testing.T) machine {
	t.Helper()
	root := t.TempDir()
	m := machine{t: t, bin: filepath.Join(root, "bin"), home: filepath.Join(root, "home"), temp: filepath.Join(root, "tmp")}
	for _, dir := range []string{m.bin, m.home, m.temp} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", m.bin)
	t.Setenv("HOME", m.home)
	t.Setenv("TMPDIR", m.temp)
	t.Setenv("COPILOT_HOME", "")
	return m
}

func (m machine) write(path, text string) string {
	m.t.Helper()
	path = filepath.Join(m.home, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
		m.t.Fatal(err)
	}
	return path
}

// install puts a fake CLI on PATH. It records its arguments, environment and
// directory, and then runs script.
func (m machine) install(cli CLI, script string) {
	m.t.Helper()
	text := fmt.Sprintf(`#!/bin/sh
echo start >> '%[1]s.starts'
printf '%%s\0' "$@" > '%[1]s.args'
export -p > '%[1]s.env'
pwd > '%[1]s.dir'
%[2]s
`, m.record(cli), script)
	if err := os.WriteFile(filepath.Join(m.bin, string(cli)), []byte(text), 0o700); err != nil {
		m.t.Fatal(err)
	}
}

func (m machine) record(cli CLI) string { return filepath.Join(m.home, string(cli)) }

func (m machine) read(cli CLI, what string) string {
	m.t.Helper()
	data, err := os.ReadFile(m.record(cli) + what)
	if err != nil && !os.IsNotExist(err) {
		m.t.Fatal(err)
	}
	return string(data)
}

func (m machine) starts(cli CLI) int { return strings.Count(m.read(cli, ".starts"), "start") }

func (m machine) arguments(cli CLI) []string {
	arguments := strings.Split(m.read(cli, ".args"), "\x00")
	return arguments[:len(arguments)-1]
}

func (m machine) directory(cli CLI) string { return strings.TrimSpace(m.read(cli, ".dir")) }

// expectCleanTemp checks that no run left its directory behind.
func (m machine) expectCleanTemp() {
	m.t.Helper()
	left, err := os.ReadDir(m.temp)
	if err != nil || len(left) != 0 {
		m.t.Errorf("left behind: %v, %v", left, err)
	}
}

type fakeSettings struct {
	mu    sync.Mutex
	value model.AISettings
	err   error
}

func (s *fakeSettings) Settings(context.Context) (model.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return model.Settings{AI: s.value}, s.err
}

func using(cli CLI, name string) *fakeSettings {
	return &fakeSettings{value: model.AISettings{Enabled: true, CLI: string(cli), Model: name}}
}

// clock is moved by hand.
type clock struct{ at time.Time }

func (c *clock) now() time.Time { return c.at }

func newClock(service *Service) *clock {
	c := &clock{at: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
	service.now = c.now
	return c
}

func ids(list model.ModelList) []string {
	var result []string
	for _, entry := range list.Models {
		result = append(result, entry.ID)
	}
	return result
}

func expectList(t *testing.T, got model.ModelList, source model.ModelSource, want ...string) {
	t.Helper()
	if got.Source != source || !slices.Equal(ids(got), want) {
		t.Errorf("list = %+v, want %s %v", got, source, want)
	}
}
