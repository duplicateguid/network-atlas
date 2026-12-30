---
title: "Data layout"
description: "The raw captures of a collection run and the snapshot schema"
icon: "folder"
weight: 340
---

Both `network-data/` and `artifacts/` are intentionally excluded from Git.

```text
network-data/
├── YYYYMMDD-HHMMSS/
│   ├── metadata.txt
│   ├── ip-addresses.txt
│   ├── ... other raw command captures ...
│   └── collection-complete.txt
├── atlas.db
├── latest.json
└── snapshot.json
artifacts/
└── network-atlas
```

Each collection gets a new directory and earlier raw runs are never overwritten. The raw captures of a run are deleted after 7 days; what was read from them stays in `atlas.db`. Command captures include the command, start and finish times, output, and exit status where available.

| Raw file | Source or purpose |
| --- | --- |
| `metadata.txt` | Collection time, hostname, kernel, user, working directory |
| `ip-addresses.txt`, `ip-links.txt` | Interfaces, addresses, links |
| `ipv4-routes.txt`, `ipv6-routes.txt` | Routing tables |
| `ipv4-connected-routes.txt` | Directly connected IPv4 subnets used to scope discovery |
| `ip-neighbors-before.txt`, `ip-neighbors-after.txt` | Neighbor cache before and after discovery |
| `nmcli-status.txt`, `nmcli-device-details.txt` | NetworkManager state, DNS, and device details, when it is running |
| `networkctl-status.txt` | systemd-networkd state, when it is running |
| `local-sockets.txt` | Listening TCP and UDP sockets from `ss -tulpen` |
| `usb-devices.txt`, `usb-tree.txt` | USB inventory and topology |
| `pci-devices.txt` | PCI inventory |
| `bluetooth-*.txt` | Controller, paired-device, and connected-device captures |
| `nmap-<subnet>.txt` | Host discovery for each eligible subnet |
| `mdns-services.txt` | mDNS/DNS-SD advertisements |
| `mdns-address-names.txt` | mDNS name resolution for IPv4 neighbors on private, directly connected subnets |
| `collection-complete.txt` | Written last to mark a finished collection |

## Snapshot schema

Snapshots retain schema version `1.0.0`. The canonical JSON Schema is at [`projects/network-atlas/internal/resources/network-snapshot.schema.json`](https://github.com/duplicateguid/network-atlas/blob/main/projects/network-atlas/internal/resources/network-snapshot.schema.json) and is embedded in the executable.

Top-level fields are `schemaVersion`, `snapshotId`, `collectedAt`, `generatedAt`, `host`, `status`, `collectors`, `warnings`, and `nodes`. Every node has a stable ID within the snapshot, display fields, status, facts, structured services, addresses, and evidence references back to raw files. Unknown roles remain unknown rather than being inferred from incomplete evidence.
