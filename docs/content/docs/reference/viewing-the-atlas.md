---
title: "Viewing the atlas"
description: "What the map page shows and how to find your way around it"
icon: "hub"
weight: 330
---

The packaged `network-map.html` fetches `network-data/latest.json` with browser caching disabled. Its source is stored under `projects/network-atlas/internal/resources/` and embedded in the executable, so no separate HTML file is required at runtime. The page supports:

- all observed nodes in one graph, with additional rings as the inventory grows;
- category cards that filter the graph;
- text search across names, addresses, services, facts, and evidence;
- device selection with details beside the graph on wide screens;
- manual snapshot reload;
- collection-time, snapshot-ID, and partial-collection status displays.

Missing JSON, malformed JSON, unsupported schema major versions, and incomplete snapshots produce visible error messages. If a reload fails after a successful load, the last valid graph remains visible.

![Filtered network graph and fictional device details](/images/network-atlas-device-details.png)
