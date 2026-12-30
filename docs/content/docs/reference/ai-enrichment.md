---
title: "AI enrichment"
description: "How a model can suggest what an unidentified device is, and what it is and is not told"
icon: "psychology"
weight: 355
---

AI enrichment asks a model what devices are when discovery leaves it open. It is off by default. While it is off, no agent CLI is started.

Turn it on in the **Scans** view or with [`ai.enabled`](configuration.md#ai-enrichment). It runs the `claude` or `copilot` CLI that is already signed in on this machine, with no tools; Network Atlas reads and stores no API key. See [the decision on the agent CLI](../adrs/012-ai-through-the-local-agent-cli.md).

## When it asks

- A request starts shortly after a sweep or inventory, or when you choose to enrich now.
- A device waits when its evidence changed since it was last answered, unless both its type and its name are already stated by the device or set by you.
- One request holds at most 20 devices; the rest wait for the next. Only one is out at a time.
- **Analyse again** on the page of a device that is still unidentified asks about that device alone, without waiting for its evidence to change.
- `daily_limit` (default 5) caps the calls in a calendar day. A retry after an unusable answer counts, so the limit can be passed by one. A test of the CLI does not count.

Answers are stored as suggestions with the model and confidence. A suggestion never overrides anything: you accept or dismiss it on the device page.

When the evidence is thin, the model is asked for the most likely type with low confidence. A device that answers nothing and has a private MAC address may be suggested as a phone for that reason alone, so read the rationale before accepting. A device that was asked about and got no type shows **Analysed, still unidentified**, and its page says what there was to go on.

## Privacy

A request sends data about your network to the provider of the CLI you chose.

| Sent | Switch |
| --- | --- |
| Vendor, names and hostnames | `ai.send.names` |
| Service names, model, UPnP type and service banners | `ai.send.services` |
| Whether the device uses a private MAC address | always |

Never sent: full MAC addresses, the vendor prefixes of recorded devices, IP addresses as fields, raw captures, your username on this machine, your notes, your tags and anything else you typed. MAC addresses, the vendor prefixes of recorded devices and your username are removed from every string.

The limits of that:

- Names and banners are text that devices choose. They can contain people's names, such as a phone named after its owner, or an IP address.
- Turning off `ai.send.names` does not remove names that are inside page titles, certificate subjects or model text. Those are sent under `ai.send.services`.
- Only the username of the account that runs Network Atlas is redacted.
- The last half of the address of an interface that the atlas has no record of could be in a name, and so could a cut address of an unrecorded device, which cannot be recognised. The vendor name, when sent, narrows the possible prefixes and gives the prefix away for a vendor that has only one. See [the decision on what is sent](../adrs/014-ai-payload.md).

The Scans view previews the next request before you turn enrichment on. The CLI gets the keys, tokens and proxies in the environment of Network Atlas, but not the known variables that point it at another endpoint or make it record or export what it is given. Other ways to do so remain, such as settings that an administrator manages. While a call runs, the prompt is visible to other users of this machine in the process list.
