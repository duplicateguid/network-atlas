---
title: "Limit what is sent to the model"
description: "A model receives vendor, names, services and probe results, and never a full MAC, a username or raw captures."
icon: "description"
weight: 140
params:
  status: "Accepted"
  tags: ["ai", "security"]
---

## Context

Enrichment sends data about the local network to a model outside the machine. A device record holds more than the model needs to suggest a type or a name.

## Decision

A request holds only the vendor, names, services and probe results of each device. It holds no full MAC address, no username and no raw captures.

## Rejected alternatives

- **Sending the device record whole**: no reason was recorded. The whole record includes the MAC address and other details that the decision keeps on the machine.

## Consequences

- Any further field has to be a deliberate addition to this decision, not a side effect of a larger device record.
- The model sees the vendor but not the full MAC address.
- Names and service names are sent, and they can themselves be personal, such as a phone named after its owner.
