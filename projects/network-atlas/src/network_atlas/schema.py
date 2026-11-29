import json
from importlib.resources import files
from typing import Any

SCHEMA_VERSION = "1.0.0"
CATEGORIES = {"network", "usb", "internal", "bluetooth", "service"}
STATUSES = {"online", "advertised", "cached", "connected", "listening", "unknown"}
NODE_FIELDS = {
    "id",
    "category",
    "kind",
    "title",
    "subtitle",
    "status",
    "statusLabel",
    "address",
    "graphLabel",
    "description",
    "facts",
    "services",
    "addresses",
    "evidence",
}


class SchemaError(ValueError):
    pass


def schema_document() -> dict[str, Any]:
    resource = files("network_atlas").joinpath("resources/network-snapshot.schema.json")
    return json.loads(resource.read_text(encoding="utf-8"))


def validate_snapshot(snapshot: Any) -> None:
    if not isinstance(snapshot, dict):
        raise SchemaError("Snapshot must be a JSON object")
    required = {
        "schemaVersion",
        "snapshotId",
        "collectedAt",
        "generatedAt",
        "host",
        "status",
        "collectors",
        "warnings",
        "nodes",
    }
    missing = sorted(required - snapshot.keys())
    if missing:
        raise SchemaError(f"Missing snapshot fields: {', '.join(missing)}")
    if snapshot["schemaVersion"] != SCHEMA_VERSION:
        raise SchemaError(f"Unsupported schema version: {snapshot['schemaVersion']}")
    if snapshot["status"] not in {"complete", "partial"}:
        raise SchemaError("Snapshot status must be complete or partial")
    if not isinstance(snapshot["nodes"], list) or not snapshot["nodes"]:
        raise SchemaError("Snapshot must contain at least one node")
    identifiers = set()
    for index, node in enumerate(snapshot["nodes"]):
        if not isinstance(node, dict):
            raise SchemaError(f"Node {index} must be an object")
        missing = sorted(NODE_FIELDS - node.keys())
        if missing:
            raise SchemaError(f"Node {index} is missing: {', '.join(missing)}")
        if node["category"] not in CATEGORIES:
            raise SchemaError(f"Invalid node category: {node['category']}")
        if node["status"] not in STATUSES:
            raise SchemaError(f"Invalid node status: {node['status']}")
        if not isinstance(node["id"], str) or not node["id"]:
            raise SchemaError(f"Node {index} has an invalid id")
        if node["id"] in identifiers:
            raise SchemaError(f"Duplicate node id: {node['id']}")
        identifiers.add(node["id"])
        if not isinstance(node["facts"], dict) or not all(
            isinstance(value, str) for value in node["facts"].values()
        ):
            raise SchemaError(f"Node {node['id']} facts must be string values")
        for service in node["services"]:
            if not isinstance(service, dict) or not {"name", "label", "source"} <= service.keys():
                raise SchemaError(f"Node {node['id']} has an invalid service")
        for evidence in node["evidence"]:
            if not isinstance(evidence, dict) or not {"collector", "sourceFile"} <= evidence.keys():
                raise SchemaError(f"Node {node['id']} has invalid evidence")


def validate_file(path: str) -> dict[str, Any]:
    with open(path, encoding="utf-8") as handle:
        snapshot = json.load(handle)
    validate_snapshot(snapshot)
    return snapshot
