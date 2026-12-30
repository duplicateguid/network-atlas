[![CI](https://github.com/duplicateguid/network-atlas/actions/workflows/ci.yaml/badge.svg)](https://github.com/duplicateguid/network-atlas/actions/workflows/ci.yaml)

# network-atlas

<p align="center">
  <a href="https://github.com/duplicateguid/network-atlas/tree/golem-stats"><img src="https://github.com/duplicateguid/network-atlas/raw/golem-stats/stats.svg" alt="Builds of network-atlas in the last 30 days"></a>
</p>

The local network, at a glance.

Network Atlas is a native Go CLI and local web dashboard. It collects a point-in-time inventory of the current Linux machine, its private local network, attached USB and PCI hardware, advertised network services, and selected listening sockets. The embedded HTML page presents the resulting JSON as an interactive graph.

While it runs, the server listens for devices and scans on a schedule, keeping what it finds in a local database. It probes only the subnets that you approve.

![Network Atlas overview with fictional demonstration data](docs/static/images/network-atlas-overview.png)

The screenshots in this README use entirely fictional hostnames, addresses, hardware, and services.

## Documentation

The full documentation is a Hugo site in [`docs/`](docs/content/docs/_index.md). Run `task docs:serve` to read it locally at
http://localhost:1313.

## Quick start

Building requires Linux, [Go](https://go.dev/) 1.27.5 or newer, and [Task](https://taskfile.dev/). The collector uses the system tools listed below when available.

```bash
# Build artifacts/network-atlas
task build

# Sweep and inventory the approved subnets once, and publish latest.json
network-atlas collect

# Serve the page on loopback HTTPS
network-atlas serve
```

Open <https://127.0.0.1:8000/network-map.html>. The first HTTPS start creates a local certificate authority and server certificate. To trust that CA in the system and supported browser stores, run `artifacts/network-atlas tls trust` interactively; this can request `sudo` access and may install `mkcert` and NSS tools on apt-based systems. Alternatively, use `tls export-ca` and import the certificate yourself. The CLI's health checks always verify TLS against the local CA; they never disable certificate verification.

TLS defaults to enabled on native Linux and disabled on WSL. Set `tls.enabled` explicitly in the configuration to override either default. Certificate generation itself needs no elevated privileges and the background daemon never invokes `sudo`.

### Background service

Install Network Atlas as a systemd **user** service:

```bash
network-atlas daemon install --root .
network-atlas daemon status
network-atlas daemon logs --follow
network-atlas daemon restart
network-atlas daemon stop
network-atlas daemon remove
```

`install` persists an absolute data root, writes and enables `network-atlas.service`, starts it, and waits for a verified `/api/health` response. It also attempts login lingering so the service can survive logout. `remove` only removes the user unit; captures, configuration, certificates, and logs remain.

The daemon serves both the configured `server_port` and a hostname URL at `https://network-atlas:<bare_port>`. During installation, it selects an available random `bare_port` and saves it in the configuration; set that top-level value yourself to override it, then run `network-atlas daemon restart`. If `127.0.0.1 network-atlas` is absent from `/etc/hosts`, installation runs `sudo` to add it and prompts for elevation when necessary. No privileged ports or sysctl changes are used. The daemon itself never modifies `/etc/hosts` or system trust stores.

The service files are:

- configuration: `$XDG_CONFIG_HOME/network-atlas/config.yaml` (normally `~/.config/network-atlas/config.yaml`);
- user unit: `$XDG_CONFIG_HOME/systemd/user/network-atlas.service`;
- certificates: `$XDG_CONFIG_HOME/network-atlas/tls/`;
- rotating logs: `$XDG_STATE_HOME/network-atlas/logs/` (normally `~/.local/state/network-atlas/logs/`).

Logs rotate at 10 MiB, with four gzip archives. `daemon foreground` is the systemd entry point and can also be used for manual service testing. The top-level `restart`, `stop`, and `status` commands remain compatibility aliases for their `daemon` equivalents.

## Commands

```bash
network-atlas collect [--output-root DIR]
network-atlas generate [--output-root DIR] [--publish]
network-atlas import [RUN] [--output-root DIR]
network-atlas validate SNAPSHOT
network-atlas schema
network-atlas serve [--root .] [--bind 127.0.0.1] [--port 8000]
network-atlas daemon install|remove|start|stop|restart|status|logs|foreground
network-atlas tls status|trust|regenerate|export-ca
network-atlas update
```

- `collect` runs one sweep and one inventory into the store (`atlas.db` in the data directory) and atomically replaces `latest.json`. It probes only the subnets in `scan.approved_subnets`, and names the connected ones that are not approved.
- `generate` writes `snapshot.json` from the store; `--publish` also replaces `latest.json`.
- `import` adds earlier raw runs to the store, the oldest first, so that devices keep when they were first seen. Without `RUN` it takes every complete run in the data directory that `collect` or the service did not make. It sends nothing to the network, and a run is imported once.
- `validate` checks the snapshot version, required fields, node categories, statuses, unique IDs, facts, services, and evidence.
- `schema` prints the packaged JSON Schema.
- `serve` runs in the foreground. It listens for devices, scans on schedule and serves only the dashboard (`/`, `/network-map.html` and its files under `/ui/`), `/network-data/latest.json`, and `/api/health` for GET and HEAD requests. Repository files and raw captures are never exposed. Only one `serve` or daemon can use a data directory at a time. The inventory, once a day by default, reads the service banners (ports 22, 80, 443, 8080 and 8443) of the online devices on approved networks; a sweep does not.
- `tls status` shows configuration and certificate expiry, `trust` performs interactive CA trust setup, `regenerate` replaces the CA and server certificate, and `export-ca [PATH]` writes the CA to a file or standard output.

`--output-root` defaults to `data_root` of the configuration. The raw captures of a run are deleted after 7 days. Runs made by earlier releases are not marked as such and are kept until you delete them.

The configuration supports `data_root`, `listen_address`, `server_port`, `bare_port`, `tls.enabled`, `tls.cert_file`, and `tls.key_file`. Custom certificate and key paths must be supplied together. Set `auto_update: false` to disable release update checks and omit the `update` command.

For example, to add the runs of an earlier release to the store and publish a snapshot of it:

```bash
network-atlas import
network-atlas generate --publish
```

A run without `collection-complete.txt` is not imported. A snapshot is validated before it is written, and a failed generation does not replace a valid `latest.json`.

## Viewing the atlas

The dashboard is a page of plain HTML, CSS and JavaScript modules. Its source is stored under `projects/network-atlas/internal/resources/ui/` and embedded in the executable, so no separate files are required at runtime. It reads `/api/devices` and follows `/api/events`; until the server provides those routes it shows an error with a button to try again. The devices view has:

- a contact scope that places devices by type and by how recently they were seen;
- counts, a banner for new devices and the state of AI enrichment;
- filters, and a search across names, addresses, vendors, tags and services;
- a table of devices, with the selected device's details beside it on wide screens.

`/network-map.html`, the address of the earlier page, shows the dashboard too. The snapshot stays available at `/network-data/latest.json`.

## Data layout

Both `network-data/` and `artifacts/` are intentionally excluded from Git.

```text
network-data/
├── YYYYMMDD-HHMMSS/
│   ├── metadata.txt
│   ├── ip-addresses.txt
│   ├── ... other raw command captures ...
│   └── collection-complete.txt
├── atlas.db
├── latest.json
└── snapshot.json
artifacts/
└── network-atlas
```

Each collection gets a new directory and earlier raw runs are never overwritten. Command captures include the command, start and finish times, output, and exit status where available.

| Raw file | Source or purpose |
| --- | --- |
| `metadata.txt` | Collection time, hostname, kernel, user, working directory |
| `ip-addresses.txt`, `ip-links.txt` | Interfaces, addresses, links |
| `ipv4-routes.txt`, `ipv6-routes.txt` | Routing tables |
| `ipv4-connected-routes.txt` | Directly connected IPv4 subnets used to scope discovery |
| `ip-neighbors-before.txt`, `ip-neighbors-after.txt` | Neighbor cache before and after discovery |
| `nmcli-status.txt`, `nmcli-device-details.txt` | NetworkManager state, DNS, and device details, when it is running |
| `networkctl-status.txt` | systemd-networkd state, when it is running |
| `local-sockets.txt` | Listening TCP and UDP sockets from `ss -tulpen` |
| `usb-devices.txt`, `usb-tree.txt` | USB inventory and topology |
| `pci-devices.txt` | PCI inventory |
| `bluetooth-*.txt` | Controller, paired-device, and connected-device captures |
| `nmap-<subnet>.txt` | Host discovery for each eligible subnet |
| `mdns-services.txt` | mDNS/DNS-SD advertisements |
| `mdns-address-names.txt` | mDNS name resolution for IPv4 neighbors on private, directly connected subnets |
| `collection-complete.txt` | Written last to mark a finished collection |

### Snapshot schema

Snapshots retain schema version `1.0.0`. The canonical JSON Schema is at `projects/network-atlas/internal/resources/network-snapshot.schema.json` and is embedded in the executable.

Top-level fields are `schemaVersion`, `snapshotId`, `collectedAt`, `generatedAt`, `host`, `status`, `collectors`, `warnings`, and `nodes`. Every node has a stable ID within the snapshot, display fields, status, facts, structured services, addresses, and evidence references back to raw files. Unknown roles remain unknown rather than being inferred from incomplete evidence.

## Collection requirements and scope

The standalone Go executable does not require Go at runtime. Collection uses these Linux commands when available:

| Tool | Used for |
| --- | --- |
| `ip` (iproute2), `ss` | Interfaces, routes, neighbors, sockets |
| `nmcli`, `networkctl` | NetworkManager and systemd-networkd status |
| `lsusb`, `lspci` | USB and PCI devices |
| `bluetoothctl` | Bluetooth controller and device state |
| `nmap` | Host discovery and the local MAC-prefix database |
| `avahi-browse`, `avahi-resolve-address` | mDNS services and names |

A missing or failed tool does not discard other evidence. Its status is recorded, the snapshot is marked `partial`, and the page displays a warning. A tool that does not apply is left out without a warning: `networkctl` when systemd-networkd is not running, and `nmcli` when NetworkManager is not. Tools run at the same time, each with a timeout, so one that does not respond delays a collection by at most its own timeout.

Active discovery is restricted to private, directly connected IPv4 subnets in `10.0.0.0/8`, `172.16.0.0/12`, and `192.168.0.0/16`, as reported by `ip -4 route show proto kernel scope link`. Other connected subnets are skipped and noted. mDNS is the exception: `avahi-browse` and `avahi-resolve-address` send their queries on every interface that avahi uses, not only on those subnets. Discovery uses `nmap -sn` host probes with limited retries and host timeouts—not port enumeration, vulnerability checks, logins, or Internet scans.

Raw snapshots can contain hostnames, IP and MAC addresses, usernames, service names, and hardware details. Keep them local and review them before sharing. Run discovery only on networks you are authorized to probe.

## Development and CI entry points

The repository contains one Go module, the application in `projects/network-atlas`. It builds on the shared `udit.ca/base-cli` module for the command scaffolding and self-update. The application has no Python runtime or PyInstaller dependency.

```bash
task test     # gofmt, go vet, race tests, and 85% statement-coverage gate
task build    # native CGO-disabled build into artifacts/
gol build projects # what CI runs: test, release build, smoke test
task          # build, then test
task snapshot # build and collect
task serve    # foreground server
task status   # daemon status
```

Direct development commands:

```bash
cd projects/network-atlas
go test ./...
go vet ./...
go build .
```

Every pull request must use [Conventional Commits](https://www.conventionalcommits.org/) and strictly increase the semantic version in the root `version.yaml`. CI runs [golem](https://github.com/duplicateguid/golem)'s shared workflow: `gol build projects` runs `task test`, builds the executable, and runs CLI smoke tests.

After a successful push to `main`, CI creates GitHub Release `v<version>` at that commit and attaches the tested Linux executable as `network-atlas`. Releases are immutable: if the tag exists, the job warns and publishes nothing.
