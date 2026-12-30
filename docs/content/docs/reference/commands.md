---
title: "Commands"
description: "Every command of the network-atlas CLI and what it does"
icon: "terminal"
weight: 310
---

```bash
network-atlas collect [--output-root DIR]
network-atlas generate [--output-root DIR] [--publish]
network-atlas import [RUN] [--output-root DIR]
network-atlas validate SNAPSHOT
network-atlas schema
network-atlas serve [--root .] [--bind 127.0.0.1] [--port 8000]
network-atlas daemon install|remove|start|stop|restart|status|logs|foreground
network-atlas tls status|trust|regenerate|export-ca
network-atlas update
```

- `collect` runs one sweep and one inventory into the store (`atlas.db` in the data directory) and atomically replaces `latest.json`. It probes only the subnets in `scan.approved_subnets`, and names the connected ones that are not approved.
- `generate` writes `snapshot.json` from the store; `--publish` also replaces `latest.json`.
- `import` adds earlier raw runs to the store, the oldest first, so that devices keep when they were first seen. Without `RUN` it takes every complete run in the data directory that `collect` or the service did not make. It sends nothing to the network, and a run is imported once.
- `validate` checks the snapshot version, required fields, node categories, statuses, unique IDs, facts, services, and evidence.
- `schema` prints the packaged JSON Schema.
- `serve` runs in the foreground. It listens for devices, scans on schedule and serves only the dashboard (`/`, `/network-map.html` and its files under `/ui/`), `/network-data/latest.json`, and `/api/health` for GET and HEAD requests. Repository files and raw captures are never exposed. Only one `serve` or daemon can use a data directory at a time. The inventory, once a day by default, reads the service banners (ports 22, 80, 443, 8080 and 8443) of the online devices on approved networks; a sweep does not.
- `tls status` shows configuration and certificate expiry, `trust` performs interactive CA trust setup, `regenerate` replaces the CA and server certificate, and `export-ca [PATH]` writes the CA to a file or standard output.

`--output-root` defaults to `data_root` of the configuration. The raw captures of a run are deleted after 7 days. Runs made by earlier releases are not marked as such and are kept until you delete them.


The settings the commands read are described in [Configuration](configuration.md).
