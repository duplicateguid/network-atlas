---
title: "Reach the model through the local agent CLI"
description: "Enrichment runs the claude or copilot CLI already signed in on the machine, so Network Atlas holds no API key."
icon: "description"
weight: 120
params:
  status: "Accepted"
  tags: ["ai", "security"]
---

## Context

AI enrichment needs a way to reach a model. An agent CLI may already be installed and signed in on the machine, and [Arcanum](https://github.com/duplicateguid/repo-warden), a related project, already asks one-shot questions this way through `agentcli.PromptCommand`.

## Decision

Network Atlas runs the agent CLI that is already signed in on the machine: `claude` by default, with `copilot` also supported. Each call is a one-shot prompt with no tools.

There is no API key anywhere in Network Atlas: it does not read one and does not store one.

## Rejected alternatives

- **A direct API call with a key in the environment**: no reason was recorded. One effect would be that Network Atlas has to handle a key.

## Consequences

- Enrichment works only where one of the two CLIs is installed and signed in.
- The account that the CLI is signed in to is the one that is used, unless the environment holds a key or token.
- The prompt holds text that came from devices on the network. It is passed as an argument, never placed in a shell string, and the model has no tools to act with.
- No CLI is started while AI is off, not even for its version. Whether it is installed is found by looking on `PATH`.
- Both CLIs run in an empty directory of their own, without tools, custom instructions or updates. A CLI that is too old to know one of the flags used fails instead of running without it.
- `claude` runs without MCP servers, the settings of the user or a saved transcript. Settings that an administrator manages still apply.
- `copilot` keeps every prompt and answer in its home directory, and reads the user's settings, skills, agents, hooks and MCP servers from there. It has no switch against either, so each call, listing the models included, gets a private home of its own through `COPILOT_HOME`, which is deleted afterwards. This also keeps `~/.agents/skills` from being read. `COPILOT_SKILLS_DIRS` is removed.
  - Only the signed-in accounts (`loggedInUsers` and `lastLoggedInUser`) are copied from `config.json` in the user's home of `copilot` into the private one. No token and no other setting is copied, so a setting such as a proxy does not apply either.
  - That sign-in works from a private home has not been verified with a real call, and needs to be before release. It relies on `copilot` finding the token outside its home, such as in the system credential store or an environment variable. A token kept in plain text is not copied, so the call then fails with the CLI's error.
  - What still remains: settings that an administrator manages still apply. `copilot` keeps disposable data, such as downloaded versions, in its cache directory, which is shared. Whatever GitHub keeps for the account is not affected. Stopping Network Atlas stops a running call and deletes its home, but a private home is left in the temporary directory if the process is killed during a call. A child of `copilot` that starts a session of its own is not stopped with it and could make the deleted home again; `COPILOT_ALLOW_PROCESS_SPAWN=0` should prevent such a child, but only `copilot` 1.0.118 and later has that variable.
- The prompt is an argument, so other users of the machine can see it in the process list while a call runs.
- A CLI gets the environment of Network Atlas without the variables that send device data elsewhere or keep a copy of it. This holds for every start: questions, the test of the CLI and listing the models. Those variables are absent, not empty:
  - Another endpoint or provider for `claude`: `ANTHROPIC_BASE_URL` and every other `ANTHROPIC_*_BASE_URL` and `CLAUDE_*_BASE_URL`, and every `CLAUDE_CODE_USE_*`, such as `CLAUDE_CODE_USE_BEDROCK` and `CLAUDE_CODE_USE_VERTEX`.
  - Another endpoint, provider or host for `copilot`: `COPILOT_PROVIDER_*`, `COPILOT_PROVIDERS_CONFIG`, `GH_HOST` and `COPILOT_GH_HOST`.
  - Telemetry export, captured content and debug logs: `OTEL_*`, `COPILOT_OTEL_*`, `COPILOT_INSTALLATION_TELEMETRY`, `COPILOT_SDK_FILE_LOG_PATH`, `CLAUDE_CODE_ENABLE_TELEMETRY`, `CLAUDE_CODE_ENHANCED_TELEMETRY_BETA`, `ENABLE_ENHANCED_TELEMETRY_BETA`, `CLAUDE_CODE_OTEL_*`, `ENABLE_BETA_TRACING_DETAILED`, `BETA_TRACING_ENDPOINT`, `CLAUDE_CODE_FORCE_SESSION_PERSISTENCE`, `CLAUDE_CODE_DEBUG_LOGS_DIR` and `DEBUG`. `OTEL_SDK_DISABLED` and `COPILOT_INSTALLATION_TELEMETRY` are removed whatever their value, also when it turns telemetry off.
  - Variables that the CLIs do not document but that appear in the programs, such as `ANTHROPIC_UNIX_SOCKET`, `CLAUDE_CODE_SESSION_LOG`, `ANT_*`, `COPILOT_API_URL` and `COPILOT_CAPTURE_REQUEST_MESSAGES`. What they do was not tried. `internal/agentcli/environment.go` has the full list.
- The variables that sign a CLI in are passed on, such as `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `CLAUDE_CODE_OAUTH_TOKEN`, `COPILOT_GITHUB_TOKEN`, `GH_TOKEN` and `GITHUB_TOKEN`. They can take precedence over the stored sign-in, so another account may be used. `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY`, in either case, are passed on too, so requests can go through a proxy. Variables that turn telemetry off, such as `DISABLE_TELEMETRY`, stay, apart from the two named above.
- `claude` cannot be used through Bedrock, Vertex, Foundry or a gateway that is set up with variables, nor `copilot` with a model provider of your own or with a GitHub host that only `GH_HOST` names. The keys and tokens are still passed on, so for someone who uses a gateway the prompt and the token meant for it (`ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_CUSTOM_HEADERS`) now go to the API of Anthropic, and a `GH_TOKEN` meant for the host that `GH_HOST` names is offered to github.com.
- Removing variables does not cover every way to send or record device data. These stay open:
  - Settings that an administrator manages. Those of `claude` can set the same variables in their `env` block, and those of `copilot` can turn on telemetry export.
  - `CLAUDE_CODE_MANAGED_SETTINGS_PATH`, which is passed on. It names the folder that the managed policy of `claude` is read from, and the `env` block of those settings can redirect.
  - A profile that `ANTHROPIC_PROFILE` names, or the active one in the Anthropic configuration directory: its file can hold a `base_url`.
  - A stored sign-in to another host or to a gateway of an organization. The host of a `copilot` account is part of what is copied into the private home.
  - An undocumented variable of a current version that was not recognised as doing this, or one that a later version adds.
- The code follows Arcanum's packages, so there are two similar copies. Moving both into the shared `udit.ca/base-cli` module is an open question.
