---
title: "Store everything in one SQLite file"
description: "Devices and their history live in atlas.db, through a SQLite driver that needs no CGO."
icon: "description"
weight: 10
params:
  status: "Accepted"
  tags: ["storage"]
---

## Context

Each collection writes text files and a snapshot, and nothing remembers a device from one scan to the next. Showing history and comparing scans needs storage that can be queried.

## Decision

Network Atlas keeps its data in one SQLite file, `<data_root>/atlas.db`, and opens it through `modernc.org/sqlite`. The build stays CGO-disabled.

## Rejected alternatives

- **`mattn/go-sqlite3`**: it needs CGO.
- **bbolt**: it has no ad-hoc queries, which history and comparisons need.

## Consequences

- The database replaces the text files as the source of truth.
- `modernc.org/sqlite` had not been tried in this repository when this was decided. The storage work starts by proving that the CGO-disabled build passes, and stops if it does not.
