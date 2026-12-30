---
title: "Overview"
description: "A native Go CLI and local web dashboard that remembers the devices on your network and shows what changed"
icon: "home"
weight: 10
---

The local network, at a glance.

Network Atlas is a native Go CLI and local web dashboard for Linux. It keeps the devices it finds in a local database, so it knows when each one first appeared, when it was last seen and what changed. While it runs, it listens for devices, scans on a schedule and updates the open page without a reload. It probes only the subnets that you approve.

![The devices view with fictional demonstration data](/images/network-atlas-overview.png)

The screenshots on these pages use entirely fictional hostnames, addresses, hardware, and services.

## What it does

- **Remembers devices.** A device is kept by its MAC address, with its names, addresses, services, history and your own names, tags and notes.
- **Discovers in three tiers.** It listens all the time, sweeps the approved networks every 15 minutes and takes a slower inventory once a day. See [Discovery and probes](reference/collection.md).
- **Says where each fact comes from.** What you set wins over what a device states, which wins over what a rule derives.
- **Can ask a model, if you turn it on.** [AI enrichment](reference/ai-enrichment.md) is off by default and only ever makes suggestions.
- **Stays local.** The server listens on loopback HTTPS by default and does not serve the raw capture files. It can run as a systemd user service.

## Where to go next

| Page | Read it to |
| --- | --- |
| [Getting started](getting-started.md) | build Network Atlas, approve a network and open the dashboard |
| [Background service](background-service.md) | run the dashboard as a systemd user service |
| [Commands](reference/commands.md) | see every command |
| [Configuration](reference/configuration.md) | change the schedule, approved networks, ports, TLS and AI enrichment |
| [Viewing the atlas](reference/viewing-the-atlas.md) | find your way around the dashboard |
| [Data layout](reference/data-layout.md) | find the database, the raw captures and the snapshot |
| [Discovery and probes](reference/collection.md) | see which tools are used and what is sent to the network |
| [AI enrichment](reference/ai-enrichment.md) | see what a model is told, and what it is never told |
| [API](reference/api.md) | read or edit the atlas from a script |
| [Contributing](contributing.md) | build, test and release |
