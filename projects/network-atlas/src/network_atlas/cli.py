import argparse
import json
import sys
from pathlib import Path

from . import __version__
from .collector import collect
from .generator import generate, latest_run
from .schema import SchemaError, schema_document, validate_file
from .server import serve, status, stop


def parser() -> argparse.ArgumentParser:
    result = argparse.ArgumentParser(
        prog="network-atlas", description="Collect and visualize local network snapshots"
    )
    result.add_argument("--version", action="version", version=f"%(prog)s {__version__}")
    commands = result.add_subparsers(dest="command", required=True)

    collect_parser = commands.add_parser(
        "collect", help="Collect raw evidence and publish a snapshot"
    )
    collect_parser.add_argument("--output-root", type=Path, default=Path("network-data"))

    generate_parser = commands.add_parser(
        "generate", help="Generate JSON from an existing raw collection"
    )
    generate_parser.add_argument("run", type=Path, nargs="?")
    generate_parser.add_argument("--output-root", type=Path, default=Path("network-data"))
    generate_parser.add_argument("--publish", action="store_true", help="Also replace latest.json")

    validate_parser = commands.add_parser("validate", help="Validate a structured snapshot")
    validate_parser.add_argument("snapshot", type=Path)

    commands.add_parser("schema", help="Print the packaged JSON Schema")

    for name, help_text in [
        ("serve", "Serve the atlas over loopback HTTP"),
        ("restart", "Stop any managed server and serve the atlas"),
    ]:
        serve_parser = commands.add_parser(name, help=help_text)
        serve_parser.add_argument("--root", type=Path, default=Path.cwd())
        serve_parser.add_argument("--bind", default="127.0.0.1")
        serve_parser.add_argument("--port", type=int, default=8000)

    stop_parser = commands.add_parser("stop", help="Stop the managed atlas server")
    stop_parser.add_argument("--root", type=Path, default=Path.cwd())
    status_parser = commands.add_parser("status", help="Show the managed atlas server status")
    status_parser.add_argument("--root", type=Path, default=Path.cwd())
    return result


def main(argv: list[str] | None = None) -> int:
    args = parser().parse_args(argv)
    try:
        if args.command == "collect":
            run = collect(args.output_root.resolve())
            snapshot = generate(run, publish=True)
            print(f"Structured snapshot: {snapshot}")
            print(f"Latest snapshot: {run.parent / 'latest.json'}")
        elif args.command == "generate":
            output_root = args.output_root.resolve()
            run = args.run.resolve() if args.run else latest_run(output_root)
            snapshot = generate(run, publish=args.publish)
            print(snapshot)
        elif args.command == "validate":
            snapshot = validate_file(str(args.snapshot))
            print(
                f"Valid {snapshot['schemaVersion']} snapshot: {args.snapshot} "
                f"({len(snapshot['nodes'])} nodes)"
            )
        elif args.command == "schema":
            print(json.dumps(schema_document(), indent=2))
        elif args.command in {"serve", "restart"}:
            serve(args.root.resolve(), args.bind, args.port, args.command == "restart")
        elif args.command == "stop":
            stop(args.root.resolve())
        elif args.command == "status":
            status(args.root.resolve())
        return 0
    except (OSError, ValueError, SchemaError, json.JSONDecodeError) as error:
        print(f"network-atlas: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
