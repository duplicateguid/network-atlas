package config

import (
	"fmt"

	"udit.ca/network-atlas/internal/agentcli"
	"udit.ca/network-atlas/internal/model"
)

// DefaultAIDailyLimit is how many calls a new installation may make in a day
// once AI enrichment is turned on.
const DefaultAIDailyLimit = 5

// AIConfig controls AI enrichment. It holds no key: the agent CLI is signed in
// on its own.
type AIConfig struct {
	Enabled bool `yaml:"enabled"`
	// CLI is the agent CLI to run, claude or copilot.
	CLI string `yaml:"cli"`
	// Model is a model of that CLI. "default" leaves the choice to the CLI.
	Model string `yaml:"model"`
	// DailyLimit of 0 allows no calls.
	DailyLimit int          `yaml:"daily_limit"`
	Send       AISendConfig `yaml:"send"`
}

// AISendConfig chooses what a request carries, as model.AISend describes. A full
// MAC address, raw captures and usernames are never sent, and no setting changes
// that.
type AISendConfig struct {
	Names    bool `yaml:"names"`
	Services bool `yaml:"services"`
}

func defaultAI() AIConfig {
	return AIConfig{
		CLI: string(agentcli.Default), Model: agentcli.ClaudeDefault, DailyLimit: DefaultAIDailyLimit,
		Send: AISendConfig{Names: true, Services: true},
	}
}

// Validate returns an error that wraps model.ErrInvalid for a value that is not
// accepted.
func (a AIConfig) Validate() error {
	if _, known := agentcli.Parse(a.CLI); !known {
		return fmt.Errorf("%w: ai.cli must be %s or %s", model.ErrInvalid, agentcli.Claude, agentcli.Copilot)
	}
	if !agentcli.ValidModel(a.Model) {
		return fmt.Errorf("%w: ai.model must be the plain name of a model", model.ErrInvalid)
	}
	if a.DailyLimit < 0 {
		return fmt.Errorf("%w: ai.daily_limit cannot be negative", model.ErrInvalid)
	}
	return nil
}

// Settings returns the configuration in the shape of the settings API.
func (a AIConfig) Settings() model.AISettings {
	return model.AISettings{
		Enabled: a.Enabled, CLI: a.CLI, Model: a.Model, DailyLimit: a.DailyLimit, Send: model.AISend(a.Send),
	}
}

// AIFromSettings is the reverse of AIConfig.Settings. It validates the result,
// and its error wraps model.ErrInvalid.
func AIFromSettings(settings model.AISettings) (AIConfig, error) {
	ai := AIConfig{
		Enabled: settings.Enabled, CLI: settings.CLI, Model: settings.Model, DailyLimit: settings.DailyLimit,
		Send: AISendConfig(settings.Send),
	}
	if err := ai.Validate(); err != nil {
		return AIConfig{}, err
	}
	return ai, nil
}
