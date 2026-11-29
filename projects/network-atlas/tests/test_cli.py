import json
from importlib.metadata import version

import pytest

from network_atlas import __version__
from network_atlas.cli import main


def test_version_matches_distribution_metadata(capsys):
    with pytest.raises(SystemExit) as error:
        main(["--version"])

    assert error.value.code == 0
    assert __version__ == version("network-atlas")
    assert capsys.readouterr().out.strip() == f"network-atlas {__version__}"


def test_schema_command_outputs_packaged_schema(capsys):
    assert main(["schema"]) == 0
    output = json.loads(capsys.readouterr().out)
    assert output["title"] == "Network Atlas snapshot"


def test_validate_rejects_missing_file(tmp_path, capsys):
    assert main(["validate", str(tmp_path / "missing.json")]) == 1
    assert "network-atlas:" in capsys.readouterr().err


def test_collect_command_generates_and_publishes_snapshot(tmp_path, monkeypatch, capsys):
    run = tmp_path / "run"
    snapshot = tmp_path / "run" / "snapshot.json"
    monkeypatch.setattr("network_atlas.cli.collect", lambda root: run)
    monkeypatch.setattr(
        "network_atlas.cli.generate",
        lambda selected, publish: snapshot if selected == run and publish else None,
    )

    assert main(["collect", "--output-root", str(tmp_path)]) == 0
    output = capsys.readouterr().out
    assert f"Structured snapshot: {snapshot}" in output
    assert f"Latest snapshot: {tmp_path / 'latest.json'}" in output


def test_generate_command_can_select_latest_run(tmp_path, monkeypatch, capsys):
    run = tmp_path / "run"
    snapshot = run / "snapshot.json"
    monkeypatch.setattr("network_atlas.cli.latest_run", lambda root: run)
    monkeypatch.setattr("network_atlas.cli.generate", lambda selected, publish: snapshot)

    assert main(["generate", "--output-root", str(tmp_path)]) == 0
    assert str(snapshot) in capsys.readouterr().out


def test_validate_command_reports_valid_snapshot(tmp_path, snapshot, capsys):
    path = tmp_path / "snapshot.json"
    path.write_text(json.dumps(snapshot))

    assert main(["validate", str(path)]) == 0
    assert "Valid 1.0.0 snapshot" in capsys.readouterr().out
