---
title: "Overview"
description: "A native Go CLI and local web dashboard that maps the current Linux machine and its private local network"
icon: "home"
weight: 10
---

The local network, at a glance.

Network Atlas is a native Go CLI and local web dashboard. It collects a point-in-time inventory of the current Linux machine, its private local network, attached USB and PCI hardware, advertised network services, and selected listening sockets. The embedded HTML page presents the resulting JSON as an interactive graph.

While it runs, the server listens for devices and scans on a schedule, keeping what it finds in a local database. It probes only the subnets that you approve.

![Network Atlas overview with fictional demonstration data](/images/network-atlas-overview.png)

The screenshots on these pages use entirely fictional hostnames, addresses, hardware, and services.

## What it does

- **One command to collect.** `network-atlas collect` captures interfaces, routes, neighbors, USB and PCI devices, Bluetooth, mDNS services and listening sockets, then publishes a validated `latest.json`.
- **An interactive map.** The page draws every observed node as a graph, with category filters, text search and device details.
- **Local and scoped.** Discovery is limited to private, directly connected IPv4 subnets, with host probes only. The server listens on loopback HTTPS and never exposes raw captures.
- **Runs as a user service.** It can be installed as a systemd user service with rotating logs, a local certificate authority and a hostname URL. It uses no privileged ports, and the daemon never calls `sudo`.

## Where to go next

| Page | Read it to |
| --- | --- |
| [Getting started](getting-started.md) | build Network Atlas, collect a snapshot and open the map |
| [Background service](background-service.md) | run the dashboard as a systemd user service |
| [Commands](reference/commands.md) | see every command |
| [Configuration](reference/configuration.md) | change ports, TLS and the data root |
| [Viewing the atlas](reference/viewing-the-atlas.md) | find your way around the map |
| [Data layout](reference/data-layout.md) | read the raw captures and the snapshot schema |
| [Collection and scope](reference/collection.md) | see which tools are used and what is probed |
| [Contributing](contributing.md) | build, test and release |
