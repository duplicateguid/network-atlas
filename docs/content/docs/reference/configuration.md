---
title: "Configuration"
description: "The settings for the data root, ports, TLS, release update checks and AI enrichment"
icon: "settings"
weight: 320
---

Network Atlas reads `$XDG_CONFIG_HOME/network-atlas/config.yaml` (normally `~/.config/network-atlas/config.yaml`).
`network-atlas daemon install` writes it; see [Background service](../background-service.md).

The configuration supports `data_root`, `listen_address`, `server_port`, `bare_port`, `tls.enabled`, `tls.cert_file`, and `tls.key_file`. Custom certificate and key paths must be supplied together. Set `auto_update: false` to disable release update checks and omit the `update` command.

AI enrichment is off until it is turned on. Its settings, with their defaults:

```yaml
ai:
  enabled: false
  cli: claude        # or copilot; must be signed in and on PATH
  model: default     # a model of that CLI; default leaves the choice to it
  daily_limit: 5     # calls in one day; 0 allows none
  send:
    names: true      # vendor and names
    services: true   # services and probe results
```

There is no key to set. A full MAC address, raw captures and usernames are never sent, and no setting changes that; see [the decision on what is sent](../adrs/014-ai-payload.md).

The CLI gets the keys, tokens and proxies in the environment of Network Atlas, but not the known variables that point it at another endpoint or make it record or export what it is given. That leaves other ways to do so, such as settings that an administrator manages; see [the decision on the agent CLI](../adrs/012-ai-through-the-local-agent-cli.md).

For example, to add the runs of an earlier release to the store and publish a snapshot of it:

```bash
network-atlas import
network-atlas generate --publish
```

A run without `collection-complete.txt` is not imported. A snapshot is validated before it is written, and a failed generation does not replace a valid `latest.json`.
