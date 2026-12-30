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

A request holds only the vendor, names, services and probe results of each device, and whether its MAC address is private. It holds no full MAC address, no username and no raw captures. No vendor prefix is sent as a field, and the prefixes of recorded devices are stripped from every string.

## Rejected alternatives

- **Sending the device record whole**: no reason was recorded. The whole record includes the MAC address and other details that the decision keeps on the machine.

## Consequences

- Any further field has to be a deliberate addition to this decision, not a side effect of a larger device record.
- The model sees the vendor name but is not given the vendor prefix. A device may advertise the last half of a MAC address that the atlas has no record of, and the prefix would complete it.
- These limits are accepted:
  - A cut address whose prefix matches no recorded device cannot be recognised.
  - The last half of the address of an unrecorded interface is still sent.
  - The vendor name is still sent. It narrows the possible prefixes, and gives the prefix away for a vendor that has only one.
- Names and service names are sent, and they can themselves be personal, such as a phone named after its owner.
