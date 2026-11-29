import pytest

from network_atlas.schema import SCHEMA_VERSION


@pytest.fixture
def snapshot():
    return {
        "schemaVersion": SCHEMA_VERSION,
        "snapshotId": "test",
        "collectedAt": "2026-01-01T00:00:00+00:00",
        "generatedAt": "2026-01-01T00:00:00+00:00",
        "host": {"hostname": "test", "kernel": "Linux"},
        "status": "complete",
        "collectors": [],
        "warnings": [],
        "nodes": [
            {
                "id": "host",
                "category": "network",
                "kind": "host",
                "title": "test",
                "subtitle": "host",
                "status": "online",
                "statusLabel": "This host",
                "address": "192.168.1.2",
                "graphLabel": "test",
                "description": "test host",
                "facts": {},
                "services": [],
                "addresses": {"ipv4": ["192.168.1.2"], "ipv6": [], "mac": []},
                "evidence": [{"collector": "test", "sourceFile": "test.txt"}],
            }
        ],
    }
