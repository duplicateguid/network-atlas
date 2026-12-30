---
title: "Viewing the atlas"
description: "What the dashboard shows and how to find your way around it"
icon: "hub"
weight: 330
---

The dashboard is a page of plain HTML, CSS and JavaScript modules. Its source is stored under `projects/network-atlas/internal/resources/ui/` and embedded in the executable, so no separate files are required at runtime. It reads the [API](api.md) and follows its events, so it updates without a reload. The devices view has:

- a contact scope that places devices by type and by how recently they were seen; choosing a contact opens that device;
- counts, a banner for new devices and the state of AI enrichment. For one new device the banner offers **Open** and **Mark known**; for several, **Review** filters the list to New;
- filters, and a search across names, addresses, vendors, tags and services;
- a table of devices. A click anywhere on a row opens the page of that device, unless you have selected text in the row. The name is a link, so it also works from the keyboard and opens in a new tab with Ctrl-click.

The devices view and the page of a device are centred and keep to a limited width. On a wide window, the page of a device has presence, history and the note beside its facts, services and evidence.

## Accepting suggestions together

While any device has a suggestion, the AI enrichment strip has **Accept all AI suggestions**, also when enrichment has been turned off. It opens a list above the search with a row for every device that has one, whatever the filter. A row shows the proposed and current name, the other suggestions and tags, the reason, the confidence (the lowest of the device's suggestions) and which of your own values it would replace. A tick stands for all the suggestions of a device; nothing is accepted until you choose **Accept ticked**.

Rows with low confidence, and rows that would replace a name, type or model that you set, start unticked. Suggested tags are only added, so they never count as replacing. Your ticks stay while the page updates; a suggestion that changes starts again from its default. **Accept ticked** accepts the ticked rows and says for how many devices, and how many suggestions were replaced meanwhile and not accepted. **Cancel** closes the list. Dismissing a suggestion is done on the page of the device.

## The page of a device

A device's page shows everything known about it:

![The page of one device with fictional demonstration data](/images/network-atlas-device-details.png)

- each fact with its source and level, facts that another one overrules, and suggestions from a model to accept or dismiss one at a time;
- its services, the raw evidence behind them, presence over 30 days and its history, including your own edits;
- buttons to rename, tag, set the type or model of, or forget the device, and a note.

When a device has suggestions, a strip above the figures names their kinds and confidence, and which of your own values would be replaced. The values are in the table of facts, where suggested tags show as additions, such as `+ smart-home`. With two or more suggestions, **Accept all** accepts every one of them, also a low-confidence one or one that replaces your value: there is nothing to tick here. Accepting suggested tags adds them to your tags, up to 32 in all.

**Suggest again**, beside the name, asks the model about this device alone and for [a different name](ai-enrichment.md#asking-again). It reads **Suggest a name** while the device has no suggestion and either has not been asked about or is queued to be asked again. It cannot be pressed while the device is being analysed. It needs AI enrichment on and counts towards the daily limit. If the answer brings nothing new, the page says so.

### Moving around

**‹ Devices** or Esc goes back to the list, also on a page that you opened from a link. Esc first closes an open dialog, or leaves the text field you are in; press it again to go back. An unsaved note is kept until you reload the page.

The list returns at the same scroll position, filter and search, with the row of the last device marked and focused. It scrolls to that row when the row would be out of view.

Next to **‹ Devices** are the previous and next device, with their names and the position, such as `8 of 10`. They follow the list as you last saw it, so a filter or search narrows them. They do not add to the browser history, so Back returns to where the first device was opened from, usually the list. They are missing when the device is not in that list, such as on a page opened by its address before you have seen the list.

### Edits

Forgetting a device removes its facts, tags, note and presence, but its past changes stay in Changes. If a device is removed or merged into another while you are writing its note, the unsaved text stays on screen to copy.

What you set yourself wins over anything discovered. **Set model** changes only your own model, and shows the discovered one as a placeholder. Clearing a name, type or model, also one that you accepted from a suggestion, shows the discovered one again.

## The changes view

The changes view lists what happened on the network over the last 24 hours, 7 days or 30 days, grouped by day:

- filters for new devices, devices that came and went, addresses, services and this machine;
- how many sweeps finished in that period, and how many of them found a change;
- buttons on a new device to name it or mark it as known;
- the devices that need a look: new ones that are not identified, and ones with a private MAC. Marking a device as known takes it off this list;
- the highest number of devices online in each 4-hour block of the last 7 days.

Your own edits are not in this list; they are in the history of each device. A long list is shown 50 changes at a time.

## The scans view

The scans view shows how Network Atlas looks for devices, and holds its settings:

- the scan that is running, with its progress, and buttons to run a sweep or the inventory now;
- each collector with its last run, how long it took and what it found, and the most recent runs;
- the schedule of the sweep and the inventory. The inventory, once a day by default, reads the service banners (ports 22, 80, 443, 8080 and 8443) of the online devices on approved networks; a sweep does not. A device that joins after the inventory has no banners until the next one;
- the private networks this machine is on. Host probes go only to private networks you approved (here or in the configuration file), but mDNS questions go out on every network this machine is on, approved or not. An approval is for the address range, so it also holds on another network that uses the same range, and it can only be taken back in the configuration file;
- AI enrichment: whether it is on, which agent CLI and model it uses, the daily call limit and what is sent, with a preview of the next request. Never sent: full MAC addresses, raw captures, your username on this machine, your notes and tags. Only that username is redacted, so device names may contain people’s names. Whether a device uses a private MAC address is sent whatever is ticked. A request holds at most 20 devices and the rest wait. An answered device is sent again only when what is known about it changes, or when you choose **Suggest again** on its page; one without a usable answer is tried again. The preview follows the saved settings. The CLI can be tested, and its models refreshed, only while AI is on. See [AI enrichment](ai-enrichment.md);
- how much is stored, and a button to export the snapshot, which holds the full MAC and IP addresses of your devices.

Settings change when you choose Save, and only from the machine that Network Atlas runs on. What you have not saved stays as you typed it when the page updates, but is lost when you leave the view.

## Addresses

The dashboard is at `/`; `/network-map.html`, the address of the earlier page, shows it too. The snapshot stays available at `/network-data/latest.json`. What `network-atlas collect` or `import` change while the server runs appears after a reload.
