---
title: "Identify a device by its MAC address"
description: "A device is keyed by MAC; a private MAC is flagged and merged only when the user says so."
icon: "description"
weight: 20
params:
  status: "Accepted"
  tags: ["identity"]
---

## Context

To remember a device between scans, Network Atlas must recognise it when it appears again. Its IP address can change, and a device that uses private MAC addresses can change its MAC as well.

## Decision

A device is keyed by its MAC address. A private (locally administered) MAC is flagged as such. It is merged with an earlier device only when the user says they are the same.

## Rejected alternatives

- **Keying by IP address**: addresses move between devices.

## Consequences

- A device that gets a new address stays the same device, and the move is recorded as a change.
- A device that changes its private MAC appears as a new device until the user merges it.
