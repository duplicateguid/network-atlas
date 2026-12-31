[![CI](https://github.com/duplicateguid/network-atlas/actions/workflows/ci.yaml/badge.svg)](https://github.com/duplicateguid/network-atlas/actions/workflows/ci.yaml)

# network-atlas

<p align="center">
  <a href="https://github.com/duplicateguid/network-atlas/tree/golem-stats"><img src="https://github.com/duplicateguid/network-atlas/raw/golem-stats/stats.svg" alt="Builds of network-atlas in the last 30 days"></a>
</p>

The local network, at a glance.

https://github.com/user-attachments/assets/4952b3f6-aa8a-4e7c-ac6e-9aa7836e8c35

Network Atlas is a native Go CLI and local web dashboard for Linux. It remembers the devices on your network in a local database: when each one first appeared, when it was last seen and what changed. While it runs, it listens for devices, scans on a schedule and updates the page without a reload. It probes only the subnets that you approve.

![The Network Atlas devices view with fictional demonstration data](docs/static/images/network-atlas-overview.png)

The video and the screenshots in this README and the documentation use entirely fictional hostnames, addresses, hardware, and services.

## Documentation

The full documentation is a Hugo site in [`docs/`](docs/content/docs/_index.md). Run `task docs:serve` to read it locally at
http://localhost:1313.

## Quick start

Building requires Linux, [Go](https://go.dev/) 1.27.5 or newer, and [Task](https://taskfile.dev/).

```bash
# Build artifacts/network-atlas
task build

# Run the dashboard on loopback HTTPS; it listens and scans while it runs
artifacts/network-atlas serve
```

Open <https://127.0.0.1:8000/>. Nothing is probed until you approve a network: open **Scans**, approve your network, choose **Run a sweep**, wait for it to finish, then choose **Run the inventory** (otherwise names and service banners wait until 06:00). Run `artifacts/network-atlas tls trust` to trust the local certificate authority; see [Getting started](docs/content/docs/getting-started.md).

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

`serve` and the daemon serve the dashboard, the [API](docs/content/docs/reference/api.md) (including edits, from this machine only) and `/network-data/latest.json`. See [Commands](docs/content/docs/reference/commands.md).

## Discovery and scope

| Tier | When | What it does |
| --- | --- | --- |
| Listen | all the time | Watches the neighbour table and mDNS announcements. Sends no probes. |
| Sweep | every 15 minutes | Host discovery and UPnP on approved networks. |
| Inventory | daily at 06:00 | Names, mDNS services, service banners, and this machine's hardware and sockets. |

Probes go only to private, directly connected IPv4 subnets that you approved. Every sweep (every 15 minutes by default) makes TCP connection attempts to ports 80 and 443 of every address in an approved subnet. Banners are read from ports 22, 80, 443, 8080 and 8443 of online hosts, one connection per port, once a day by default (an inventory can also be run on request), without verifying certificates. HTTPS banners need TLS 1.2 or later, so devices that offer only TLS 1.0 or 1.1 show no certificate details. There are no logins, vulnerability checks or Internet scans. Two things are not limited to approved subnets: avahi sends mDNS queries on every interface it uses, and each sweep asks this machine's DNS servers, wherever they are, for the names of the hosts found. See [Discovery and probes](docs/content/docs/reference/collection.md). Run discovery only on networks you are authorized to probe.

## Configuration

Settings are in `~/.config/network-atlas/config.yaml`; see [Configuration](docs/content/docs/reference/configuration.md).

```yaml
scan:
  sweep_interval: 15m     # 0 sweeps only on request
  inventory_at: "06:00"   # "" runs the inventory only on request
  approved_subnets: []    # nothing is probed until a subnet is listed
ai:
  enabled: false
```

There is no sign-in, so binding a LAN address lets every client on that network read everything.

## AI enrichment

Off by default. When on, it asks the signed-in `claude` or `copilot` CLI to suggest what unidentified devices are, without tools or an API key of its own. It sends vendor, names, service names and banners to that provider, never full MAC addresses, raw captures, your username, notes or tags. Names that devices choose can contain people's names. Suggestions change nothing until you accept them. See [AI enrichment](docs/content/docs/reference/ai-enrichment.md).

## Data

Everything is kept in `atlas.db` in the data directory (`network-data/`). Raw captures that Network Atlas made are deleted after 7 days, sightings after 90 days; changes are kept. The data holds MAC and IP addresses and hostnames, so keep it local. `latest.json` is exported in snapshot schema `1.0.0`. See [Data layout](docs/content/docs/reference/data-layout.md).

## Collection requirements

The executable does not require Go at runtime. It uses `ip`, `ss`, `nmcli`, `networkctl`, `lsusb`, `lspci`, `bluetoothctl`, `nmap`, `avahi-browse` and `avahi-resolve-address` when available. A missing tool does not discard other evidence.

## Development and CI entry points

The repository contains one Go module, the application in `projects/network-atlas`. It builds on the shared `udit.ca/base-cli` module for the command scaffolding and self-update. The application has no Python runtime or PyInstaller dependency.

```bash
task test     # gofmt, go vet, race tests, and 85% statement-coverage gate
task build    # native CGO-disabled build into artifacts/
task dev      # test, build, install to ~/bin and restart the service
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
