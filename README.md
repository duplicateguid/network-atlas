[![CI](https://github.com/duplicateguid/network-atlas/actions/workflows/ci.yaml/badge.svg)](https://github.com/duplicateguid/network-atlas/actions/workflows/ci.yaml)

# network-atlas

The local network, at a glance.

Network Atlas collects a point-in-time inventory of the current Linux machine, its private local network, attached USB and PCI hardware, advertised network services, and selected listening sockets. A single HTML page loads the resulting JSON and presents every observation in an interactive graph.

Collection is manual. There is no scheduler, polling loop, backend API, or embedded fallback snapshot.

![Network Atlas overview with fictional demonstration data](docs/images/network-atlas-overview.png)

The screenshots in this README use entirely fictional hostnames, addresses, hardware, and services.

## Quick start

Requirements for building are Linux, [`uv`](https://docs.astral.sh/uv/), and [Task](https://taskfile.dev/). The collector also uses the system tools listed below.

```bash
# Build artifacts/network-atlas
task build

# Collect raw evidence, generate a snapshot, and publish latest.json
artifacts/network-atlas collect

# Serve the page on loopback HTTP
task serve
```

Open <http://127.0.0.1:8000/network-map.html>. After another collection, click **Reload snapshot** to fetch the new data without restarting the server or editing the HTML.

`task snapshot` is a shortcut that builds the executable and collects a fresh snapshot. Use a different serving port with `task serve PORT=8080`. The server runs in the foreground; stop it from another terminal with `task stop`, or use Ctrl+C in the serving terminal.

```bash
task status   # Report the URL and process ID
task restart # Stop the managed server and start a replacement
task stop    # Stop the managed server
```

## Commands

The executable provides eight commands:

```bash
artifacts/network-atlas collect [--output-root network-data]
artifacts/network-atlas generate [RUN] [--output-root network-data] [--publish]
artifacts/network-atlas validate SNAPSHOT
artifacts/network-atlas schema
artifacts/network-atlas serve [--root .] [--bind 127.0.0.1] [--port 8000]
artifacts/network-atlas restart [--root .] [--bind 127.0.0.1] [--port 8000]
artifacts/network-atlas stop [--root .]
artifacts/network-atlas status [--root .]
```

- `collect` creates a timestamped raw run, generates its `snapshot.json`, and atomically publishes `network-data/latest.json`.
- `generate` converts an existing raw run into JSON. With no `RUN`, it selects the newest complete run under `--output-root`.
- `generate --publish` also replaces `latest.json`, which is useful when regenerating an older collection.
- `validate` checks the snapshot version, required fields, node categories, statuses, unique IDs, facts, services, and evidence.
- `schema` prints the packaged JSON Schema.
- `serve` serves the packaged UI and `network-data/latest.json` over HTTP, defaulting to loopback only. No repository files or raw captures are exposed. Its PID record is `network-data/server.pid` under `--root`. Repeating `serve` reports the existing instance instead of starting another.
- `restart` stops the managed instance, if any, and starts a replacement.
- `stop` stops only a process whose executable and command line match the PID record; unrelated processes are refused.
- `status` reports the managed server's URL and process ID.

For example, to regenerate and publish an existing collection:

```bash
artifacts/network-atlas generate network-data/20261121-160233 --publish
```

A run without `collection-complete.txt` is rejected. Generation and validation happen before publication, and a failed generation does not replace a valid `latest.json`.

## Viewing the atlas

The packaged `network-map.html` fetches `network-data/latest.json` with browser caching disabled. Its source is stored under `projects/network-atlas/src/network_atlas/resources/` and embedded in the executable, so no separate HTML file is required at runtime. The page supports:

- all observed nodes in one graph, with additional rings as the inventory grows;
- category cards that filter the graph;
- text search across names, addresses, services, facts, and evidence;
- device selection with details beside the graph on wide screens;
- manual snapshot reload;
- collection-time, snapshot-ID, and partial-collection status displays.

Serve the page over HTTP rather than opening it with `file://`. Missing JSON, malformed JSON, unsupported schema major versions, and incomplete snapshots produce visible error messages. If a reload fails after a successful load, the last valid graph remains visible.

![Filtered network graph and fictional device details](docs/images/network-atlas-device-details.png)

## Data layout

Both `network-data/` and `artifacts/` are intentionally excluded from Git.

```text
network-data/
├── YYYYMMDD-HHMMSS/
│   ├── metadata.txt
│   ├── ip-addresses.txt
│   ├── ... other raw command captures ...
│   ├── collection-complete.txt
│   └── snapshot.json
└── latest.json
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
| `nmcli-status.txt`, `nmcli-device-details.txt` | NetworkManager state, DNS, and device details |
| `networkctl-status.txt` | systemd-networkd state |
| `local-sockets.txt` | Listening TCP and UDP sockets from `ss -tulpen` |
| `usb-devices.txt`, `usb-tree.txt` | USB inventory and topology |
| `pci-devices.txt` | PCI inventory |
| `bluetooth-*.txt` | Controller, paired-device, and connected-device captures |
| `nmap-<subnet>.txt` | Host discovery for each eligible subnet |
| `mdns-services.txt` | mDNS/DNS-SD advertisements |
| `mdns-address-names.txt` | mDNS name resolution for IPv4 neighbors |
| `collection-complete.txt` | Written last to mark a finished collection |

### Snapshot schema

Snapshots use schema version `1.0.0`. The canonical JSON Schema is stored at `projects/network-atlas/src/network_atlas/resources/network-snapshot.schema.json` and is also embedded in the executable.

Top-level fields are:

- `schemaVersion`, `snapshotId`, `collectedAt`, and `generatedAt`;
- `host` metadata;
- `status`, either `complete` or `partial`;
- `collectors` and `warnings`, which preserve command health;
- `nodes`, containing network, USB, internal-hardware, and local-service observations.

Every node has a stable ID within the snapshot, display fields, status, facts, structured services, addresses, and evidence references back to raw files. Unknown roles remain unknown rather than being inferred from incomplete evidence.

## Collection requirements and scope

The Python executable does not require a separate Python installation, but collection uses these Linux commands when available:

| Tool | Used for |
| --- | --- |
| `ip` (iproute2), `ss` | Interfaces, routes, neighbors, sockets |
| `nmcli`, `networkctl` | NetworkManager and systemd-networkd status |
| `lsusb`, `lspci` | USB and PCI devices |
| `bluetoothctl` | Bluetooth controller and device state |
| `nmap` | Host discovery and the local MAC-prefix database |
| `avahi-browse`, `avahi-resolve-address` | mDNS services and names |

A missing or failed tool does not discard other evidence. Its status is recorded, the snapshot is marked `partial`, and the page displays a warning. Collector subprocesses have timeouts; Bluetooth commands and mDNS discovery therefore may add a short delay on machines where those services do not respond.

Active discovery is restricted to private, directly connected IPv4 subnets in `10.0.0.0/8`, `172.16.0.0/12`, and `192.168.0.0/16`, as reported by `ip -4 route show proto kernel scope link`. Other connected subnets are skipped and noted. Discovery uses `nmap -sn` host probes with limited retries and host timeouts—not port enumeration, vulnerability checks, logins, or Internet scans.

Raw snapshots can contain hostnames, IP and MAC addresses, usernames, service names, and hardware details. Keep them local and review them before sharing. Run discovery only on networks you are authorized to probe.

## Development and CI entry points

The `uv` project is under `projects/network-atlas/`. It uses only the Python standard library at runtime. PyInstaller builds the one-file executable from the tracked `network-atlas.spec`; pytest and Ruff provide tests and lint checks.

```bash
task test     # Ruff + pytest
task build    # clean PyInstaller build into artifacts/
task          # build, then test
task serve    # start or report the managed server
task restart  # restart the managed server
task status   # show server status
task stop     # stop the managed server
task clean    # remove artifacts/
```

For direct development commands:

```bash
uv sync --directory projects/network-atlas
uv run --directory projects/network-atlas ruff check src tests
uv run --directory projects/network-atlas pytest
```

`task test` and `task build` are the reproducible CI/CD entry points. Tests enforce at least 85% branch-aware coverage of `network_atlas`; the terminal report lists uncovered lines and `coverage.xml` is generated under `projects/network-atlas/`. Build the executable on the target platform.

Every pull request must use [Conventional Commits](https://www.conventionalcommits.org/) for its commit messages (for example, `feat: add USB device details`) and strictly increase the version in `projects/network-atlas/pyproject.toml`. CI runs Ruff, tests with coverage, the version check, a PyInstaller build, and executable smoke checks.

After a successful push to `main`, CI creates GitHub Release `v<version>` at that commit and attaches the tested Linux executable as `network-atlas`. Releases are never overwritten: a repeated or older version fails the release job, so each pull request must bump the version even for CI-only changes.
