import json
import socket
import subprocess
import sys
import time
import urllib.request
from pathlib import Path

import pytest

from network_atlas.cli import main
from network_atlas.server import ServerError, running_server


def free_port() -> int:
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        return listener.getsockname()[1]


def start_server(root: Path, port: int, command: str = "serve") -> subprocess.Popen:
    return subprocess.Popen(
        [
            sys.executable,
            "-m",
            "network_atlas",
            command,
            "--root",
            str(root),
            "--port",
            str(port),
        ],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )


def wait_for_server(root: Path, process: subprocess.Popen, previous_pid: int = 0) -> int:
    path = root / "network-data" / "server.pid"
    deadline = time.monotonic() + 5
    while time.monotonic() < deadline:
        if process.poll() is not None:
            stdout, stderr = process.communicate()
            raise AssertionError(f"Server exited early:\n{stdout}\n{stderr}")
        try:
            record = json.loads(path.read_text(encoding="utf-8"))
            if record["pid"] != previous_pid:
                with urllib.request.urlopen(
                    f"http://127.0.0.1:{record['port']}/network-map.html", timeout=0.2
                ) as response:
                    assert response.status == 200
                return record["pid"]
        except (FileNotFoundError, json.JSONDecodeError, OSError):
            time.sleep(0.05)
    raise AssertionError("Server did not become ready")


def test_server_lifecycle_commands(tmp_path, capsys):
    (tmp_path / "network-map.html").write_text("Network Atlas")
    port = free_port()
    original = start_server(tmp_path, port)
    replacement = None
    try:
        original_pid = wait_for_server(tmp_path, original)
        assert main(["serve", "--root", str(tmp_path), "--port", str(port)]) == 0
        assert "already running" in capsys.readouterr().out
        assert main(["status", "--root", str(tmp_path)]) == 0
        assert str(original_pid) in capsys.readouterr().out

        replacement = start_server(tmp_path, port, "restart")
        replacement_pid = wait_for_server(tmp_path, replacement, original_pid)
        assert replacement_pid != original_pid
        assert original.wait(timeout=5) == 0

        assert main(["stop", "--root", str(tmp_path)]) == 0
        assert str(replacement_pid) in capsys.readouterr().out
        assert replacement.wait(timeout=5) == 0
        assert not (tmp_path / "network-data" / "server.pid").exists()
        assert main(["status", "--root", str(tmp_path)]) == 0
        assert "not running" in capsys.readouterr().out
    finally:
        for process in [original, replacement]:
            if process is not None and process.poll() is None:
                process.terminate()
                process.wait(timeout=5)


def test_invalid_pid_file_is_rejected(tmp_path):
    path = tmp_path / "server.pid"
    path.write_text("[]")
    with pytest.raises(ServerError, match="Invalid server PID file"):
        running_server(path)
