---
title: "Getting started"
description: "Build Network Atlas, collect a snapshot and open the map"
icon: "rocket_launch"
weight: 100
---

Building requires Linux, [Go](https://go.dev/) 1.27.5 or newer, and [Task](https://taskfile.dev/). The collector uses the system tools listed below when available.

```bash
# Build artifacts/network-atlas
task build

# Sweep and inventory the approved subnets once, and publish latest.json
network-atlas collect

# Serve the page on loopback HTTPS
network-atlas serve
```

Open <https://127.0.0.1:8000/network-map.html>. The first HTTPS start creates a local certificate authority and server certificate. To trust that CA in the system and supported browser stores, run `artifacts/network-atlas tls trust` interactively; this can request `sudo` access and may install `mkcert` and NSS tools on apt-based systems. Alternatively, use `tls export-ca` and import the certificate yourself. The CLI's health checks always verify TLS against the local CA; they never disable certificate verification.

TLS defaults to enabled on native Linux and disabled on WSL. Set `tls.enabled` explicitly in the configuration to override either default. Certificate generation itself needs no elevated privileges and the background daemon never invokes `sudo`.

To keep the dashboard running in the background, see [Background service](background-service.md). The [commands](reference/commands.md) page lists everything else the CLI does.
