import getpass
import ipaddress
import platform
import shlex
import shutil
import subprocess
from datetime import datetime
from pathlib import Path

CAPTURES = [
    ("ip-addresses", ["ip", "-details", "address", "show"], 30),
    ("ip-links", ["ip", "-details", "-s", "link", "show"], 30),
    ("ipv4-routes", ["ip", "-4", "route", "show"], 30),
    ("ipv6-routes", ["ip", "-6", "route", "show"], 30),
    (
        "ipv4-connected-routes",
        ["ip", "-4", "route", "show", "proto", "kernel", "scope", "link"],
        30,
    ),
    ("ip-neighbors-before", ["ip", "neigh", "show"], 30),
    ("nmcli-status", ["nmcli", "-f", "DEVICE,TYPE,STATE,CONNECTION", "device", "status"], 30),
    ("nmcli-device-details", ["nmcli", "device", "show"], 30),
    ("networkctl-status", ["networkctl", "status", "--no-pager"], 30),
    ("local-sockets", ["ss", "-tulpen"], 30),
    ("usb-devices", ["lsusb"], 30),
    ("usb-tree", ["lsusb", "-t"], 30),
    ("pci-devices", ["lspci", "-nn"], 30),
    ("bluetooth-controller", ["bluetoothctl", "show"], 5),
    ("bluetooth-paired", ["bluetoothctl", "devices", "Paired"], 5),
    ("bluetooth-connected", ["bluetoothctl", "devices", "Connected"], 5),
]


def now() -> str:
    return datetime.now().astimezone().isoformat()


def private_network(value: str) -> bool:
    try:
        network = ipaddress.ip_network(value, strict=False)
    except ValueError:
        return False
    return network.version == 4 and any(
        network.subnet_of(private)
        for private in [
            ipaddress.ip_network("10.0.0.0/8"),
            ipaddress.ip_network("172.16.0.0/12"),
            ipaddress.ip_network("192.168.0.0/16"),
        ]
    )


def write_capture(path: Path, command: list[str], output: str, status: int, started: str) -> None:
    path.write_text(
        f"Command: {shlex.join(command)}\nStarted: {started}\n\n{output}\n"
        f"Exit status: {status}\nFinished: {now()}\n",
        encoding="utf-8",
    )


def run_capture(destination: Path, name: str, command: list[str], timeout: int = 30) -> int:
    output_path = destination / f"{name}.txt"
    started = now()
    executable = shutil.which(command[0])
    if executable is None:
        output_path.write_text(f"Unavailable command: {command[0]}\n", encoding="utf-8")
        print(f"Skipped {name}: {command[0]} is unavailable")
        return 127
    actual = [executable, *command[1:]]
    try:
        result = subprocess.run(
            actual, capture_output=True, text=True, timeout=timeout, check=False
        )
        output = result.stdout + result.stderr
        status = result.returncode
    except subprocess.TimeoutExpired as error:
        stdout = error.stdout.decode() if isinstance(error.stdout, bytes) else error.stdout or ""
        stderr = error.stderr.decode() if isinstance(error.stderr, bytes) else error.stderr or ""
        output = stdout + stderr + f"\nTimed out after {timeout} seconds\n"
        status = 124
    write_capture(output_path, command, output, status, started)
    print(f"Saved {output_path.name} (exit {status})")
    return status


def collect(output_root: Path) -> Path:
    snapshot_id = datetime.now().astimezone().strftime("%Y%m%d-%H%M%S")
    destination = output_root / snapshot_id
    suffix = 1
    while destination.exists():
        destination = output_root / f"{snapshot_id}-{suffix}"
        suffix += 1
    destination.mkdir(parents=True)
    output_root = destination.parent
    print(f"Network discovery output: {destination}")
    print("Only private, directly connected IPv4 subnets receive host-discovery probes.")
    kernel = f"{platform.system()} {platform.release()} {platform.machine()}"
    (destination / "metadata.txt").write_text(
        f"Collected: {now()}\nHostname: {platform.node()}\nKernel: {kernel}\n"
        f"User: {getpass.getuser()}\nWorking directory: {Path.cwd()}\n",
        encoding="utf-8",
    )
    for name, command, timeout in CAPTURES:
        run_capture(destination, name, command, timeout)

    route_text = (destination / "ipv4-connected-routes.txt").read_text(encoding="utf-8")
    subnets = sorted(
        {line.split()[0] for line in route_text.splitlines() if line and line[0].isdigit()}
    )
    if not subnets:
        (destination / "nmap-discovery.txt").write_text(
            "No directly connected IPv4 subnets found.\n", encoding="utf-8"
        )
    for subnet in subnets:
        safe_name = subnet.replace("/", "_")
        if private_network(subnet):
            run_capture(
                destination,
                f"nmap-{safe_name}",
                [
                    "nmap",
                    "-sn",
                    "-R",
                    "--max-retries",
                    "1",
                    "--host-timeout",
                    "10s",
                    subnet,
                ],
                180,
            )
        else:
            (destination / f"nmap-{safe_name}.txt").write_text(
                f"Skipped non-private directly connected subnet: {subnet}\n", encoding="utf-8"
            )

    run_capture(destination, "ip-neighbors-after", ["ip", "neigh", "show"])
    run_capture(destination, "mdns-services", ["avahi-browse", "-art"], 15)
    resolve_output = destination / "mdns-address-names.txt"
    if shutil.which("avahi-resolve-address") is None:
        resolve_output.write_text("Unavailable command: avahi-resolve-address\n", encoding="utf-8")
    else:
        neighbors = (destination / "ip-neighbors-after.txt").read_text(encoding="utf-8")
        addresses = set()
        for line in neighbors.splitlines():
            try:
                address = ipaddress.ip_address(line.split()[0])
            except (IndexError, ValueError):
                continue
            if address.version == 4:
                addresses.add(str(address))
        chunks = []
        for address in sorted(addresses):
            try:
                result = subprocess.run(
                    [shutil.which("avahi-resolve-address") or "avahi-resolve-address", address],
                    capture_output=True,
                    text=True,
                    timeout=2,
                    check=False,
                )
                output = result.stdout + result.stderr
                status = result.returncode
            except subprocess.TimeoutExpired:
                output = "Timed out after 2 seconds\n"
                status = 124
            chunks.append(f"Address: {address}\n{output}Exit status: {status}\n")
        resolve_output.write_text("\n".join(chunks), encoding="utf-8")
        print(f"Saved {resolve_output.name} ({len(addresses)} addresses)")

    files = list(destination.iterdir())
    (destination / "collection-complete.txt").write_text(
        f"Collection finished: {now()}\nFiles: {len(files)}\n", encoding="utf-8"
    )
    return destination
