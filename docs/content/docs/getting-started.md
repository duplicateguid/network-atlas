---
title: "Getting started"
description: "Build Network Atlas, open the dashboard and approve a network"
icon: "rocket_launch"
weight: 100
---

Building requires Linux, [Go](https://go.dev/) 1.27.5 or newer, and [Task](https://taskfile.dev/). Discovery uses [system tools](reference/collection.md#tools) when they are available.

```bash
# Build artifacts/network-atlas
task build

# Run the dashboard on loopback HTTPS; it listens and scans while it runs
artifacts/network-atlas serve
```

Open <https://127.0.0.1:8000/>. The first HTTPS start creates a local certificate authority and server certificate. To trust that CA in the system and supported browser stores, run `artifacts/network-atlas tls trust` interactively; this can request `sudo` access and may install `mkcert` and NSS tools on apt-based systems. Alternatively, use `tls export-ca` and import the certificate yourself. The CLI's health checks always verify TLS against the local CA; they never disable certificate verification.

TLS defaults to enabled on native Linux and disabled on WSL. Set `tls.enabled` explicitly in the configuration to override either default. Certificate generation itself needs no elevated privileges and the background daemon never invokes `sudo`.

## Approve a network

A new installation probes nothing: no subnet is approved. Approve only networks you are authorized to probe.

1. Open **Scans** and approve your private network.
2. Choose **Run a sweep**, wait for it to finish, then choose **Run the inventory**.

The first inventory runs as soon as the server starts, before you have approved anything, and counts as that day's. Without step 2, names and service banners wait until the next inventory at 06:00. The next scheduled sweep picks up the approval by itself.

Without the dashboard, add the subnet to [`scan.approved_subnets`](reference/configuration.md#scanning) and run `network-atlas collect`.

To keep the dashboard running in the background, see [Background service](background-service.md). The [commands](reference/commands.md) page lists everything else the CLI does.
