---
title: "Probe only approved subnets"
description: "Probes go only to approved, private, directly connected subnets; a new subnet waits for approval."
icon: "description"
weight: 100
params:
  status: "Accepted"
  tags: ["discovery", "security"]
---

## Context

Probes contact other devices to ask for names, descriptions and banners. A laptop joins networks that its user does not own, and discovery should run only on networks the user is authorised to probe.

## Decision

Probes are sent only to addresses on subnets that are private, directly connected and approved. A new subnet waits for approval.

## Rejected alternatives

- **Probing whatever is connected**: no reason was recorded. One effect would be that joining a network is enough to start probing it.

## Consequences

- On a new network, nothing is probed until the user approves its subnet. The subnet is reported so that they can.
- The list of approved subnets becomes part of the configuration.
