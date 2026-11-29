import json
import os
import signal
import sys
import time
from functools import partial
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from importlib.resources import files
from pathlib import Path
from typing import Any
from urllib.parse import urlsplit


class ServerError(ValueError):
    pass


def network_map() -> bytes:
    return files("network_atlas").joinpath("resources/network-map.html").read_bytes()


class AtlasRequestHandler(BaseHTTPRequestHandler):
    def __init__(self, *args, root: Path, **kwargs):
        self.root = root
        super().__init__(*args, **kwargs)

    def do_GET(self):
        self.respond(send_body=True)

    def do_HEAD(self):
        self.respond(send_body=False)

    def respond(self, send_body: bool):
        route = urlsplit(self.path).path
        if route in {"/", "/network-map.html"}:
            content = network_map()
            content_type = "text/html; charset=utf-8"
        elif route == "/network-data/latest.json":
            content_type = "application/json; charset=utf-8"
            try:
                content = (self.root / "network-data" / "latest.json").read_bytes()
            except OSError:
                self.send_error(404, "Snapshot not found")
                return
        else:
            self.send_error(404, "Not found")
            return
        self.send_response(200)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(content)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        if send_body:
            self.wfile.write(content)


def pid_path(root: Path) -> Path:
    return root / "network-data" / "server.pid"


def process_identity(pid: int) -> tuple[str, list[str]]:
    executable = Path(f"/proc/{pid}/exe").readlink()
    arguments = Path(f"/proc/{pid}/cmdline").read_bytes().split(b"\0")
    return str(executable).removesuffix(" (deleted)"), [
        os.fsdecode(argument) for argument in arguments if argument
    ]


def process_running(pid: int) -> bool:
    try:
        fields = Path(f"/proc/{pid}/stat").read_text(encoding="utf-8").split()
    except FileNotFoundError:
        return False
    return len(fields) > 2 and fields[2] != "Z"


def running_server(path: Path) -> dict[str, Any] | None:
    try:
        record = json.loads(path.read_text(encoding="utf-8"))
    except FileNotFoundError:
        return None
    except json.JSONDecodeError as error:
        raise ServerError(f"Invalid server PID file: {path}") from error
    if not isinstance(record, dict):
        raise ServerError(f"Invalid server PID file: {path}")
    pid = record.get("pid")
    if not isinstance(pid, int) or pid <= 0:
        raise ServerError(f"Invalid server PID file: {path}")
    if not process_running(pid):
        path.unlink(missing_ok=True)
        return None
    try:
        executable, arguments = process_identity(pid)
    except FileNotFoundError:
        path.unlink(missing_ok=True)
        return None
    expected_executable = record.get("executable")
    expected_argv0 = record.get("argv0")
    expected_invocation = expected_argv0 in arguments or (
        record.get("module") is True and {"-m", "network_atlas"} <= set(arguments)
    )
    is_server = "serve" in arguments or "restart" in arguments
    if executable != expected_executable or not expected_invocation or not is_server:
        raise ServerError(f"Refusing to manage unrelated process {pid} from {path}")
    return record


def write_pid(path: Path, root: Path, bind: str, port: int, command: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    record = {
        "pid": os.getpid(),
        "executable": str(Path(sys.executable).resolve()),
        "argv0": sys.argv[0],
        "module": Path(sys.argv[0]).name == "__main__.py",
        "root": str(root),
        "bind": bind,
        "port": port,
        "command": command,
    }
    temporary = path.with_suffix(".tmp")
    temporary.write_text(json.dumps(record), encoding="utf-8")
    os.replace(temporary, path)


def remove_own_pid(path: Path) -> None:
    try:
        record = json.loads(path.read_text(encoding="utf-8"))
    except (FileNotFoundError, json.JSONDecodeError):
        return
    if record.get("pid") == os.getpid():
        path.unlink(missing_ok=True)


def stop(root: Path) -> None:
    path = pid_path(root)
    record = running_server(path)
    if record is None:
        print("Network Atlas server is not running.")
        return
    pid = record["pid"]
    os.kill(pid, signal.SIGTERM)
    deadline = time.monotonic() + 5
    while process_running(pid) and time.monotonic() < deadline:
        time.sleep(0.05)
    if process_running(pid):
        raise ServerError(f"Server process {pid} did not stop within 5 seconds")
    path.unlink(missing_ok=True)
    print(f"Stopped Network Atlas server (PID {pid}).")


def status(root: Path) -> None:
    record = running_server(pid_path(root))
    if record is None:
        print("Network Atlas server is not running.")
        return
    print(
        f"Network Atlas is running at http://{record['bind']}:{record['port']}/network-map.html "
        f"(PID {record['pid']})."
    )


def serve(root: Path, bind: str, port: int, restart: bool = False) -> None:
    path = pid_path(root)
    record = running_server(path)
    if record is not None:
        if not restart:
            print(
                f"Network Atlas is already running at http://{record['bind']}:{record['port']}"
                f"/network-map.html (PID {record['pid']})."
            )
            return
        stop(root)
    handler = partial(AtlasRequestHandler, root=root)
    server = ThreadingHTTPServer((bind, port), handler)
    write_pid(path, root, bind, port, "restart" if restart else "serve")

    def terminate(_signum, _frame):
        raise KeyboardInterrupt

    previous_handler = signal.signal(signal.SIGTERM, terminate)
    print(f"Serving {root} at http://{bind}:{port}/network-map.html (PID {os.getpid()})")
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()
        signal.signal(signal.SIGTERM, previous_handler)
        remove_own_pid(path)
