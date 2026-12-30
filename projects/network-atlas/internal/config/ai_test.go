package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"udit.ca/network-atlas/internal/model"
)

func loadText(t *testing.T, text string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return LoadFrom(path)
}

func TestAIIsOffByDefault(t *testing.T) {
	want := AIConfig{CLI: "claude", Model: "default", DailyLimit: DefaultAIDailyLimit, Send: AISendConfig{Names: true, Services: true}}
	for _, text := range []string{"", "ai:\n", "data_root: x\n"} {
		cfg, err := loadText(t, text)
		if err != nil || cfg.AI != want {
			t.Errorf("%q: %+v, %v", text, cfg, err)
		}
	}
}

func TestLoadAI(t *testing.T) {
	cfg, err := loadText(t, "ai:\n  enabled: true\n  cli: copilot\n  model: gpt-9\n  daily_limit: 0\n  send:\n    services: false\n")
	want := AIConfig{Enabled: true, CLI: "copilot", Model: "gpt-9", Send: AISendConfig{Names: true}}
	if err != nil || cfg.AI != want {
		t.Fatalf("config = %+v, %v", cfg, err)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := SaveTo(cfg, path); err != nil {
		t.Fatal(err)
	}
	if again, err := LoadFrom(path); err != nil || again.AI != want {
		t.Errorf("read back %+v, %v", again, err)
	}
	for _, text := range []string{"cli: other", "cli: ''", "model: --evil", "model: ''", "daily_limit: -1"} {
		if _, err := loadText(t, "ai:\n  "+text+"\n"); !errors.Is(err, model.ErrInvalid) {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestAISettingsRoundTrip(t *testing.T) {
	want := model.AISettings{Enabled: true, CLI: "claude", Model: "haiku", DailyLimit: 3, Send: model.AISend{Names: true}}
	ai, err := AIFromSettings(want)
	if err != nil || ai.Settings() != want {
		t.Errorf("settings = %+v, %v", ai.Settings(), err)
	}
	want.Model = "a b"
	if _, err := AIFromSettings(want); !errors.Is(err, model.ErrInvalid) {
		t.Errorf("err = %v", err)
	}
}

// TestNoAIOptionSendsMore fails when a key is added to ai.send, which ADR 014
// makes a decision of its own.
func TestNoAIOptionSendsMore(t *testing.T) {
	var keys []string
	for index := range reflect.TypeFor[AISendConfig]().NumField() {
		keys = append(keys, reflect.TypeFor[AISendConfig]().Field(index).Tag.Get("yaml"))
	}
	if got := strings.Join(keys, " "); got != "names services" {
		t.Errorf("ai.send has the keys %s", got)
	}
}
