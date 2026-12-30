---
title: "Viewing the atlas"
description: "What the dashboard shows and how to find your way around it"
icon: "hub"
weight: 330
---

The dashboard is a page of plain HTML, CSS and JavaScript modules. Its source is stored under `projects/network-atlas/internal/resources/ui/` and embedded in the executable, so no separate files are required at runtime. It reads `/api/devices` and follows `/api/events`; until the server provides those routes it shows an error with a button to try again. The devices view has:

- a contact scope that places devices by type and by how recently they were seen;
- counts, a banner for new devices and the state of AI enrichment;
- filters, and a search across names, addresses, vendors, tags and services;
- a table of devices, with the selected device's details beside it on wide screens.

Opening a device shows everything known about it:

- each fact with its source and level, facts that another one overrules, and suggestions from a model to accept or dismiss;
- its services, the raw evidence behind them, presence over 30 days and its history, including your own edits;
- buttons to rename, tag, set the type of or forget the device, and a note.

Forgetting a device removes its facts, tags, note and presence, but its past changes stay in Changes. If a device is removed or merged into another while you are writing its note, the unsaved text stays on screen to copy.

What you set yourself wins over anything discovered. Clearing a name or type shows the discovered one again. An accepted suggestion for the model stays: there is no edit that changes or removes it.

`/network-map.html`, the address of the earlier page, shows the dashboard too. The snapshot stays available at `/network-data/latest.json`.
