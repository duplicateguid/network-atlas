package agentcli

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
