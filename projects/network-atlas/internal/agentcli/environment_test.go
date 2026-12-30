package agentcli

import (
	"strings"
	"testing"
)

const (
	divertedValue = "diverted-value"
	keptValue     = "kept-value"
)

// diverting are variables that no CLI may get.
var diverting = []string{
	"ANTHROPIC_BASE_URL", "ANTHROPIC_AWS_BASE_URL", "ANTHROPIC_BEDROCK_BASE_URL", "ANTHROPIC_BEDROCK_MANTLE_BASE_URL",
	"ANTHROPIC_FOUNDRY_BASE_URL", "ANTHROPIC_GOOGLE_CLOUD_BASE_URL", "ANTHROPIC_VERTEX_BASE_URL", "ANTHROPIC_UNIX_SOCKET",
	"CLAUDE_CODE_USE_ANTHROPIC_AWS", "CLAUDE_CODE_USE_ANTHROPIC_GOOGLE_CLOUD", "CLAUDE_CODE_USE_BEDROCK",
	"CLAUDE_CODE_USE_FOUNDRY", "CLAUDE_CODE_USE_GATEWAY", "CLAUDE_CODE_USE_MANTLE", "CLAUDE_CODE_USE_VERTEX",
	"CLAUDE_CODE_CLIENT_DATA_URL", "CLAUDE_CODE_CUSTOM_OAUTH_URL", "CLAUDE_CODE_HOST_CREDS_FILE",
	"BETA_TRACING_ENDPOINT", "CLAUDE_CODE_DEBUG_LOGS_DIR", "CLAUDE_CODE_DIAGNOSTICS_FILE", "CLAUDE_CODE_ENABLE_TELEMETRY",
	"CLAUDE_CODE_ENHANCED_TELEMETRY_BETA", "CLAUDE_CODE_FORCE_SESSION_PERSISTENCE", "CLAUDE_CODE_OTEL_DIAG_STDERR", "DEBUG",
	"ENABLE_BETA_TRACING_DETAILED", "ENABLE_ENHANCED_TELEMETRY_BETA",
	"AZURE_OPENAI_API_ENDPOINT", "COPILOT_API_URL", "COPILOT_DEBUG_ENTRA_BROKER_URL", "COPILOT_DEBUG_GITHUB_API_URL", "COPILOT_ENABLE_ALT_PROVIDERS",
	"COPILOT_GH_HOST", "COPILOT_MC_BASE_URL", "GH_HOST", "GITHUB_API_URL", "OPENAI_BASE_URL",
	"ANT_CLAUDE_CODE_METRICS_ENDPOINT", "ANT_OTEL_EXPORTER_OTLP_ENDPOINT", "ANT_OTEL_EXPORTER_OTLP_HEADERS",
	"CLAUDE_LOCAL_OAUTH_API_BASE", "CLAUDE_LOCAL_OAUTH_APPS_BASE", "CLAUDE_LOCAL_OAUTH_CONSOLE_BASE",
	"CLAUDE_CODE_API_BASE_URL", "CLAUDE_CODE_GB_BASE_URL", "CLAUDE_BRIDGE_BASE_URL", "CLAUDE_CODE_REMOTE_SDK_URL",
	"USE_LOCAL_OAUTH", "USE_STAGING_OAUTH",
	"CLAUDE_CODE_PERFETTO_TRACE", "CLAUDE_CODE_REMOTE_RAW_EVENTS_FILE", "CLAUDE_CODE_SESSION_LOG",
	"CLAUDE_CODE_TEE_SDK_STDOUT", "CLAUDE_CODE_TERMINAL_RECORDING", "CLAUDE_DEBUG", "CLAUDE_PTY_RECORD",
	"DEBUG_CLAUDE_AGENT_SDK", "DEBUG_SDK",
	"COPILOT_AGENT_CALLBACK_URL", "COPILOT_AGENT_EVENT_URL", "COPILOT_AGENT_ONLINE_EVALUATION_OUTPUT_FILE",
	"COPILOT_CAPTURE_REQUEST_MESSAGES", "COPILOT_CAPTURE_REQUEST_SETTINGS_ONLY", "COPILOT_LOKI_BASE_URL",
	"OTEL_SDK_DISABLED",
	"COPILOT_PROVIDERS_CONFIG", "COPILOT_PROVIDER_API_KEY", "COPILOT_PROVIDER_API_KEY_COMMAND", "COPILOT_PROVIDER_BASE_URL",
	"COPILOT_PROVIDER_TYPE",
	"COPILOT_CAFE_METRICS_URL", "COPILOT_EVENTS_LOG_DIRECTORY", "COPILOT_EVENTS_LOG_INCLUDE_SUBAGENTS",
	"COPILOT_INSTALLATION_TELEMETRY", "COPILOT_OTEL_ENABLED", "COPILOT_OTEL_EXPORTER_TYPE", "COPILOT_OTEL_FILE_EXPORTER_PATH",
	"COPILOT_PROCESS_LOG_FILE", "COPILOT_SDK_FILE_LOG_PATH", "CPD_SAVE_TRAJECTORY_OUTPUT",
	"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_HEADERS", "OTEL_INSTRUMENTATION_GENAI_CAPTURE_CONTENT",
	"OTEL_LOGS_EXPORTER", "OTEL_LOG_RAW_API_BODIES", "OTEL_LOG_USER_PROMPTS",
}

// passedOn are variables that every CLI gets as they are.
var passedOn = []string{
	"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_PROFILE", "CLAUDE_CONFIG_DIR",
	"COPILOT_GITHUB_TOKEN", "GH_TOKEN", "GITHUB_TOKEN",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
	"ANTHROPIC_CUSTOM_HEADERS", "ANTHROPIC_IDENTITY_TOKEN_FILE", "ANTHROPIC_FEDERATION_RULE_ID", "GITHUB_ASKPASS",
	"ALL_PROXY", "NODE_EXTRA_CA_CERTS", "SSL_CERT_FILE", "CLAUDE_CODE_CLIENT_CERT", "CLAUDE_CODE_CERT_STORE",
	"COPILOT_TELEMETRY_DISABLED", "DISABLE_TELEMETRY", "DO_NOT_TRACK",
	// Names that only look like one that is removed.
	"ANTHROPIC_MODEL", "DEBUG_LEVEL", "MY_OTEL_SETTING", "SOME_BASE_URL",
}

func TestDivertingVariablesReachNoCLI(t *testing.T) {
	ask := func(service *Service) error {
		_, err := service.Ask(t.Context(), question)
		return err
	}
	check := func(service *Service) error {
		_, err := service.Check(t.Context())
		return err
	}
	list := func(service *Service) error {
		_, err := service.Models(t.Context(), "", true)
		return err
	}
	for name, testCase := range map[string]struct {
		cli    CLI
		script string
		start  func(*Service) error
	}{
		"claude ask":     {Claude, sayOK, ask},
		"claude check":   {Claude, sayOK, check},
		"copilot ask":    {Copilot, sayOK, ask},
		"copilot check":  {Copilot, sayOK, check},
		"copilot models": {Copilot, listing(twoModels), list},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			for _, variable := range diverting {
				t.Setenv(variable, divertedValue)
			}
			for _, variable := range passedOn {
				t.Setenv(variable, keptValue)
			}
			m.install(testCase.cli, testCase.script)
			if err := testCase.start(New(using(testCase.cli, ""))); err != nil {
				t.Fatal(err)
			}
			if m.starts(testCase.cli) != 1 {
				t.Fatal("the CLI was not started once")
			}
			expectEnvironment(t, m.read(testCase.cli, ".env"))
		})
	}
}

// expectEnvironment checks what `export -p` printed in a fake CLI.
func expectEnvironment(t *testing.T, environment string) {
	t.Helper()
	got := map[string]string{}
	for line := range strings.Lines(environment) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		got[name[strings.LastIndexByte(name, ' ')+1:]] = strings.Trim(value, `'"`)
	}
	for _, name := range diverting {
		if value, set := got[name]; set {
			t.Errorf("%s was passed on as %q", name, value)
		}
	}
	for _, name := range passedOn {
		if got[name] != keptValue {
			t.Errorf("%s = %q, want it passed on", name, got[name])
		}
	}
}
