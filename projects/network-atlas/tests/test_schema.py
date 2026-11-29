import json

import pytest

from network_atlas.schema import SCHEMA_VERSION, SchemaError, schema_document, validate_snapshot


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
