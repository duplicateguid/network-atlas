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

When the user asks again about one device, the request also holds the rejected names: up to ten names that a model proposed for that device before and that were offered as a suggestion or matched the name shown. This is a deliberate addition, so that the model proposes another name. They are cleaned like every other string, and are left out when names are not sent, as an earlier name may come from a hostname. Other requests and the preview never hold them.

The user's tags are never sent. The tags that a model suggests are matched to them on this machine, after the answer.

## Rejected alternatives

- **Sending the device record whole**: no reason was recorded. The whole record includes the MAC address and other details that the decision keeps on the machine.
- **Sending the user's tags**, so that the model reuses them: they are what the user typed, and matching the answer locally gives the same spelling.

## Consequences

- Any further field has to be a deliberate addition to this decision, not a side effect of a larger device record.
- The model sees the vendor name but is not given the vendor prefix. A device may advertise the last half of a MAC address that the atlas has no record of, and the prefix would complete it.
- These limits are accepted:
  - A cut address whose prefix matches no recorded device cannot be recognised.
  - The last half of the address of an unrecorded interface is still sent.
  - The vendor name is still sent. It narrows the possible prefixes, and gives the prefix away for a vendor that has only one.
- A name that the user accepted from a suggestion can be sent as a rejected name, because a model proposed it. A name is never sent only because the user typed it.
- Names and service names are sent, and they can themselves be personal, such as a phone named after its owner.
