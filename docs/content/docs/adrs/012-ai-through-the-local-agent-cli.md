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
- The account that the CLI is signed in to is the one that is used.
- The prompt holds text that came from devices on the network. It is passed as an argument, never placed in a shell string, and the model has no tools to act with.
- The code follows Arcanum's packages, so there are two similar copies. Moving both into the shared `udit.ca/base-cli` module is an open question.
