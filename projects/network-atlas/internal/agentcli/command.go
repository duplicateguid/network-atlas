package agentcli

import (
	"os"
	"slices"
	"strings"
)

// Flags that both CLIs know.
const (
	promptFlag = "-p"
	modelFlag  = "--model"
)

// noSuchTool is the only entry of the list of tools that copilot may offer, and
// names none. An empty list does not do: before version 1.0.115 it meant every
// tool.
const noSuchTool = "network-atlas-no-tools"

// invocation is one start of a CLI.
type invocation struct {
	cli  CLI
	path string
	// dir is an empty private directory, so that no project configuration is
	// found and nothing is said about the machine.
	dir string
	// home is the private home directory of copilot, which holds all it saves.
	home string
}

// promptArguments are the arguments that ask the CLI one question. The prompt is
// one argument of its own and must not start with a hyphen.
func (i invocation) promptArguments(prompt, model string) []string {
	arguments := []string{promptFlag, prompt}
	if i.cli == Copilot {
		arguments = append(arguments, modelFlag, model, "--silent")
		return append(arguments, i.copilotLimits()...)
	}
	if model != ClaudeDefault {
		arguments = append(arguments, modelFlag, model)
	}
	return append(arguments,
		"--system-prompt", systemPrompt,
		"--tools", "",
		"--disallowedTools", "mcp__*",
		"--strict-mcp-config",
		"--setting-sources", "",
		"--safe-mode",
		"--disable-slash-commands",
		"--no-chrome",
		"--permission-prompts", "none",
		"--no-session-persistence",
	)
}

// systemPrompt replaces that of the claude CLI, which describes the machine.
const systemPrompt = "You answer one question from the text you are given. You have no tools."

// acpArguments start copilot as an ACP server.
func (i invocation) acpArguments() []string {
	return append([]string{"--acp"}, i.copilotLimits()...)
}

// copilotLimits keep copilot from using anything but the model. The denied
// kinds are a second lock, should a tool be offered after all.
func (i invocation) copilotLimits() []string {
	return []string{
		"--available-tools=" + noSuchTool,
		"--deny-tool=shell", "--deny-tool=write", "--deny-tool=read", "--deny-tool=url", "--deny-tool=memory",
		"--disallow-temp-dir",
		"--no-ask-user",
		"--no-custom-instructions",
		"--no-auto-update",
		"--sync-session=off",
		"--log-dir=" + i.dir,
		"--disable-builtin-mcps",
	}
}

// environmentChanges are the variables a CLI is started with, with an empty
// value for those that are taken away. They stop what no flag stops, and undo
// what would loosen the flags.
func (c CLI) environmentChanges() map[string]string {
	if c == Copilot {
		return map[string]string{
			"COPILOT_ALLOW_ALL":           "false",
			"COPILOT_ALLOW_PROCESS_SPAWN": "0", // hooks, local MCP servers and extensions
			"COPILOT_AUTO_UPDATE":         "false",
			"COPILOT_PLUGIN_DIR_ONLY":     "true",

			"COPILOT_ASSISTED_APPROVAL":             "",
			"COPILOT_CUSTOM_INSTRUCTIONS_DIRS":      "",
			"GITHUB_COPILOT_PROMPT_MODE_EXTENSIONS": "",
			"COPILOT_HOOK_ALLOW_LOCALHOST":          "",
			"COPILOT_PROVIDERS_CONFIG":              "",
			"COPILOT_SKILLS_DIRS":                   "",
		}
	}
	return map[string]string{
		"DISABLE_AUTOUPDATER":         "1",
		"ENABLE_CLAUDEAI_MCP_SERVERS": "false",
		"CLAUDECODE":                  "", // set inside a claude session
	}
}

// environment is the environment of this process with the changes for the CLI.
func (i invocation) environment() []string {
	changes := i.cli.environmentChanges()
	changes["PWD"] = i.dir
	if i.cli == Copilot {
		// This also keeps copilot from reading ~/.agents/skills.
		changes[copilotHomeVariable] = i.home
	}
	result := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		_, changed := changes[name]
		return changed
	})
	for name, value := range changes {
		if value != "" {
			result = append(result, name+"="+value)
		}
	}
	return result
}
