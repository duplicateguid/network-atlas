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
- `GET /api/ai/models` may run the agent CLI, so it is refused when the request comes from another site. A refresh also needs a loopback address and the header `X-Network-Atlas: 1`.
- One gap is accepted. Browsers leave out the headers that name the other site on a plain HTTP `GET` without CORS to an address that is not loopback, so such a request can reach the listing without a refresh. The other site cannot read the answer. At most it makes the agent CLI list its models, once an hour, or once in five minutes after a listing that failed, however many requests arrive, and only while AI is on. No device data is sent.
- Browsing by the machine's own LAN address is read-only, since such a request does not come from a loopback address.
- A reverse proxy on this machine makes remote clients look local, and a client that is not a browser can send any `Host` and `Origin`. Behind such a proxy these checks do not keep other machines from editing.
- The server is no longer read-only, so every new write route needs the same checks.
