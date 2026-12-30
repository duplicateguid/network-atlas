---
title: "Commands"
description: "Every command of the network-atlas CLI and what it does"
icon: "terminal"
weight: 310
---

```bash
network-atlas collect [--output-root network-data]
network-atlas generate [RUN] [--output-root network-data] [--publish]
network-atlas validate SNAPSHOT
network-atlas schema
network-atlas serve [--root .] [--bind 127.0.0.1] [--port 8000]
network-atlas daemon install|remove|start|stop|restart|status|logs|foreground
network-atlas tls status|trust|regenerate|export-ca
network-atlas update
```

- `collect` creates a timestamped raw run, generates its `snapshot.json`, and atomically publishes `latest.json`.
- `generate` converts an existing raw run into JSON. With no `RUN`, it selects the newest complete run under `--output-root`; `--publish` also replaces `latest.json`.
- `validate` checks the snapshot version, required fields, node categories, statuses, unique IDs, facts, services, and evidence.
- `schema` prints the packaged JSON Schema.
- `serve` runs in the foreground and serves only the dashboard (`/`, `/network-map.html` and its files under `/ui/`), `/network-data/latest.json`, and `/api/health` for GET and HEAD requests. Repository files and raw captures are never exposed.
- `tls status` shows configuration and certificate expiry, `trust` performs interactive CA trust setup, `regenerate` replaces the CA and server certificate, and `export-ca [PATH]` writes the CA to a file or standard output.


The settings the commands read are described in [Configuration](configuration.md).
