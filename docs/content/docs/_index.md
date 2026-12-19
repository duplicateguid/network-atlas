---
title: "Overview"
---

The local network, at a glance.

Network Atlas is a native Go CLI and local web dashboard. It collects a point-in-time inventory of the current Linux machine, its private local network, attached USB and PCI hardware, advertised network services, and selected listening sockets. The embedded HTML page presents the resulting JSON as an interactive graph.

Collection remains manual: there is no scheduler, polling loop, backend mutation API, or embedded fallback snapshot.

![Network Atlas overview with fictional demonstration data](images/network-atlas-overview.png)

The screenshots on these pages use entirely fictional hostnames, addresses, hardware, and services.


## Where to go next

| Page | Read it to |
| --- | --- |
| [Getting started](getting-started.md) | build Network Atlas, collect a snapshot and open the map |
| [Background service](background-service.md) | run the dashboard as a systemd user service |
| [Commands](commands.md) | see every command |
| [Configuration](configuration.md) | change ports, TLS and the data root |
| [Viewing the atlas](viewing-the-atlas.md) | find your way around the map |
| [Data layout](data-layout.md) | read the raw captures and the snapshot schema |
| [Collection and scope](collection.md) | see which tools are used and what is probed |
| [Contributing](contributing.md) | build, test and release |
