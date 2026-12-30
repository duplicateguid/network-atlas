package agentcli

import (
	"os"
	"slices"
	"strings"
)

// The variables below send what a CLI is given to another place than the service
// it is signed in to, or make it keep or export a copy. No CLI gets them. What
// signs a CLI in, and the proxies, are passed on, and so are the variables that
// turn telemetry off. ADR 012 says what this does not cover.

// divertingPrefixes start the names of whole families of such variables.
var divertingPrefixes = []string{
	"ANT_", // undocumented; telemetry export
	"CLAUDE_CODE_OTEL_",
	"CLAUDE_CODE_USE_",    // Bedrock, Vertex, Foundry and other providers
	"CLAUDE_LOCAL_OAUTH_", // undocumented; other hosts to sign in to
	"COPILOT_EVENTS_LOG_",
	"COPILOT_OTEL_",
	"COPILOT_PROVIDERS_",
	"COPILOT_PROVIDER_",
	"OTEL_",
}

// divertingNames are the other such variables. Those marked as undocumented were
// found in the programs, and what they do was not tried.
var divertingNames = []string{
	// Where claude sends its requests.
	"ANTHROPIC_UNIX_SOCKET",        // undocumented
	"CLAUDE_CODE_CLIENT_DATA_URL",  // undocumented
	"CLAUDE_CODE_CUSTOM_OAUTH_URL", // undocumented
	"CLAUDE_CODE_HOST_CREDS_FILE",  // undocumented; the file can name an endpoint
	"CLAUDE_CODE_REMOTE_SDK_URL",   // undocumented
	"USE_LOCAL_OAUTH",              // undocumented
	"USE_STAGING_OAUTH",            // undocumented

	// What claude records or exports.
	"BETA_TRACING_ENDPOINT",
	"CLAUDE_CODE_DEBUG_LOGS_DIR",
	"CLAUDE_CODE_DIAGNOSTICS_FILE", // undocumented
	"CLAUDE_CODE_ENABLE_TELEMETRY",
	"CLAUDE_CODE_ENHANCED_TELEMETRY_BETA",
	"CLAUDE_CODE_FORCE_SESSION_PERSISTENCE",
	"CLAUDE_CODE_PERFETTO_TRACE",         // undocumented
	"CLAUDE_CODE_REMOTE_RAW_EVENTS_FILE", // undocumented
	"CLAUDE_CODE_SESSION_LOG",            // undocumented
	"CLAUDE_CODE_TEE_SDK_STDOUT",         // undocumented
	"CLAUDE_CODE_TERMINAL_RECORDING",     // undocumented
	"CLAUDE_DEBUG",                       // undocumented
	"CLAUDE_PTY_RECORD",                  // undocumented
	"DEBUG",
	"DEBUG_CLAUDE_AGENT_SDK", // undocumented
	"DEBUG_SDK",              // undocumented
	"ENABLE_BETA_TRACING_DETAILED",
	"ENABLE_ENHANCED_TELEMETRY_BETA",

	// Where copilot sends its requests.
	"AZURE_OPENAI_API_ENDPOINT",      // undocumented
	"COPILOT_AGENT_CALLBACK_URL",     // undocumented
	"COPILOT_AGENT_EVENT_URL",        // undocumented
	"COPILOT_API_URL",                // undocumented
	"COPILOT_DEBUG_ENTRA_BROKER_URL", // undocumented; where to sign in
	"COPILOT_DEBUG_GITHUB_API_URL",   // undocumented
	"COPILOT_ENABLE_ALT_PROVIDERS",   // undocumented
	"COPILOT_GH_HOST",
	"COPILOT_LOKI_BASE_URL", // undocumented
	"COPILOT_MC_BASE_URL",   // undocumented
	"GH_HOST",
	"GITHUB_API_URL",  // undocumented
	"OPENAI_BASE_URL", // undocumented

	// What copilot records or exports.
	"COPILOT_AGENT_ONLINE_EVALUATION_OUTPUT_FILE", // undocumented
	"COPILOT_CAFE_METRICS_URL",                    // undocumented
	"COPILOT_CAPTURE_REQUEST_MESSAGES",            // undocumented
	"COPILOT_CAPTURE_REQUEST_SETTINGS_ONLY",       // undocumented
	"COPILOT_INSTALLATION_TELEMETRY",
	"COPILOT_PROCESS_LOG_FILE", // undocumented
	"COPILOT_SDK_FILE_LOG_PATH",
	"CPD_SAVE_TRAJECTORY_OUTPUT", // undocumented
}

// baseURLOwners start the names of the variables that hold another base URL, of
// an API of Anthropic or of a provider among others.
var baseURLOwners = []string{"ANTHROPIC_", "CLAUDE_"}

// diverts reports whether a variable is one that no CLI gets.
func diverts(name string) bool {
	starts := func(prefix string) bool { return strings.HasPrefix(name, prefix) }
	return slices.Contains(divertingNames, name) ||
		slices.ContainsFunc(divertingPrefixes, starts) ||
		strings.HasSuffix(name, "_BASE_URL") && slices.ContainsFunc(baseURLOwners, starts)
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
			"COPILOT_SKILLS_DIRS":                   "",
		}
	}
	return map[string]string{
		"DISABLE_AUTOUPDATER":         "1",
		"ENABLE_CLAUDEAI_MCP_SERVERS": "false",
		"CLAUDECODE":                  "", // set inside a claude session
	}
}

// environment is the environment of this process without what diverts, and with
// the changes for the CLI. Every start of a CLI uses it.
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
		return changed || diverts(name)
	})
	for name, value := range changes {
		if value != "" {
			result = append(result, name+"="+value)
		}
	}
	return result
}
