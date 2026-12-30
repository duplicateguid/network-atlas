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

The list never contains hard-coded versions:

- **Claude**: the CLI's aliases (default, haiku, sonnet, opus), which follow the newest model.
- **Copilot**: read live from the CLI over ACP (Agent Client Protocol) and cached for one hour. If that fails, a fallback list is shown and labelled as one. The `copilotmodels` package of [Arcanum](https://github.com/duplicateguid/repo-warden) works the same way.

## Rejected alternatives

- **A fixed list of model ids in the dashboard**: it would need an edit whenever the models change.

## Consequences

- New models become available without a release of Network Atlas.
- The model behind a Claude alias can change without a change in the settings.
- The dashboard has to show whether the Copilot list is live or the fallback.
