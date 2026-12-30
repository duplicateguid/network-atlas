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
- **Suggest again** on the page of a device asks about that device alone, without waiting for its evidence to change. The button reads **Suggest a name** while the device has no suggestion and either has not been asked about or is queued to be asked again. It cannot be pressed while the device is being analysed.
- `daily_limit` (default 5) caps the calls in a calendar day. A retry after an unusable answer counts, so the limit can be passed by one. A test of the CLI does not count.

Answers are stored as suggestions with the model and confidence. A suggestion never overrides anything until you accept it. You accept or dismiss it on the device page, or [accept several together](viewing-the-atlas.md#accepting-suggestions-together).

When the evidence is thin, the model is asked for the most likely type with low confidence. A device that answers nothing and has a private MAC address may be suggested as a phone for that reason alone, so read the rationale before accepting. A device that was asked about and got no type shows **Analysed, still unidentified**, and its page says what there was to go on.

## Suggested tags

An answer may hold up to two tags of at most 30 characters, which say what the device is used for or where it belongs. They are one suggestion, and accepting it adds them to your tags, up to 32 in all.

A tag that differs from one of yours, on any device, only in case, spaces, hyphens or underscores takes your spelling: `Smart Home` becomes your `smart-home`. This happens on this machine after the answer; your tags are not sent. Tags that the device already has, or that repeat its type, vendor, model or name, are left out. A device with 30 tags or more gets no suggested tags.

## Asking again

The last ten names that a model proposed for a device and that you could see are stored: one that was offered as a suggestion, or that matched the name already shown. A name that was held back because you or the device had set one is not stored. **Suggest again** sends them as rejected names and asks for a different one, and a name that repeats one of them is dropped. It may suggest a name even when you or the device already set one, but not the name that is shown. A type or model that you or the device set is still left alone.

When `ai.send.names` is off the rejected names are not sent, so the model may repeat one. The repeat is still dropped.

## Privacy

A request sends data about your network to the provider of the CLI you chose.

| Sent | Switch |
| --- | --- |
| Vendor, names and hostnames | `ai.send.names` |
| Names that a model proposed for the device before and that you could see, only with **Suggest again** | `ai.send.names` |
| Service names, model, UPnP type and service banners | `ai.send.services` |
| Whether the device uses a private MAC address | always |

Never sent: full MAC addresses, the vendor prefixes of recorded devices, IP addresses as fields, raw captures, your username on this machine, your notes, your tags and anything else you typed. A suggested name that you accepted counts as proposed by a model, not as typed. MAC addresses, the vendor prefixes of recorded devices and your username are removed from every string.

The limits of that:

- Names and banners are text that devices choose. They can contain people's names, such as a phone named after its owner, or an IP address.
- Turning off `ai.send.names` does not remove names that are inside page titles, certificate subjects or model text. Those are sent under `ai.send.services`.
- A rejected name may have been taken from service data, such as a page title or certificate subject, and is still sent while `ai.send.names` is on, even with `ai.send.services` off.
- Only the username of the account that runs Network Atlas is redacted.
- The last half of the address of an interface that the atlas has no record of could be in a name, and so could a cut address of an unrecorded device, which cannot be recognised. The vendor name, when sent, narrows the possible prefixes and gives the prefix away for a vendor that has only one. See [the decision on what is sent](../adrs/014-ai-payload.md).

The Scans view previews the next request before you turn enrichment on. It does not preview **Suggest again**. The CLI gets the keys, tokens and proxies in the environment of Network Atlas, but not the known variables that point it at another endpoint or make it record or export what it is given. Other ways to do so remain, such as settings that an administrator manages. While a call runs, the prompt is visible to other users of this machine in the process list.
