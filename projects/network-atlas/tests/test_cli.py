import json

from network_atlas.cli import main


def test_schema_command_outputs_packaged_schema(capsys):
    assert main(["schema"]) == 0
    output = json.loads(capsys.readouterr().out)
    assert output["title"] == "Network Atlas snapshot"


def test_validate_rejects_missing_file(tmp_path, capsys):
    assert main(["validate", str(tmp_path / "missing.json")]) == 1
    assert "network-atlas:" in capsys.readouterr().err
