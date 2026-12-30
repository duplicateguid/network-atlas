---
title: "Listen through ip and avahi-browse"
description: "Neighbour and mDNS events come from long-running system commands, not new Go libraries."
icon: "description"
weight: 60
params:
  status: "Accepted"
  tags: ["discovery"]
---

## Context

Noticing a device between scans means listening for neighbour and mDNS events. The collector already gets its data by running system tools.

## Decision

Network Atlas runs `ip monitor neigh` and `avahi-browse -arpk` as long-running subprocesses and reads their output.

## Rejected alternatives

- **A netlink library and a Go mDNS stack**: they are two new dependencies.

## Consequences

- Listening uses the same tools as collection and adds no dependency.
- Listening is not silent on the network. The listeners send no probes, but `avahi-browse` makes `avahi-daemon` send ordinary mDNS queries on every interface avahi uses.
- The daemon has to supervise both processes: restart one that exits and stop them cleanly.
- When a tool is missing, its listener is off. This is reported once.
