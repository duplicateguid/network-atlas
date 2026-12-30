---
title: "Data layout"
description: "The database, the raw captures of a scan and the snapshot schema"
icon: "folder"
weight: 340
---

Both `network-data/` and `artifacts/` are intentionally excluded from Git.

```text
network-data/
├── atlas.db            the database (with atlas.db-wal and atlas.db-shm while open)
├── atlas.*.lock        lock files
├── YYYYMMDD-HHMMSS/    raw captures of one sweep or inventory
├── latest.json         snapshot published by collect or generate --publish
└── snapshot.json       snapshot written by generate
```

## Database

`atlas.db` is the source of truth: devices, addresses, facts, services, sightings, changes, scan runs, collector states and the state of AI enrichment. The database files are readable by their owner only.

| Kept | For |
| --- | --- |
| Sightings | 90 days |
| Raw evidence shown on a device page | 7 days |
| Changes, including the history of a forgotten device | for good |
| Scan runs and AI call records | for good |
| Devices and your edits | until you forget the device |

## Raw captures

Each sweep and each inventory gets a new directory. Command captures include the command, start and finish times, output, and exit status where available. The captures of a run that Network Atlas made and marked are deleted after 7 days; what was read from them stays in the database. Unmarked directories, such as runs of an earlier release, are never deleted.

Raw captures are written with mode `0644` in directories with mode `0755`, subject to your umask. They are private only if `network-data/` itself has mode `0700`. Network Atlas gives it that mode when it creates it with the database, but an existing directory keeps its mode, so an upgraded installation may have `0755`. To close it to other users:

```bash
chmod 700 network-data
```

| Raw file | Tier | Source or purpose |
| --- | --- | --- |
| `metadata.txt` | both | Collection time, hostname, kernel, user, working directory |
| `ip-addresses.txt`, `ipv4-routes.txt` | both | Interfaces, addresses, IPv4 routes |
| `ip-neighbors-after.txt` | both | Neighbor cache |
| `ipv4-connected-routes.txt` | sweep | Directly connected IPv4 subnets |
| `ip-neighbors-before.txt` | sweep | Neighbor cache before host discovery |
| `nmap-<subnet>.txt` | sweep | Host discovery for each approved subnet |
| `ip-links.txt`, `ipv6-routes.txt` | inventory | Links, IPv6 routes |
| `nmcli-status.txt`, `nmcli-device-details.txt` | inventory | NetworkManager state, DNS, and device details, when it is running |
| `networkctl-status.txt` | inventory | systemd-networkd state, when it is running |
| `local-sockets.txt` | inventory | Listening TCP and UDP sockets from `ss -tulpen` |
| `usb-devices.txt`, `usb-tree.txt` | inventory | USB inventory and topology |
| `pci-devices.txt` | inventory | PCI inventory |
| `bluetooth-*.txt` | inventory | Controller, paired-device, and connected-device captures |
| `mdns-services.txt` | inventory | mDNS/DNS-SD advertisements |
| `mdns-address-names.txt` | inventory | mDNS names of neighbors on approved subnets |
| `collection-complete.txt` | both | Written last to mark a finished run |

The captures and the database hold hostnames, IP and MAC addresses, usernames, service names and hardware details. Keep them local and review them before sharing.

## Snapshot schema

`latest.json`, `snapshot.json` and `/network-data/latest.json` are exports of the database in schema version `1.0.0`, so `validate` and `schema` keep working. The server builds the one it serves from the database on each request. The files are readable by their owner only. The canonical JSON Schema is at [`projects/network-atlas/internal/resources/network-snapshot.schema.json`](https://github.com/duplicateguid/network-atlas/blob/main/projects/network-atlas/internal/resources/network-snapshot.schema.json) and is embedded in the executable.

Top-level fields are `schemaVersion`, `snapshotId`, `collectedAt`, `generatedAt`, `host`, `status`, `collectors`, `warnings`, and `nodes`. Every node has a stable ID within the snapshot, display fields, status, facts, structured services, addresses, and evidence references back to raw files.
