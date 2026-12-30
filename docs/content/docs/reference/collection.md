---
title: "Collection and scope"
description: "Which tools collection uses and what network discovery probes"
icon: "radar"
weight: 350
---

The standalone Go executable does not require Go at runtime. Collection uses these Linux commands when available:

| Tool | Used for |
| --- | --- |
| `ip` (iproute2), `ss` | Interfaces, routes, neighbors, sockets |
| `nmcli`, `networkctl` | NetworkManager and systemd-networkd status |
| `lsusb`, `lspci` | USB and PCI devices |
| `bluetoothctl` | Bluetooth controller and device state |
| `nmap` | Host discovery and the local MAC-prefix database |
| `avahi-browse`, `avahi-resolve-address` | mDNS services and names |

A missing or failed tool does not discard other evidence. Its status is recorded, the snapshot is marked `partial`, and the page displays a warning. A tool that does not apply is left out without a warning: `networkctl` when systemd-networkd is not running, and `nmcli` when NetworkManager is not. Tools run at the same time, each with a timeout, so one that does not respond delays a collection by at most its own timeout.

Active discovery is restricted to private, directly connected IPv4 subnets in `10.0.0.0/8`, `172.16.0.0/12`, and `192.168.0.0/16`, as reported by `ip -4 route show proto kernel scope link`. Other connected subnets are skipped and noted. mDNS is the exception: `avahi-browse` and `avahi-resolve-address` send their queries on every interface that avahi uses, not only on those subnets. Discovery uses `nmap -sn` host probes with limited retries and host timeouts—not port enumeration, vulnerability checks, logins, or Internet scans.

Raw snapshots can contain hostnames, IP and MAC addresses, usernames, service names, and hardware details. Keep them local and review them before sharing. Run discovery only on networks you are authorized to probe.
