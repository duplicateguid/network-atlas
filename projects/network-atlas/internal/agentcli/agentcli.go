// Package agentcli asks the agent CLI that is signed in on this machine, claude
// or copilot, one-shot questions, and lists its models.
//
// A CLI is started with nothing that the prompt could make it use: no tools, no
// MCP servers, no custom instructions and no saved session, as far as each CLI
// allows (ADR 012 lists the rest). Arguments never pass through a shell. While
// AI enrichment is off no CLI is started at all. The package reads and stores no
// API key.
//
// Entry points: New, Service.Ask, Parse and ValidModel.
package agentcli

import (
	"regexp"
	"slices"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

// CLI is a supported agent CLI. Its value is the name of the program.
type CLI string

// The supported CLIs.
const (
	Claude  CLI = "claude"
	Copilot CLI = "copilot"
)

// Default is the CLI of a new installation.
const Default = Claude

const (
	// ClaudeDefault leaves the choice of the model to the claude CLI.
	ClaudeDefault = "default"
	// CopilotAuto leaves the choice of the model to the copilot CLI.
	CopilotAuto = "auto"

	maxModelLength = 100
)

// modelPattern accepts plain identifiers. The first character keeps a model from
// being read as a flag.
var modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// claudeModels are the aliases of the claude CLI, which follow the newest model.
var claudeModels = []model.AIModel{
	{ID: ClaudeDefault, Name: "CLI default"},
	{ID: "haiku", Name: "Haiku"},
	{ID: "sonnet", Name: "Sonnet"},
	{ID: "opus", Name: "Opus"},
}

// Parse returns the CLI with exactly this name.
func Parse(name string) (CLI, bool) {
	switch cli := CLI(name); cli {
	case Claude, Copilot:
		return cli, true
	}
	return "", false
}

// ValidModel reports whether a model can be passed to a CLI. It does not say
// whether the CLI offers it.
func ValidModel(name string) bool {
	return len(name) <= maxModelLength && modelPattern.MatchString(name)
}

// defaultModel is the model used when none fits.
func (c CLI) defaultModel() string {
	if c == Copilot {
		return CopilotAuto
	}
	return ClaudeDefault
}

// sanitizeModel returns the model to pass to the CLI: its default for a name
// that is not valid, or that only the other CLI knows, which is what is left
// configured after a change of the CLI.
func (c CLI) sanitizeModel(name string) string {
	name = strings.TrimSpace(name)
	if !ValidModel(name) || c.isForeign(name) {
		return c.defaultModel()
	}
	return name
}

func (c CLI) isForeign(name string) bool {
	if c == Copilot {
		return slices.ContainsFunc(claudeModels, func(alias model.AIModel) bool { return alias.ID == name })
	}
	return name == CopilotAuto
}
