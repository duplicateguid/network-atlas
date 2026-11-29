import json
import os
import re
from collections import defaultdict
from datetime import datetime
from pathlib import Path
from typing import Any

from .schema import SCHEMA_VERSION, SchemaError, validate_snapshot

CORE_FILES = [
    "metadata.txt",
    "ip-addresses.txt",
    "ipv4-routes.txt",
    "ip-neighbors-after.txt",
    "local-sockets.txt",
    "usb-devices.txt",
    "pci-devices.txt",
]
SERVICE_NAMES = {
    "_googlecast._tcp": "Google Cast",
    "_googlezone._tcp": "Google Zone",
    "_googcrossdevice._tcp": "Google cross-device",
    "_meshcop._udp": "Thread mesh",
    "_trel._udp": "Thread relay",
    "_matter._tcp": "Matter",
    "_eero._tcp": "eero",
    "_eerogw._tcp": "eero gateway",
    "_eero-ebid._tcp": "eero ebid",
    "_hap._tcp": "HomeKit accessory",
    "_airplay._tcp": "AirPlay",
    "_raop._tcp": "AirPlay audio",
    "_kdeconnect._udp": "KDE Connect",
    "_smb._tcp": "Samba",
    "_device-info._tcp": "Device Info",
}
SOCKET_SERVICES = {
    22: ("ssh", "SSH", "Remote shell"),
    137: ("samba", "Samba", "SMB file sharing"),
    138: ("samba", "Samba", "SMB file sharing"),
    139: ("samba", "Samba", "SMB file sharing"),
    445: ("samba", "Samba", "SMB file sharing"),
    631: ("cups", "CUPS", "Local printing service"),
    1716: ("kde-connect", "KDE Connect", "Device pairing"),
    3389: ("xrdp", "xrdp", "Remote desktop"),
    5353: ("avahi", "Avahi / mDNS", "Local service discovery"),
    6566: ("sane", "SANE", "Network scanner service"),
    7359: ("jellyfin", "Jellyfin", "Media server"),
    8096: ("jellyfin", "Jellyfin", "Media server"),
    20241: ("cloudflared", "cloudflared", "Local tunnel process"),
}
PROCESS_SERVICES = {
    "arc": ("arcanum", "Arcanum", "Local application service"),
    "kimi-code": ("kimi-code", "Kimi Code", "Local application listeners"),
}


def read(run: Path, name: str) -> str:
    path = run / name
    return path.read_text(encoding="utf-8", errors="replace") if path.exists() else ""


def now() -> str:
    return datetime.now().astimezone().isoformat()


def evidence(collector: str, source_file: str) -> dict[str, str]:
    return {"collector": collector, "sourceFile": source_file}


def advertised_service(
    name: str, label: str, port: int | None, protocol: str, source: str
) -> dict[str, Any]:
    return {
        "name": name,
        "label": label,
        "protocol": protocol,
        "port": port,
        "scope": "unknown",
        "source": source,
    }


def base_node(
    identifier: str,
    category: str,
    kind: str,
    title: str,
    subtitle: str,
    status: str,
    status_label: str,
    address: str,
    description: str,
    facts: dict[str, str],
    sources: list[dict[str, str]],
) -> dict[str, Any]:
    graph_label = title if len(title) <= 20 else title[:19].rstrip() + "…"
    return {
        "id": identifier,
        "category": category,
        "kind": kind,
        "title": title,
        "subtitle": subtitle,
        "status": status,
        "statusLabel": status_label,
        "address": address,
        "graphLabel": graph_label,
        "description": description,
        "facts": facts,
        "services": [],
        "addresses": {"ipv4": [], "ipv6": [], "mac": []},
        "evidence": sources,
    }


def parse_metadata(text: str) -> dict[str, str]:
    result = {}
    for line in text.splitlines():
        if ":" in line:
            key, value = line.split(":", 1)
            result[key.strip()] = value.strip()
    return result


def parse_interfaces(text: str) -> dict[str, dict[str, Any]]:
    interfaces: dict[str, dict[str, Any]] = {}
    current = None
    for line in text.splitlines():
        match = re.match(r"^\d+:\s+([^:@]+)", line)
        if match:
            current = match.group(1)
            interfaces[current] = {"ipv4": [], "ipv6": [], "mac": ""}
            continue
        if current is None:
            continue
        mac = re.search(r"link/ether\s+([0-9a-f:]{17})", line)
        inet = re.search(r"^\s*inet\s+(\S+)", line)
        inet6 = re.search(r"^\s*inet6\s+(\S+)", line)
        if mac:
            interfaces[current]["mac"] = mac.group(1)
        if inet:
            interfaces[current]["ipv4"].append(inet.group(1))
        if inet6:
            interfaces[current]["ipv6"].append(inet6.group(1))
    return interfaces


def parse_nmap(text: str) -> dict[str, dict[str, Any]]:
    hosts = {}
    current = None
    for line in text.splitlines():
        report = re.match(r"Nmap scan report for (.+)", line)
        if report:
            addresses = re.findall(r"(?:\d{1,3}\.){3}\d{1,3}", report.group(1))
            if addresses:
                current = addresses[-1]
                hosts[current] = {
                    "hostname": ""
                    if report.group(1) == current
                    else report.group(1).split(f" ({current})")[0],
                    "latency": "",
                }
            continue
        latency = re.search(r"Host is up \(([0-9.]+)s latency\)", line)
        if current and latency:
            hosts[current]["latency"] = f"{float(latency.group(1)) * 1000:g} ms"
    return hosts


def parse_neighbors(text: str) -> dict[str, list[dict[str, str]]]:
    neighbors = defaultdict(list)
    for line in text.splitlines():
        parts = line.split()
        if not parts or not re.match(r"^[0-9a-fA-F:.]+$", parts[0]):
            continue
        entry = {"address": parts[0], "mac": "", "state": parts[-1] if parts else "UNKNOWN"}
        if "lladdr" in parts:
            index = parts.index("lladdr")
            if index + 1 < len(parts):
                entry["mac"] = parts[index + 1].lower()
        neighbors[entry["mac"] or entry["address"]].append(entry)
    return neighbors


def parse_mdns(text: str) -> list[dict[str, Any]]:
    records = []
    current = None
    for line in text.splitlines():
        start = re.match(r"^=\s+\S+\s+IPv([46])\s+(.+?)\s+(\S+)\s+local\s*$", line)
        if start:
            current = {
                "family": start.group(1),
                "name": start.group(2).strip(),
                "type": start.group(3),
                "hostname": "",
                "address": "",
                "port": None,
                "txt": "",
            }
            records.append(current)
            continue
        if current is None:
            continue
        value = re.search(r"hostname = \[(.*)\]", line)
        if value:
            current["hostname"] = value.group(1)
        value = re.search(r"address = \[(.*)\]", line)
        if value:
            current["address"] = value.group(1)
        value = re.search(r"port = \[(\d+)\]", line)
        if value:
            current["port"] = int(value.group(1))
        value = re.search(r"txt = \[(.*)\]", line)
        if value:
            current["txt"] = value.group(1)
    return records


def txt_value(record: dict[str, Any], key: str) -> str:
    match = re.search(rf'(?:^|"|\s){re.escape(key)}=([^"\]]+)', record["txt"])
    return match.group(1).strip() if match else ""


def resolved_names(text: str) -> dict[str, str]:
    result = {}
    for line in text.splitlines():
        match = re.match(r"^((?:\d{1,3}\.){3}\d{1,3})\s+(\S+)", line)
        if match:
            result[match.group(1)] = match.group(2)
    return result


def mac_vendor(mac: str) -> str:
    if not mac:
        return ""
    prefix = mac.replace(":", "").upper()[:6]
    database = Path("/usr/share/nmap/nmap-mac-prefixes")
    if database.exists():
        for line in database.read_text(encoding="utf-8", errors="ignore").splitlines():
            if line.startswith(prefix + " "):
                return line[len(prefix) + 1 :].strip()
    return "Locally administered address" if int(prefix[:2], 16) & 2 else ""


def records_for(records: list[dict[str, Any]], address: str) -> list[dict[str, Any]]:
    return [record for record in records if record["address"] == address]


def network_model(records: list[dict[str, Any]]) -> tuple[str, str]:
    for record in records:
        model = txt_value(record, "md") or txt_value(record, "model") or txt_value(record, "mn")
        friendly = txt_value(record, "fn")
        if model or friendly:
            return friendly, model
    return "", ""


def network_nodes(
    run: Path, primary_ip: str, hostname: str
) -> tuple[list[dict[str, Any]], dict[str, Any]]:
    nmap = {}
    for path in run.glob("nmap-*.txt"):
        nmap.update(parse_nmap(path.read_text(encoding="utf-8", errors="replace")))
    neighbors = parse_neighbors(read(run, "ip-neighbors-after.txt"))
    mdns = parse_mdns(read(run, "mdns-services.txt"))
    names = resolved_names(read(run, "mdns-address-names.txt"))
    ipv4_neighbors = {
        entry["address"]: entry
        for entries in neighbors.values()
        for entry in entries
        if entry["address"].count(".") == 3
    }
    mdns_addresses = {record["address"] for record in mdns if record["address"].count(".") == 3}
    addresses = sorted(
        set(nmap) | set(ipv4_neighbors) | mdns_addresses,
        key=lambda value: tuple(int(part) for part in value.split(".")),
    )
    interfaces = parse_interfaces(read(run, "ip-addresses.txt"))
    interface_name = next(
        (
            name
            for name, data in interfaces.items()
            if any(ip.split("/")[0] == primary_ip for ip in data["ipv4"])
        ),
        "",
    )
    interface = interfaces.get(interface_name, {"ipv4": [], "ipv6": [], "mac": ""})
    host_facts = {"Source": "metadata · ip · NetworkManager"}
    if primary_ip:
        host_facts["IPv4"] = next(
            (ip for ip in interface["ipv4"] if ip.startswith(primary_ip)), primary_ip
        )
    if interface_name:
        host_facts["Interface"] = interface_name
    if interface["mac"]:
        host_facts["MAC"] = interface["mac"]
        vendor = mac_vendor(interface["mac"])
        if vendor:
            host_facts["MAC vendor"] = vendor
    routes = read(run, "ipv4-routes.txt")
    default = re.search(r"^default via (\S+) dev (\S+).*", routes, re.MULTILINE)
    if default:
        host_facts["Gateway"] = default.group(1)
    dns = sorted(
        set(re.findall(r"IP4\.DNS\[\d+\]:\s*(\S+)", read(run, "nmcli-device-details.txt")))
    )
    if dns:
        host_facts["DNS"] = " · ".join(dns)
    host = base_node(
        "host",
        "network",
        "host",
        hostname,
        "This machine",
        "online",
        "This host",
        primary_ip or "Local host",
        (
            "The observation point for this snapshot. "
            f"{parse_metadata(read(run, 'metadata.txt')).get('Kernel', '')}"
        ).strip(),
        host_facts,
        [evidence("metadata", "metadata.txt"), evidence("ip", "ip-addresses.txt")],
    )
    host["addresses"] = {
        "ipv4": [ip.split("/")[0] for ip in interface["ipv4"]],
        "ipv6": [ip.split("/")[0] for ip in interface["ipv6"]],
        "mac": [interface["mac"]] if interface["mac"] else [],
    }
    host_records = [
        record
        for record in mdns
        if record["hostname"].removesuffix(".local").lower() == hostname.lower()
    ]
    host["services"] = mdns_services(host_records)
    result = [host]

    for address in addresses:
        if address == host["address"] or address == primary_ip:
            continue
        neighbor = ipv4_neighbors.get(address, {})
        mac = neighbor.get("mac", "")
        records = records_for(mdns, address)
        friendly, model = network_model(records)
        mdns_hostname = next((record["hostname"] for record in records if record["hostname"]), "")
        resolved = names.get(address, "")
        hostname_value = mdns_hostname or resolved or nmap.get(address, {}).get("hostname", "")
        simple_hostname = hostname_value.removesuffix(".local")
        title = friendly or simple_hostname or address
        if any("LG webOS TV" in record["name"] for record in records):
            title = next(record["name"] for record in records if "LG webOS TV" in record["name"])
        is_eero = "eero" in title.lower() or mac_vendor(mac) == "eero"
        if address == host_facts.get("Gateway") and not title.startswith("eero"):
            title = f"Gateway {address}"
        if model == "Google Nest Hub":
            kind = "display"
        elif model == "Google Nest Mini":
            kind = "speaker"
        elif any(value in (title + model).lower() for value in ["webos", "oled", " tv"]):
            kind = "tv"
        elif is_eero or address == host_facts.get("Gateway"):
            kind = "router"
        elif "canon" in (title + mac_vendor(mac)).lower():
            kind = "peripheral"
        else:
            kind = "unknown"
        vendor = mac_vendor(mac)
        subtitle = (
            model
            or (
                "Default gateway · eero" if address == host_facts.get("Gateway") and is_eero else ""
            )
            or vendor
            or "Unidentified network device"
        )
        if address in nmap:
            status, status_label = "online", "Responding"
        elif records or neighbor.get("state") == "REACHABLE":
            status, status_label = "advertised", "Advertised"
        else:
            status, status_label = "cached", "Cache only"
        facts = {
            "IPv4": address,
            "Source": " · ".join(
                filter(
                    None,
                    [
                        "Nmap" if address in nmap else "",
                        "neighbor" if neighbor else "",
                        "mDNS" if records else "",
                    ],
                )
            )
            or "neighbor",
        }
        if hostname_value:
            facts["Hostname"] = hostname_value
        if mac:
            facts["MAC"] = mac
        if vendor:
            facts["MAC vendor"] = vendor
        if model:
            facts["Model"] = model
        if nmap.get(address, {}).get("latency"):
            facts["Host latency"] = nmap[address]["latency"]
        if neighbor.get("state") and address not in nmap:
            facts["Neighbor state"] = neighbor["state"]
        sources = []
        if address in nmap:
            sources.append(
                evidence(
                    "nmap",
                    next(
                        path.name
                        for path in run.glob("nmap-*.txt")
                        if address in parse_nmap(path.read_text(encoding="utf-8", errors="replace"))
                    ),
                )
            )
        if neighbor:
            sources.append(evidence("ip", "ip-neighbors-after.txt"))
        if records:
            sources.append(evidence("mdns", "mdns-services.txt"))
        description = (
            f"{title} observed on the local network. Discovery status: {status_label.lower()}."
        )
        node = base_node(
            f"net-{address.replace('.', '-')}",
            "network",
            kind,
            title,
            subtitle,
            status,
            status_label,
            address,
            description,
            facts,
            sources or [evidence("ip", "ip-neighbors-after.txt")],
        )
        ipv6 = [
            entry["address"]
            for entries in neighbors.values()
            for entry in entries
            if mac and entry["mac"] == mac and ":" in entry["address"]
        ]
        ipv6.extend(record["address"] for record in records if ":" in record["address"])
        node["addresses"] = {
            "ipv4": [address],
            "ipv6": sorted(set(ipv6)),
            "mac": [mac] if mac else [],
        }
        node["services"] = mdns_services(records)
        if friendly:
            node["graphLabel"] = friendly if len(friendly) <= 20 else friendly[:19].rstrip() + "…"
        result.append(node)
    return result, host


def mdns_services(records: list[dict[str, Any]]) -> list[dict[str, Any]]:
    services = {}
    for record in records:
        protocol = "udp" if record["type"].endswith("._udp") else "tcp"
        name = record["type"]
        label = SERVICE_NAMES.get(name, record["name"])
        if record["port"] is not None:
            label = f"{label} · {protocol.upper()} {record['port']}"
        key = (name, record["port"], protocol)
        services[key] = advertised_service(name, label, record["port"], protocol, "mdns")
    return list(services.values())


def usb_nodes(run: Path) -> list[dict[str, Any]]:
    result = []
    for line in read(run, "usb-devices.txt").splitlines():
        match = re.match(r"Bus (\d+) Device (\d+): ID ([0-9a-fA-F]{4}:[0-9a-fA-F]{4}) (.+)", line)
        if not match or "root hub" in match.group(4).lower():
            continue
        bus, device, usb_id, name = match.groups()
        lowered = name.lower()
        kind = (
            "camera"
            if any(value in lowered for value in ["c920", "webcam"])
            else "keyboard"
            if "keychron" in lowered
            else "audio"
            if any(value in lowered for value in ["arctis", "audio", "headset"])
            else "usb"
        )
        node = base_node(
            f"usb-{bus}-{device}",
            "usb",
            kind,
            name,
            f"USB device · {usb_id}",
            "connected",
            "Connected",
            f"Bus {bus} · Dev {device}",
            f"{name} reported by lsusb.",
            {"USB ID": usb_id, "Location": f"Bus {bus} · device {device}", "Source": "lsusb"},
            [evidence("usb", "usb-devices.txt")],
        )
        result.append(node)
    return result


def pci_nodes(run: Path) -> list[dict[str, Any]]:
    result = []
    relevant = [
        "ethernet controller",
        "non-volatile memory",
        "vga compatible",
        "audio device",
        "usb controller",
        "sata controller",
    ]
    for line in read(run, "pci-devices.txt").splitlines():
        match = re.match(r"^([0-9a-fA-F:.]+)\s+([^:]+):\s+(.+)", line)
        if not match or not any(value in match.group(2).lower() for value in relevant):
            continue
        location, device_class, name = match.groups()
        kind = "audio" if "audio" in device_class.lower() else "chip"
        node = base_node(
            f"pci-{location.replace(':', '-').replace('.', '-')}",
            "internal",
            kind,
            name,
            device_class.strip(),
            "connected",
            "Present",
            f"PCI {location}",
            f"{name} reported by lspci.",
            {"Function": location, "Class": device_class.strip(), "Source": "lspci"},
            [evidence("pci", "pci-devices.txt")],
        )
        result.append(node)
    return result


def socket_nodes(run: Path) -> list[dict[str, Any]]:
    groups: dict[str, dict[str, Any]] = {}
    for line in read(run, "local-sockets.txt").splitlines():
        parts = line.split()
        if len(parts) < 5 or parts[0] not in {"tcp", "udp"}:
            continue
        protocol, local = parts[0], parts[4]
        port_match = re.search(r":(\d+)$", local)
        if not port_match:
            continue
        port = int(port_match.group(1))
        process = re.search(r'users:\(\("([^"]+)"', line)
        process_name = process.group(1) if process else ""
        definition = SOCKET_SERVICES.get(port) or PROCESS_SERVICES.get(process_name)
        if definition is None:
            continue
        identifier, title, subtitle = definition
        group = groups.setdefault(
            identifier,
            {
                "title": title,
                "subtitle": subtitle,
                "sockets": [],
                "protocols": set(),
                "ports": set(),
                "processes": set(),
            },
        )
        group["sockets"].append(local)
        group["protocols"].add(protocol)
        group["ports"].add(port)
        if process_name:
            group["processes"].add(process_name)
    result = []
    for identifier, group in groups.items():
        loopback = all(socket.startswith(("127.", "[::1]", "::1:")) for socket in group["sockets"])
        scope = "Loopback only" if loopback else "Network-facing"
        protocols = sorted(group["protocols"])
        ports = sorted(group["ports"])
        address = f"{' / '.join(protocols).upper()} {' / '.join(str(port) for port in ports)}"
        facts = {
            "Sockets": " · ".join(sorted(set(group["sockets"]))),
            "Exposure": scope,
            "Source": "ss",
        }
        if group["processes"]:
            facts["Processes"] = " · ".join(sorted(group["processes"]))
        node = base_node(
            f"svc-{identifier}",
            "service",
            "service",
            group["title"],
            f"{group['subtitle']} · {scope.lower()}",
            "listening",
            scope,
            address,
            f"{group['title']} listening sockets reported by ss.",
            facts,
            [evidence("sockets", "local-sockets.txt")],
        )
        result.append(node)
    return result


def collector_state(path: Path) -> tuple[str, int | None]:
    if not path.exists():
        return "missing", None
    text = path.read_text(encoding="utf-8", errors="replace")
    if text.startswith("Unavailable command:"):
        return "unavailable", None
    match = re.search(r"Exit status: (\d+)", text)
    status = int(match.group(1)) if match else 0
    if status == 124:
        return "timeout", status
    return ("ok" if status == 0 else "failed"), status


def collectors(run: Path) -> tuple[list[dict[str, Any]], list[dict[str, str]]]:
    result = []
    warnings = []
    paths = sorted(run.glob("*.txt"))
    names = {path.name for path in paths}
    for required in CORE_FILES:
        if required not in names:
            paths.append(run / required)
    for path in sorted(paths, key=lambda item: item.name):
        if path.name in {"metadata.txt", "collection-complete.txt", "mdns-address-names.txt"}:
            continue
        state, exit_code = collector_state(path)
        item = {"name": path.stem, "sourceFile": path.name, "status": state, "exitCode": exit_code}
        result.append(item)
        if state != "ok":
            message = f"{path.name}: {state}"
            if exit_code is not None:
                message += f" (exit {exit_code})"
            warnings.append({"collector": path.stem, "message": message})
    return result, warnings


def generate_snapshot(run: Path) -> dict[str, Any]:
    if not (run / "collection-complete.txt").exists():
        raise SchemaError(f"Collection is incomplete: {run}")
    metadata = parse_metadata(read(run, "metadata.txt"))
    hostname = metadata.get("Hostname") or os.uname().nodename
    routes = read(run, "ipv4-routes.txt")
    primary = re.search(r"^default .* src ((?:\d{1,3}\.){3}\d{1,3})", routes, re.MULTILINE)
    primary_ip = primary.group(1) if primary else ""
    network, host = network_nodes(run, primary_ip, hostname)
    nodes = network + usb_nodes(run) + pci_nodes(run) + socket_nodes(run)
    host_services = next((len(node["services"]) for node in nodes if node["id"] == "host"), 0)
    if host_services:
        host["facts"]["Advertised services"] = str(host_services)
    collector_items, warnings = collectors(run)
    snapshot = {
        "schemaVersion": SCHEMA_VERSION,
        "snapshotId": run.name,
        "collectedAt": metadata.get("Collected", now()),
        "generatedAt": now(),
        "host": {"hostname": hostname, "kernel": metadata.get("Kernel", "")},
        "status": "partial" if warnings else "complete",
        "collectors": collector_items,
        "warnings": warnings,
        "nodes": nodes,
    }
    validate_snapshot(snapshot)
    return snapshot


def atomic_json(path: Path, value: dict[str, Any]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary = path.with_suffix(path.suffix + ".tmp")
    temporary.write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    os.replace(temporary, path)


def generate(run: Path, publish: bool = False) -> Path:
    snapshot = generate_snapshot(run)
    destination = run / "snapshot.json"
    atomic_json(destination, snapshot)
    if publish:
        atomic_json(run.parent / "latest.json", snapshot)
    return destination


def latest_run(output_root: Path) -> Path:
    runs = [
        path
        for path in output_root.iterdir()
        if path.is_dir() and (path / "collection-complete.txt").exists()
    ]
    if not runs:
        raise SchemaError(f"No complete collections found in {output_root}")
    return max(runs, key=lambda path: path.name)
