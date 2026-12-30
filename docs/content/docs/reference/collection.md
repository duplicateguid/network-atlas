---
title: "Discovery and probes"
description: "The three discovery tiers, the tools they use and what is sent to the network"
icon: "radar"
weight: 350
---

## Three tiers

| Tier | When | What it does |
| --- | --- | --- |
| Listen | all the time the server runs | Reads `ip monitor neigh` and `avahi-browse`, so a device shows up soon after it joins. Sends no probes. |
| Sweep | every 15 minutes, or on request | Finds hosts with `nmap -sn` and searches for UPnP devices on approved networks. |
| Inventory | daily at 06:00, or on request | Lists mDNS services and names, asks devices for names and reads service banners on approved networks. Also records this machine's hardware, sockets and network state. |

A device is away after it misses two sweeps. The **Scan now** button of the dashboard runs a sweep; **Run the inventory** on the Scans view runs the inventory. `network-atlas collect` runs one of each. The schedule is [configurable](configuration.md#scanning).

## What is sent to the network

Probes go only to subnets that are private (`10.0.0.0/8`, `172.16.0.0/12` or `192.168.0.0/16`), directly connected and [approved](configuration.md#scanning). With no approved subnet, a sweep or inventory only reads what this machine already knows. The exceptions are the DNS lookups of `nmap` and mDNS, both described below.

- **Host discovery:** `nmap -sn` with one retry and a 10 s host timeout, in each sweep. Run without root, it makes TCP connection attempts to ports 80 and 443 of every address in the approved subnet, at every sweep.
- **DNS lookups:** `nmap` runs without `-n`, so in every sweep it asks the DNS servers configured on this machine for the name of each host it finds. Those servers may be outside the approved network.
- **UPnP:** one SSDP search per approved network in each sweep, sent to the multicast group `239.255.255.250`. A description is fetched only over HTTP from the address that answered, with a 2 s deadline, at most 256 KiB, no redirects, and at most 8 per address.
- **Names:** NetBIOS node status (UDP 137) and LLMNR to each host, and a reverse DNS question to the gateway, each with a 1 s deadline, in the inventory.
- **mDNS names and services:** `avahi-browse` and `avahi-resolve-address`, in the inventory.
- **Service banners:** in the inventory, so once a day by default (you can also run one on request), one TCP connection to each of ports 22, 80, 443, 8080 and 8443 of the hosts that are online, with a 1 s deadline and at most 64 KiB read. It records the SSH banner, the HTTP page title and `Server` header, and the certificate subject. **Certificates are not verified**, so treat a subject as a claim. HTTPS is read only over TLS 1.2 or later with the default cipher suites of Go: a device that offers only TLS 1.0 or 1.1, or only weaker suites, shows no certificate subject, page title or `Server` header on that port. No credentials are sent, no redirect is followed and no other port is tried for a banner.

This machine is not probed by the name, UPnP or banner probes. There are no vulnerability checks, no logins and no Internet scans.

**mDNS is not limited to approved networks.** `avahi-browse` makes the avahi daemon send ordinary mDNS queries on every interface it uses, including from the listener, approved or not. Listening also records devices it hears on networks that are not approved. Devices on container and virtual machine bridges (`docker`, `br-`, `veth`, `virbr` and similar) are left out unless you approve that subnet.

A host firewall may drop the replies to the UPnP search, which arrive from addresses that no packet was sent to. UPnP details are then missing.

Run discovery only on networks you are authorized to probe.

## Tools

The standalone Go executable does not require Go at runtime. Discovery uses these Linux commands when available:

| Tool | Used for |
| --- | --- |
| `ip` (iproute2), `ss` | Interfaces, routes, neighbors, sockets |
| `nmcli`, `networkctl` | NetworkManager and systemd-networkd status |
| `lsusb`, `lspci` | USB and PCI devices |
| `bluetoothctl` | Bluetooth controller and device state |
| `nmap` | Host discovery and the local MAC-prefix database |
| `avahi-browse`, `avahi-resolve-address` | mDNS services and names |

A missing or failed tool does not discard other evidence. Its state is recorded and shown on the Scans view. A tool that does not apply, such as `networkctl` when systemd-networkd is not running, is not run. Tools run at the same time, each with a timeout. A collector that times out three runs in a row is paused, for longer each time it keeps timing out, up to 7 days.

## How devices are told apart

A device is identified by its MAC address. A phone or laptop that uses a private (locally administered) address is flagged, and a new private address usually appears as a new device; there is no way to merge two devices by hand. Names, types and labels that a device does not state are derived from a rule table, and each fact shows its source.
