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

- `serve` runs in the foreground. It listens for devices, scans on schedule, and serves the [dashboard](viewing-the-atlas.md), the [API](api.md) and `/network-data/latest.json`. The API has routes that edit, accepted from this machine only. The data directory is `network-data` under `--root`. Repository files and raw capture files are not served. Only one `serve` or daemon can use a data directory at a time.
- `collect` runs one sweep and one inventory into the store (`atlas.db` in the data directory) and replaces `latest.json`. It probes only the subnets in `scan.approved_subnets`, and names the connected ones that are not approved. Banner reading and name lookups are part of its inventory.
- `generate` writes `snapshot.json` from the store; `--publish` also replaces `latest.json`. It fails when nothing is stored.
- `import` adds earlier raw runs to the store, the oldest first, so that devices keep when they were first seen. Without `RUN` it takes every complete run in the data directory that `collect` or the server did not make. It sends nothing to the network, and a run is imported once. It is optional: without it, sweeps and inventories find the devices again, but with new first-seen dates.
- `validate` checks the snapshot version, required fields, node categories, statuses, unique IDs, facts, services, and evidence.
- `schema` prints the packaged JSON Schema.
- `tls status` shows configuration and certificate expiry, `trust` performs interactive CA trust setup, `regenerate` replaces the CA and server certificate, and `export-ca [PATH]` writes the CA to a file or standard output.

For `collect`, `generate` and `import`, `--output-root` defaults to `data_root` of the [configuration](configuration.md). A relative `data_root`, such as the default `network-data`, is relative to the directory you run the command in.

`collect` and `import` can run while the server does. An open page does not hear of what they change; reload it to see it.

For example, to add the runs of an earlier release to the store and publish a snapshot of it:

```bash
network-atlas import
network-atlas generate --publish
```

A run without `collection-complete.txt` is not imported. A snapshot is validated before it is written, and a failed generation does not replace a valid `latest.json`.
