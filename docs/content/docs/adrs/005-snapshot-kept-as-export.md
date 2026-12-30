---
title: "Keep latest.json as an export"
description: "The JSON snapshot stays at its address in schema 1.x, generated from the store."
icon: "description"
weight: 50
params:
  status: "Accepted"
  tags: ["storage", "api"]
---

## Context

`/network-data/latest.json` is the published snapshot, and the `validate` and `schema` commands work on its format. The dashboard moves to the new API.

## Decision

`/network-data/latest.json` stays. It is generated from the store and keeps to snapshot schema 1.x.

## Rejected alternatives

- **Removing the snapshot**: `validate` and `schema` would have no published snapshot to apply to.

## Consequences

- The snapshot is an output of the store, no longer the source of the map.
- The export has to stay compatible with schema 1.x as the stored model grows.
