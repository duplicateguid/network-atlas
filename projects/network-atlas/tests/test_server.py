import json
import os
import socket
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from functools import partial
from pathlib import Path

import pytest

from network_atlas import server
from network_atlas.cli import main
from network_atlas.server import (
    ServerError,
    process_identity,
    process_running,
    remove_own_pid,
    running_server,
    write_pid,
)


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


def test_http_routes_serve_packaged_page_and_latest_snapshot(tmp_path, snapshot):
    handler = partial(server.AtlasRequestHandler, root=tmp_path)
    httpd = server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
    thread = threading.Thread(target=httpd.serve_forever, daemon=True)
    thread.start()
    base = f"http://127.0.0.1:{httpd.server_port}"
    try:
        with urllib.request.urlopen(f"{base}/network-map.html?reload=1") as response:
            assert response.status == 200
            assert response.headers["Cache-Control"] == "no-store"
            assert b"Network Atlas" in response.read()
        with urllib.request.urlopen(f"{base}/") as response:
            assert b"Device constellation" in response.read()

        for route in ["/README.md", "/network-data/raw.txt", "/network-data/latest.json"]:
            with pytest.raises(urllib.error.HTTPError) as error:
                urllib.request.urlopen(f"{base}{route}")
            assert error.value.code == 404

        (tmp_path / "network-data").mkdir()
        (tmp_path / "network-data" / "latest.json").write_text(json.dumps(snapshot))
        with urllib.request.urlopen(f"{base}/network-data/latest.json") as response:
            assert json.load(response)["snapshotId"] == "test"
        request = urllib.request.Request(f"{base}/network-map.html", method="HEAD")
        with urllib.request.urlopen(request) as response:
            assert int(response.headers["Content-Length"]) > 0
            assert response.read() == b""
    finally:
        httpd.shutdown()
        httpd.server_close()
        thread.join(timeout=5)


def test_server_lifecycle_commands(tmp_path, capsys):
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


def test_running_server_rejects_malformed_pid_files(tmp_path):
    path = tmp_path / "server.pid"
    for content in ["{", '{"pid": 0}']:
        path.write_text(content)
        with pytest.raises(ServerError, match="Invalid server PID file"):
            running_server(path)


def test_running_server_removes_stale_pid_file(tmp_path, monkeypatch):
    path = tmp_path / "server.pid"
    path.write_text('{"pid": 123}')
    monkeypatch.setattr(server, "process_running", lambda _pid: False)

    assert running_server(path) is None
    assert not path.exists()


def test_running_server_refuses_unrelated_process(tmp_path, monkeypatch):
    path = tmp_path / "server.pid"
    path.write_text('{"pid": 123, "executable": "/expected", "argv0": "atlas"}')
    monkeypatch.setattr(server, "process_running", lambda _pid: True)
    monkeypatch.setattr(server, "process_identity", lambda _pid: ("/other", ["other"]))

    with pytest.raises(ServerError, match="Refusing to manage unrelated process"):
        running_server(path)


def test_running_server_accepts_matching_process(tmp_path, monkeypatch):
    record = {"pid": 123, "executable": "/atlas", "argv0": "atlas"}
    path = tmp_path / "server.pid"
    path.write_text(json.dumps(record))
    monkeypatch.setattr(server, "process_running", lambda _pid: True)
    monkeypatch.setattr(server, "process_identity", lambda _pid: ("/atlas", ["atlas", "serve"]))

    assert running_server(path) == record


def test_process_helpers_handle_live_and_zombie_processes(monkeypatch):
    executable, arguments = process_identity(os.getpid())
    assert executable
    assert arguments
    assert process_running(os.getpid())
    assert not process_running(99999999)
    monkeypatch.setattr(server.Path, "read_text", lambda *_args, **_kwargs: "1 (test) Z")
    assert not process_running(1)


def test_write_and_remove_own_pid(tmp_path):
    path = tmp_path / "network-data" / "server.pid"
    write_pid(path, tmp_path, "127.0.0.1", 8000, "serve")
    assert json.loads(path.read_text())["port"] == 8000

    remove_own_pid(path)
    assert not path.exists()
    remove_own_pid(path)
    path.write_text("not-json")
    remove_own_pid(path)


def test_stop_reports_missing_server(tmp_path, capsys):
    server.stop(tmp_path)
    assert "not running" in capsys.readouterr().out


def test_stop_rejects_process_that_does_not_exit(tmp_path, monkeypatch):
    monkeypatch.setattr(server, "running_server", lambda _path: {"pid": 123})
    monkeypatch.setattr(server, "process_running", lambda _pid: True)
    monkeypatch.setattr(server.os, "kill", lambda *_args: None)
    monkeypatch.setattr(server.time, "monotonic", iter([0, 6]).__next__)

    with pytest.raises(ServerError, match="did not stop within 5 seconds"):
        server.stop(tmp_path)


def test_serve_closes_server_and_restores_signal_handler(tmp_path, monkeypatch):
    closed = []

    class FakeServer:
        def __init__(self, _address, _handler):
            pass

        def serve_forever(self):
            raise KeyboardInterrupt

        def server_close(self):
            closed.append(True)

    monkeypatch.setattr(server, "ThreadingHTTPServer", FakeServer)
    monkeypatch.setattr(server.signal, "signal", lambda *_args: "previous")
    monkeypatch.setattr(server, "write_pid", lambda *_args: None)
    monkeypatch.setattr(server, "remove_own_pid", lambda _path: None)

    server.serve(tmp_path, "127.0.0.1", 8000)
    assert closed == [True]
