---
title: "API"
description: "The HTTP routes of the server, the event stream and the checks on requests"
icon: "api"
weight: 360
---

The server answers JSON under `/api/`. An error is usually `{"error": "..."}` with a matching status.

## Routes

| Route | Does |
| --- | --- |
| `GET /api/health` | Status and version. |
| `GET /api/devices` | All devices with counts and AI state. |
| `GET /api/devices/{id}` | One device with its raw evidence and history. |
| `PATCH /api/devices/{id}` | Set `name`, `type`, `model`, `tags`, `note` or `known`. An empty value removes your edit. `tags` replaces your whole list. |
| `DELETE /api/devices/{id}` | Forget a device. |
| `POST /api/devices/{id}/suggestions/{factId}` | `{"action": "accept"}` or `"dismiss"`. Accepting suggested tags adds them to the tags the device shows, up to 32. A suggestion that is gone answers `404`. |
| `DELETE /api/suggestions` | Remove all suggestions. |
| `GET /api/changes?range=24h` | Changes; `range` is `24h`, `7d` or `30d`. |
| `GET /api/scans` | Tiers, recent runs, subnets, storage and AI state. |
| `POST /api/scans` | `{"tier": "sweep"}` or `"inventory"` starts one. |
| `GET /api/collectors` | The state of each collector. |
| `POST /api/subnets` | `{"cidr": "..."}` approves a connected private subnet. |
| `GET`, `PATCH /api/settings` | Read or change the schedule and AI settings. |
| `GET /api/ai/models?cli=claude` | Models of a CLI; `refresh=true` reads them again. |
| `POST /api/enrich` | `{"action": "run"}` or `"test"`. With `"deviceId"`, a run asks about that one device, also when it was answered before, and for [a different name](ai-enrichment.md#asking-again). |
| `GET /api/events` | Server-sent events. |

`/network-data/latest.json` is the [snapshot](data-layout.md#snapshot-schema). Every `GET` route also answers `HEAD`.

## Checks on requests

Every request must name a served `Host`; see [Configuration](configuration.md#server-and-data). A request that changes something must also:

- come from this machine,
- carry an `Origin` equal to the scheme, host and port it is sent to,
- send `Content-Type: application/json` when it has a body, of at most 64 KiB.

```bash
curl --cacert ~/.config/network-atlas/tls/ca.pem \
  -H 'Origin: https://127.0.0.1:8000' -H 'Content-Type: application/json' \
  -d '{"tier":"inventory"}' https://127.0.0.1:8000/api/scans
```

There is no sign-in: anyone who can reach the server can read. A refresh of the model list also needs the header `X-Network-Atlas: 1`. `{"action": "run"}`, testing the CLI and refreshing models answer `409` while AI is off.

With AI on, a plain `GET /api/ai/models?cli=copilot` starts `copilot` when its list is over an hour old. This includes a request from a LAN client if the server is bound to a LAN address.

## Events

`/api/events` sends `device-changed`, `device-removed`, `change-recorded`, `scan-progress` and `ai-status`, with a comment as a heartbeat every 20 s. A client that falls behind is disconnected; reconnect and read the current state again. At most 64 streams are open at once. Events come from the server process only, so what `collect` or `import` change beside it is not announced.
