---
title: "Accept edits through checked routes"
description: "Names and tags are written through PATCH, POST and DELETE routes that check Host and Origin, on loopback only."
icon: "description"
weight: 80
params:
  status: "Accepted"
  tags: ["api", "security"]
---

## Context

The server has answered only GET and HEAD requests. Letting the user name and tag devices needs a way to write. A server on loopback can still be reached by any web page open in the user's browser.

## Decision

Edits use `PATCH`, `POST` and `DELETE` routes, on loopback only. Each edit is checked for its `Host` and `Origin`. Every other request, including reads, is checked for its `Host`, so that a site that points its own name at the server cannot read from it.

## Rejected alternatives

- **Leaving the server GET-only**: names and tags need a write path.

## Consequences

- A request is refused when its `Host` is not one the server serves. An edit is also refused when its `Origin` is missing or foreign, or when it comes from another machine.
- Scripts that call these routes have to send a valid `Origin`.
- The server is no longer read-only, so every new write route needs the same checks.
