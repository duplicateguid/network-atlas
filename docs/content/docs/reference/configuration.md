---
title: "Configuration"
description: "The settings for scanning, approved subnets, the data root, ports, TLS, release update checks and AI enrichment"
icon: "settings"
weight: 320
---

Network Atlas reads `$XDG_CONFIG_HOME/network-atlas/config.yaml` (normally `~/.config/network-atlas/config.yaml`).
`network-atlas daemon install` writes it; see [Background service](../background-service.md). Every key is optional.

## Server and data

| Key | Default | Meaning |
| --- | --- | --- |
| `data_root` | `network-data` | Where the database, captures and snapshots are. `serve` uses `--root` instead. |
| `listen_address` | `127.0.0.1` | Address the server binds. |
| `server_port` | `8000` | Port of the server. |
| `bare_port` | chosen at install | Port of the `https://network-atlas:<bare_port>` URL of the service. |
| `tls.enabled` | on, off on WSL | Serve HTTPS. |
| `tls.cert_file`, `tls.key_file` | generated | Your own certificate and key; set both or neither. |
| `auto_update` | `true` | `false` disables release update checks and omits the `update` command. |

There is no sign-in. If you set `listen_address` to a LAN address, every client on the network can read everything: the devices, their MAC addresses, raw evidence and your notes. Edits are still accepted from this machine only.

A request is answered only when its `Host` is `localhost`, a loopback address, `network-atlas`, the name of this machine (also with `.local`), `listen_address`, the address the connection arrived on, or a name in the certificate. A wildcard name in your own certificate is not matched, so requests for names under it get `403`.

## Scanning

```yaml
scan:
  sweep_interval: 15m     # whole minutes up to 24h; 0 sweeps only on request
  inventory_at: "06:00"   # local time; "" runs the inventory only on request
  approved_subnets:       # none by default, so nothing is probed
    - 192.168.50.0/24
```

`approved_subnets` takes private IPv4 subnets only (`10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16`). A probe goes to a subnet only when it is listed and this machine is directly connected to it. An approval is for the address range, so it also holds on another network that uses the same range.

The **Scans** view changes the schedule and approves connected networks. To withdraw an approval, delete the line here. Each scan reads the approved subnets, so that applies from the next one. A schedule you edit by hand applies after a restart.

A sweep or inventory that came due while the server was not running starts when it does, and so does one that never ran.

## AI enrichment

AI enrichment is off until it is turned on. Its settings, with their defaults:

```yaml
ai:
  enabled: false
  cli: claude        # or copilot; must be signed in and on PATH
  model: default     # a model of that CLI; default leaves the choice to it
  daily_limit: 5     # calls in one day; 0 allows none
  send:
    names: true      # vendor and names
    services: true   # services and probe results
```

There is no key to set. See [AI enrichment](ai-enrichment.md) for what is sent. A full MAC address, raw captures and your username on this machine are never sent, and no setting changes that.

Saving settings in the dashboard rewrites the file, without its comments.
