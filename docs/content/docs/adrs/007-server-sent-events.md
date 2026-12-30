---
title: "Push live updates with server-sent events"
description: "The page receives changes over /api/events, a one-way stream."
icon: "description"
weight: 70
params:
  status: "Accepted"
  tags: ["api", "dashboard"]
---

## Context

The dashboard should stay current without a reload. Updates only flow from the server to the page.

## Decision

The server pushes updates as server-sent events on `/api/events`.

## Rejected alternatives

- **WebSocket**: it is two-way, which is not needed.
- **Polling**: no reason was recorded.

## Consequences

- Edits do not use the stream; they go through [ordinary requests](008-guarded-edit-routes.md).
- The stream stays open, so the server's 15-second write timeout must not apply to this route.
- The server has to handle a client that reads too slowly without holding up the others.
- At most 64 streams are open at once, because each stays open and holds a buffer; a request beyond that gets 503.
