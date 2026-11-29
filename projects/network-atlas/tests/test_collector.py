import subprocess
from types import SimpleNamespace
from unittest.mock import patch

from network_atlas import collector
from network_atlas.collector import collect, private_network, run_capture


def test_private_network_accepts_only_rfc1918_ipv4():
    assert private_network("192.168.4.0/22")
    assert private_network("10.20.30.0/24")
    assert private_network("172.16.0.0/16")
    assert not private_network("172.32.0.0/16")
    assert not private_network("8.8.8.0/24")
    assert not private_network("fdb3::/64")
    assert not private_network("not-a-network")


def test_run_capture_reports_unavailable_command(tmp_path, monkeypatch, capsys):
    monkeypatch.setattr(collector.shutil, "which", lambda _command: None)

    assert run_capture(tmp_path, "missing", ["missing", "argument"]) == 127
    assert (tmp_path / "missing.txt").read_text() == "Unavailable command: missing\n"
    assert "Skipped missing" in capsys.readouterr().out


def test_run_capture_saves_output_and_status(tmp_path, monkeypatch, capsys):
    monkeypatch.setattr(collector.shutil, "which", lambda command: f"/bin/{command}")
    monkeypatch.setattr(
        collector.subprocess,
        "run",
        lambda *_args, **_kwargs: SimpleNamespace(stdout="output", stderr="error", returncode=3),
    )

    assert run_capture(tmp_path, "capture", ["tool", "argument"]) == 3
    captured = (tmp_path / "capture.txt").read_text()
    assert "Command: tool argument" in captured
    assert "outputerror" in captured
    assert "Exit status: 3" in captured
    assert "Saved capture.txt (exit 3)" in capsys.readouterr().out


def test_run_capture_decodes_timeout_output(tmp_path, monkeypatch):
    monkeypatch.setattr(collector.shutil, "which", lambda command: f"/bin/{command}")

    def timeout(*_args, **_kwargs):
        raise subprocess.TimeoutExpired("tool", 2, output=b"partial", stderr="problem")

    monkeypatch.setattr(collector.subprocess, "run", timeout)

    assert run_capture(tmp_path, "timeout", ["tool"], timeout=2) == 124
    captured = (tmp_path / "timeout.txt").read_text()
    assert "partialproblem" in captured
    assert "Timed out after 2 seconds" in captured


def fixed_datetime(snapshot_id):
    datetime = patch("network_atlas.collector.datetime")
    mocked = datetime.start()
    mocked.now.return_value.astimezone.return_value.strftime.return_value = snapshot_id
    mocked.now.return_value.astimezone.return_value.isoformat.return_value = (
        "2026-01-01T00:00:00+00:00"
    )
    return datetime


def test_collect_without_routes_or_avahi(tmp_path, monkeypatch):
    monkeypatch.setattr(collector, "CAPTURES", [("ipv4-connected-routes", ["ip"], 30)])

    def capture(destination, name, _command, _timeout=30):
        if name == "ipv4-connected-routes":
            (destination / f"{name}.txt").write_text("Routes:\n")
        return 0

    monkeypatch.setattr(collector, "run_capture", capture)
    monkeypatch.setattr(collector.shutil, "which", lambda _command: None)
    datetime = fixed_datetime("20260101-000000")
    try:
        (tmp_path / "20260101-000000").mkdir()
        destination = collect(tmp_path)
    finally:
        datetime.stop()

    assert destination.name == "20260101-000000-1"
    assert "No directly connected IPv4 subnets" in (destination / "nmap-discovery.txt").read_text()
    assert "Unavailable command" in (destination / "mdns-address-names.txt").read_text()
    assert (destination / "collection-complete.txt").exists()


def test_collect_discovers_private_subnets_and_resolves_neighbors(tmp_path, monkeypatch):
    monkeypatch.setattr(collector, "CAPTURES", [("ipv4-connected-routes", ["ip"], 30)])
    calls = []

    def capture(destination, name, command, _timeout=30):
        calls.append((name, command))
        if name == "ipv4-connected-routes":
            (destination / f"{name}.txt").write_text(
                "192.168.1.0/24 dev eth0\n8.8.8.0/24 dev eth1\ninvalid\n"
            )
        elif name == "ip-neighbors-after":
            (destination / f"{name}.txt").write_text(
                "192.168.1.2 dev eth0\n192.168.1.3 dev eth0\ninvalid\n\nfd00::2 dev eth0\n"
            )
        return 0

    monkeypatch.setattr(collector, "run_capture", capture)
    monkeypatch.setattr(collector.shutil, "which", lambda command: f"/bin/{command}")
    monkeypatch.setattr(
        collector.subprocess,
        "run",
        lambda *_args, **_kwargs: SimpleNamespace(stdout="host.local\n", stderr="", returncode=0),
    )

    destination = collect(tmp_path)

    discovery = [call for call in calls if call[0].startswith("nmap-")]
    assert [name for name, _command in discovery] == ["nmap-192.168.1.0_24"]
    assert discovery[0][1][-1] == "192.168.1.0/24"
    assert "Skipped non-private" in (destination / "nmap-8.8.8.0_24.txt").read_text()
    resolved = (destination / "mdns-address-names.txt").read_text()
    assert "Address: 192.168.1.2" in resolved
    assert "Address: 192.168.1.3" in resolved
    assert resolved.count("host.local") == 2


def test_collect_records_mdns_resolution_timeout(tmp_path, monkeypatch):
    monkeypatch.setattr(collector, "CAPTURES", [("ipv4-connected-routes", ["ip"], 30)])

    def capture(destination, name, _command, _timeout=30):
        if name == "ipv4-connected-routes":
            (destination / f"{name}.txt").write_text("Routes:\n")
        elif name == "ip-neighbors-after":
            (destination / f"{name}.txt").write_text("10.0.0.2 dev eth0\n")
        return 0

    def timeout(*_args, **_kwargs):
        raise subprocess.TimeoutExpired("avahi-resolve-address", 2)

    monkeypatch.setattr(collector, "run_capture", capture)
    monkeypatch.setattr(collector.shutil, "which", lambda command: f"/bin/{command}")
    monkeypatch.setattr(collector.subprocess, "run", timeout)

    destination = collect(tmp_path)

    resolved = (destination / "mdns-address-names.txt").read_text()
    assert "Timed out after 2 seconds" in resolved
    assert "Exit status: 124" in resolved
