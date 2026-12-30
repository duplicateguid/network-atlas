---
title: "Viewing the atlas"
description: "What the dashboard shows and how to find your way around it"
icon: "hub"
weight: 330
---

The dashboard is a page of plain HTML, CSS and JavaScript modules. Its source is stored under `projects/network-atlas/internal/resources/ui/` and embedded in the executable, so no separate files are required at runtime. It reads the [API](api.md) and follows its events, so it updates without a reload. The devices view has:

- a contact scope that places devices by type and by how recently they were seen;
- counts, a banner for new devices and the state of AI enrichment;
- filters, and a search across names, addresses, vendors, tags and services;
- a table of devices, with the selected device's details beside it on wide screens.

Opening a device shows everything known about it:

![The page of one device with fictional demonstration data](/images/network-atlas-device-details.png)

- each fact with its source and level, facts that another one overrules, and suggestions from a model to accept or dismiss;
- its services, the raw evidence behind them, presence over 30 days and its history, including your own edits;
- buttons to rename, tag, set the type of or forget the device, and a note.

Forgetting a device removes its facts, tags, note and presence, but its past changes stay in Changes. If a device is removed or merged into another while you are writing its note, the unsaved text stays on screen to copy.

What you set yourself wins over anything discovered. Clearing a name or type shows the discovered one again. An accepted suggestion for the model stays: there is no edit that changes or removes it.

The changes view lists what happened on the network over the last 24 hours, 7 days or 30 days, grouped by day:

- filters for new devices, devices that came and went, addresses, services and this machine;
- how many sweeps finished in that period, and how many of them found a change;
- buttons on a new device to name it or mark it as known;
- the devices that need a look: new ones that are not identified, and ones with a private MAC. Marking a device as known takes it off this list;
- the highest number of devices online in each 4-hour block of the last 7 days.

Your own edits are not in this list; they are in the history of each device. A long list is shown 50 changes at a time.

The scans view shows how Network Atlas looks for devices, and holds its settings:

- the scan that is running, with its progress, and buttons to run a sweep or the inventory now;
- each collector with its last run, how long it took and what it found, and the most recent runs;
- the schedule of the sweep and the inventory. The inventory, once a day by default, reads the service banners (ports 22, 80, 443, 8080 and 8443) of the online devices on approved networks; a sweep does not. A device that joins after the inventory has no banners until the next one;
- the private networks this machine is on. Host probes go only to private networks you approved (here or in the configuration file), but mDNS questions go out on every network this machine is on, approved or not. An approval is for the address range, so it also holds on another network that uses the same range, and it can only be taken back in the configuration file;
- AI enrichment: whether it is on, which agent CLI and model it uses, the daily call limit and what is sent, with a preview of the next request. Never sent: full MAC addresses, raw captures, your username on this machine, your notes and tags. Only that username is redacted, so device names may contain people’s names. Whether a device uses a private MAC address is sent whatever is ticked. A request holds at most 20 devices and the rest wait. An answered device is sent again only when what is known about it changes; one without a usable answer is tried again. The preview follows the saved settings. The CLI can be tested, and its models refreshed, only while AI is on. See [AI enrichment](ai-enrichment.md);
- how much is stored, and a button to export the snapshot, which holds the full MAC and IP addresses of your devices.

Settings change when you choose Save, and only from the machine that Network Atlas runs on. What you have not saved stays as you typed it when the page updates, but is lost when you leave the view.

The dashboard is at `/`; `/network-map.html`, the address of the earlier page, shows it too. The snapshot stays available at `/network-data/latest.json`. What `network-atlas collect` or `import` change while the server runs appears after a reload.
