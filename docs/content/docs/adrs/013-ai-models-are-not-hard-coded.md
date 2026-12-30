---
title: "Never hard-code model versions"
description: "Claude models are the CLI's aliases; Copilot models are read live from the CLI."
icon: "description"
weight: 130
params:
  status: "Accepted"
  tags: ["ai"]
---

## Context

The dashboard lets the user choose a model. The models that a CLI offers change over time.

## Decision

The list does not contain hard-coded versions, with one exception, the built-in Copilot fallback:

- **Claude**: the CLI's aliases (default, haiku, sonnet, opus), which follow the newest model.
- **Copilot**: read live from the CLI over ACP (Agent Client Protocol) and cached for one hour. The list is labelled with its source: `cli` (read from the CLI), `stale` (an earlier list that is not current: a later read failed, or it is more than an hour old and has not been read again, as while AI is off) or `fallback` (the built-in list, used when there is no earlier one). The `copilotmodels` package of [Arcanum](https://github.com/duplicateguid/repo-warden) works the same way.

## Rejected alternatives

- **A fixed list of model ids in the dashboard**: no reason was recorded. One effect would be that it needs an edit whenever the models change.

## Consequences

- New models become available without a release of Network Atlas. Only the fallback list needs a release to change.
- The model behind a Claude alias can change without a change in the settings.
- The dashboard has to show which of the three sources the Copilot list came from.
