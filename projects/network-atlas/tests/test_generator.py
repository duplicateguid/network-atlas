from pathlib import Path

import pytest

from network_atlas.generator import generate, generate_snapshot, parse_mdns, parse_nmap
from network_atlas.schema import SchemaError


def write_run(tmp_path: Path) -> Path:
    run = tmp_path / "20260101-000000"
    run.mkdir()
    files = {
        "metadata.txt": (
            "Collected: 2026-01-01T00:00:00+00:00\nHostname: test-host\nKernel: Linux test x86_64\n"
        ),
        "collection-complete.txt": "Collection finished: now\n",
        "ip-addresses.txt": (
            "2: enp1s0: <UP>\n    link/ether aa:bb:cc:dd:ee:ff\n"
            "    inet 192.168.1.2/24 scope global enp1s0\n"
        ),
        "ipv4-routes.txt": "default via 192.168.1.1 dev enp1s0 src 192.168.1.2\n",
        "ip-neighbors-after.txt": ("192.168.1.1 dev enp1s0 lladdr ac:39:3d:c6:ad:d4 REACHABLE\n"),
        "nmap-192.168.1.0_24.txt": (
            "Nmap scan report for 192.168.1.1\nHost is up (0.0010s latency).\n"
        ),
        "mdns-services.txt": (
            "= enp1s0 IPv4 eero _eerogw._tcp local\n"
            "   hostname = [eero.local]\n   address = [192.168.1.1]\n"
            "   port = [80]\n   txt = []\n"
        ),
        "local-sockets.txt": ('tcp LISTEN 0 10 0.0.0.0:22 0.0.0.0:* users:(("sshd",pid=1,fd=1))\n'),
        "usb-devices.txt": ("Bus 001 Device 002: ID 046d:08e5 Logitech, Inc. C920 PRO HD Webcam\n"),
        "pci-devices.txt": ("04:00.0 Ethernet controller [0200]: Realtek RTL8111 [10ec:8168]\n"),
    }
    for name, content in files.items():
        (run / name).write_text(content)
    return run


def test_nmap_parser_extracts_address_and_latency():
    result = parse_nmap(
        "Nmap scan report for router.local (192.168.1.1)\nHost is up (0.0020s latency).\n"
    )
    assert result["192.168.1.1"]["hostname"] == "router.local"
    assert result["192.168.1.1"]["latency"] == "2 ms"


def test_mdns_parser_extracts_advertisement():
    records = parse_mdns(
        "= eth0 IPv4 Office display _googlecast._tcp local\n"
        " hostname = [hub.local]\n address = [192.168.1.4]\n"
        ' port = [8009]\n txt = ["fn=Office display"]\n'
    )
    assert records[0]["hostname"] == "hub.local"
    assert records[0]["port"] == 8009


def test_generate_correlates_all_categories(tmp_path):
    snapshot = generate_snapshot(write_run(tmp_path))
    categories = {node["category"] for node in snapshot["nodes"]}
    assert categories == {"network", "usb", "internal", "service"}
    gateway = next(node for node in snapshot["nodes"] if node["address"] == "192.168.1.1")
    assert gateway["status"] == "online"
    assert gateway["kind"] == "router"
    assert gateway["services"][0]["port"] == 80
    assert snapshot["host"]["hostname"] == "test-host"


def test_incomplete_collection_is_rejected(tmp_path):
    run = write_run(tmp_path)
    (run / "collection-complete.txt").unlink()
    with pytest.raises(SchemaError, match="incomplete"):
        generate_snapshot(run)


def test_failed_collector_marks_snapshot_partial(tmp_path):
    run = write_run(tmp_path)
    (run / "bluetooth-controller.txt").write_text("Exit status: 124\n")
    snapshot = generate_snapshot(run)
    assert snapshot["status"] == "partial"
    assert snapshot["warnings"][0]["collector"] == "bluetooth-controller"


def test_failed_generation_preserves_published_snapshot(tmp_path):
    run = write_run(tmp_path)
    latest = tmp_path / "latest.json"
    latest.write_text('{"valid": true}\n')
    (run / "collection-complete.txt").unlink()
    with pytest.raises(SchemaError, match="incomplete"):
        generate(run, publish=True)
    assert latest.read_text() == '{"valid": true}\n'
