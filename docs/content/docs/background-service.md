---
title: "Background service"
description: "Run the dashboard as a systemd user service"
icon: "dns"
weight: 200
---

Install Network Atlas as a systemd **user** service:

```bash
network-atlas daemon install --root .
network-atlas daemon status
network-atlas daemon logs --follow
network-atlas daemon restart
network-atlas daemon stop
network-atlas daemon remove
```

`install` persists an absolute data root (`network-data` under `--root`), writes and enables `network-atlas.service`, starts it, and waits for a verified `/api/health` response. It also attempts login lingering so the service can survive logout. `remove` only removes the user unit; captures, configuration, certificates, and logs remain.

The daemon serves both the configured `server_port` and a hostname URL at `https://network-atlas:<bare_port>`. During installation, it selects an available random `bare_port` and saves it in the configuration; set that top-level value yourself to override it, then run `network-atlas daemon restart`. If `127.0.0.1 network-atlas` is absent from `/etc/hosts`, installation runs `sudo` to add it and prompts for elevation when necessary. No privileged ports or sysctl changes are used. The daemon itself never modifies `/etc/hosts` or system trust stores.

While it runs, the service [listens and scans](reference/collection.md), and serves the dashboard and [API](reference/api.md). One server at a time can use a data directory, so stop the service before you run `serve` on the same one. The service adds `~/.local/bin` to its `PATH`, where an [agent CLI](reference/ai-enrichment.md) is often installed.

The service files are:

- configuration: `$XDG_CONFIG_HOME/network-atlas/config.yaml` (normally `~/.config/network-atlas/config.yaml`);
- user unit: `$XDG_CONFIG_HOME/systemd/user/network-atlas.service`;
- certificates: `$XDG_CONFIG_HOME/network-atlas/tls/`;
- rotating logs: `$XDG_STATE_HOME/network-atlas/logs/` (normally `~/.local/state/network-atlas/logs/`).

Logs rotate at 10 MiB, with four gzip archives. `daemon foreground` is the systemd entry point and can also be used for manual service testing. The top-level `restart`, `stop`, and `status` commands remain compatibility aliases for their `daemon` equivalents.
