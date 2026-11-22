# network-atlas

The local network, at a glance.

network-atlas has two parts:

- `collect-network-data.sh` snapshots the local host's network state into plain-text files.
- `network-map.html` is a standalone page that visualises the network. It currently uses hardcoded values and is intended to read from the collected data in `network-data/`.

## Collecting data

```bash
./collect-network-data.sh [output-root]
```

`output-root` defaults to `./network-data`. Each run writes to a new timestamped directory, `<output-root>/YYYYMMDD-HHMMSS/`, and never overwrites earlier runs.

### Requirements

Linux with `bash`, plus the tools below. A missing tool is not fatal: its output file records `Unavailable command: <name>` and the script continues.

| Tool | Used for |
| --- | --- |
| `ip` (iproute2), `ss` | Interfaces, addresses, routes, neighbours, sockets |
| `nmcli`, `networkctl` | NetworkManager and systemd-networkd status |
| `lsusb`, `lspci` | USB and PCI devices |
| `bluetoothctl` | Bluetooth controller and devices |
| `nmap` | Ping-sweep host discovery |
| `avahi-browse`, `avahi-resolve-address` | mDNS/DNS-SD services and name resolution |

### What it probes

Probing is active only on private, directly connected IPv4 subnets (`10/8`, `172.16/12`, `192.168/16`), taken from `ip -4 route show proto kernel scope link`. Other connected subnets are skipped and noted in their output file. Discovery uses `nmap -sn` (no port scan), with one retry and a 10s host timeout. Run it only on networks you are authorised to scan.

## Output format

Every run directory contains these files. Command captures start with a `Command:` and `Started:` header and end with `Exit status:` and `Finished:` lines.

| File | Source |
| --- | --- |
| `metadata.txt` | Collection time, hostname, kernel, user, working directory |
| `ip-addresses.txt` | `ip -details address show` |
| `ip-links.txt` | `ip -details -s link show` |
| `ipv4-routes.txt` / `ipv6-routes.txt` | `ip -4 route show` / `ip -6 route show` |
| `ipv4-connected-routes.txt` | Directly connected IPv4 subnets (drives the scan) |
| `ip-neighbors-before.txt` / `ip-neighbors-after.txt` | `ip neigh show` before and after the nmap sweep |
| `nmcli-status.txt` / `nmcli-device-details.txt` | NetworkManager device status and details |
| `networkctl-status.txt` | systemd-networkd status |
| `local-sockets.txt` | `ss -tulpen` listening and UDP sockets |
| `usb-devices.txt` / `usb-tree.txt` | `lsusb` / `lsusb -t` |
| `pci-devices.txt` | `lspci -nn` |
| `bluetooth-controller.txt` / `bluetooth-paired.txt` / `bluetooth-connected.txt` | `bluetoothctl` (5s timeout each) |
| `nmap-<subnet>.txt` | Ping sweep per subnet, with `/` replaced by `_` (e.g. `nmap-192.168.4.0_22.txt`) |
| `mdns-services.txt` | `avahi-browse -art` (15s timeout) |
| `mdns-address-names.txt` | `avahi-resolve-address` for each IPv4 neighbour |
| `collection-complete.txt` | Written last; its presence marks a finished run |

When reading a run, treat a directory without `collection-complete.txt` as incomplete.

## Viewing the map

Open `network-map.html` in a browser. It is currently static and does not yet load anything from `network-data/`; the planned design is for it to parse the latest complete run directory.
