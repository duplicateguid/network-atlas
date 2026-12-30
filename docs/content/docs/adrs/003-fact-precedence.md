---
title: "Give every fact a source and a level"
description: "Facts rank yours, stated, derived, suggested, and each carries its source and time."
icon: "description"
weight: 30
params:
  status: "Accepted"
  tags: ["identity", "ai"]
---

## Context

Several sources can describe the same device: the user, the device itself, rules applied to the evidence, and a model. They can disagree.

## Decision

Every fact carries its source and the time it was observed, and has one of four levels. The highest level wins:

| Level | Comes from |
| --- | --- |
| `yours` | an edit made by the user |
| `stated` | what the device says about itself, such as its UPnP description |
| `derived` | what Network Atlas works out from the evidence, such as a rule match |
| `suggested` | a model's answer |

## Rejected alternatives

- **One merged value**: it has no provenance, so nothing shows where the value came from.

## Consequences

- A scan never replaces a name or type that the user set.
- The dashboard can show where each value came from.
- Storage and the API carry facts with their source and level, not plain values.
