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
- The account that the CLI is signed in to is the one that is used, unless the environment says otherwise.
- The prompt holds text that came from devices on the network. It is passed as an argument, never placed in a shell string, and the model has no tools to act with.
- No CLI is started while AI is off, not even for its version. Whether it is installed is found by looking on `PATH`.
- Both CLIs run in an empty directory of their own, without tools, custom instructions or updates. A CLI that is too old to know one of the flags used fails instead of running without it.
- `claude` runs without MCP servers, the settings of the user or a saved transcript. Settings that an administrator manages still apply.
- `copilot` keeps every prompt and answer in its home directory, and reads the user's settings, skills, agents, hooks and MCP servers from there. It has no switch against either, so each call, listing the models included, gets a private home of its own through `COPILOT_HOME`, which is deleted afterwards. This also keeps `~/.agents/skills` from being read. `COPILOT_SKILLS_DIRS` and `COPILOT_PROVIDERS_CONFIG` are cleared.
  - Only the signed-in accounts (`loggedInUsers` and `lastLoggedInUser`) are copied from `config.json` in the user's home of `copilot` into the private one. No token and no other setting is copied, so a setting such as a proxy does not apply either.
  - That sign-in works from a private home has not been verified with a real call, and needs to be before release. It relies on `copilot` finding the token outside its home, such as in the system credential store or an environment variable. A token kept in plain text is not copied, so the call then fails with the CLI's error.
  - What still remains: settings that an administrator manages still apply. `copilot` keeps disposable data, such as downloaded versions, in its cache directory, which is shared. Whatever GitHub keeps for the account is not affected. A private home is left in the temporary directory if Network Atlas stops or is killed during a call. A child of `copilot` that starts a session of its own is not stopped with it and could make the deleted home again; `COPILOT_ALLOW_PROCESS_SPAWN=0` should prevent such a child, but only `copilot` 1.0.118 and later has that variable.
- The prompt is an argument, so other users of the machine can see it in the process list while a call runs.
- A CLI gets the environment of Network Atlas, apart from a few variables, and what is in it can change where device data goes:
  - `COPILOT_PROVIDER_*` variables, such as `COPILOT_PROVIDER_BASE_URL`, replace GitHub as the destination of `copilot`, with no sign-in needed. Clearing `COPILOT_PROVIDERS_CONFIG` does not stop that.
  - `COPILOT_GITHUB_TOKEN`, `GH_TOKEN` and `GITHUB_TOKEN` take precedence over the stored sign-in of `copilot`, so another account may be used.
  - `COPILOT_OTEL_FILE_EXPORTER_PATH` or `OTEL_EXPORTER_OTLP_ENDPOINT`, with `OTEL_INSTRUMENTATION_GENAI_CAPTURE_CONTENT=SPAN_ONLY` (or another setting that captures content), make `copilot` write the prompt and the answer to a file outside its private home, or send them to a collector.
  - `claude` has similar variables, such as `ANTHROPIC_BASE_URL` and `ANTHROPIC_API_KEY`.

  Whether Network Atlas should remove these variables is an open decision for the user.
- The code follows Arcanum's packages, so there are two similar copies. Moving both into the shared `udit.ca/base-cli` module is an open question.
