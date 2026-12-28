---
title: "Configuration"
description: "The settings for the data root, ports, TLS and release update checks"
icon: "settings"
weight: 320
---

Network Atlas reads `$XDG_CONFIG_HOME/network-atlas/config.yaml` (normally `~/.config/network-atlas/config.yaml`).
`network-atlas daemon install` writes it; see [Background service](../background-service.md).

The configuration supports `data_root`, `listen_address`, `server_port`, `bare_port`, `tls.enabled`, `tls.cert_file`, and `tls.key_file`. Custom certificate and key paths must be supplied together. Set `auto_update: false` to disable release update checks and omit the `update` command.

For example, to regenerate and publish an existing collection:

```bash
network-atlas generate network-data/20261121-160233 --publish
```

A run without `collection-complete.txt` is rejected. Generation and validation happen before publication, and a failed generation does not replace a valid `latest.json`.
