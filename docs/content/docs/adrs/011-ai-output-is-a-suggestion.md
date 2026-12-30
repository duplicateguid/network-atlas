---
title: "Treat model output as a suggestion"
description: "AI enrichment is off by default, batches devices into one prompt and never overwrites a higher fact."
icon: "description"
weight: 110
params:
  status: "Accepted"
  tags: ["ai"]
---

## Context

Rules and probes leave some devices without a type or a name. A model can fill in part of what is missing, but its answer can be wrong.

## Decision

- AI enrichment is off by default.
- All waiting devices go in one prompt and come back in one answer.
- A device is sent once. It is sent again only when the hash of its evidence changes.
- The output is a suggestion. It never overwrites a fact of a higher [level](003-fact-precedence.md).

## Rejected alternatives

- **Applying model output directly**: a wrong answer would replace what the user, the device or a rule had established.

## Consequences

- The user accepts or dismisses each suggestion.
- An unchanged device causes no further calls.
- One answer covers many devices, so each entry is checked on its own. A device whose entry is missing or invalid stays in the queue.
