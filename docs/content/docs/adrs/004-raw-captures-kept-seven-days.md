---
title: "Keep raw captures for seven days"
description: "Raw command output is still written, for debugging and the raw evidence panel, and expires after 7 days."
icon: "description"
weight: 40
params:
  status: "Accepted"
  tags: ["storage"]
---

## Context

With the database as the source of truth, the raw output of each command is no longer needed to draw the map.

## Decision

Raw captures are still written and are kept for 7 days. They serve debugging and the "raw evidence" panel of a device.

## Rejected alternatives

- **Dropping raw captures**: debugging and the raw evidence panel both need them.

## Consequences

- Evidence older than 7 days can no longer be read in its raw form.
- Raw captures can still hold sensitive details while they exist. They are never sent to a model; see [Limit what is sent to the model](014-ai-payload.md).
