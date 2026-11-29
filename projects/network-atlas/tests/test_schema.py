import json
from copy import deepcopy

import pytest

from network_atlas.schema import (
    SCHEMA_VERSION,
    SchemaError,
    schema_document,
    validate_file,
    validate_snapshot,
)


def test_schema_resource_is_valid_json():
    schema = schema_document()
    assert schema["$schema"] == "https://json-schema.org/draft/2020-12/schema"
    assert schema["properties"]["schemaVersion"]["const"] == SCHEMA_VERSION


def test_snapshot_requires_nodes():
    with pytest.raises(SchemaError, match="Missing snapshot fields"):
        validate_snapshot({})


def test_schema_rejects_unsupported_version(snapshot):
    snapshot["schemaVersion"] = "2.0.0"
    with pytest.raises(SchemaError, match="Unsupported schema version"):
        validate_snapshot(snapshot)


def test_schema_rejects_duplicate_ids(snapshot):
    snapshot["nodes"].append(snapshot["nodes"][0].copy())
    with pytest.raises(SchemaError, match="Duplicate node id"):
        validate_snapshot(snapshot)


def test_schema_file_declares_all_node_categories():
    schema = json.dumps(schema_document())
    for category in ("network", "usb", "internal", "bluetooth", "service"):
        assert category in schema


def test_schema_rejects_invalid_snapshot_shapes(snapshot):
    cases = [
        ([], "Snapshot must be a JSON object"),
        ({**snapshot, "status": "invalid"}, "Snapshot status"),
        ({**snapshot, "nodes": []}, "at least one node"),
        ({**snapshot, "nodes": ["invalid"]}, "Node 0 must be an object"),
        ({**snapshot, "nodes": [{"id": "node"}]}, "Node 0 is missing"),
    ]
    for document, message in cases:
        with pytest.raises(SchemaError, match=message):
            validate_snapshot(document)


def test_schema_rejects_invalid_node_fields(snapshot):
    cases = [
        ("category", "invalid", "Invalid node category"),
        ("status", "invalid", "Invalid node status"),
        ("id", "", "invalid id"),
        ("facts", {"count": 1}, "facts must be string values"),
        ("services", [{}], "invalid service"),
        ("evidence", [{}], "invalid evidence"),
    ]
    for field, value, message in cases:
        document = deepcopy(snapshot)
        document["nodes"][0][field] = value
        with pytest.raises(SchemaError, match=message):
            validate_snapshot(document)


def test_validate_file_returns_valid_snapshot(tmp_path, snapshot):
    path = tmp_path / "snapshot.json"
    path.write_text(json.dumps(snapshot))

    assert validate_file(str(path)) == snapshot
