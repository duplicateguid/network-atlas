from pathlib import Path

from PyInstaller.utils.hooks import copy_metadata

project = Path(SPECPATH)

analysis = Analysis(
    [str(project / "src/network_atlas/__main__.py")],
    pathex=[str(project / "src")],
    binaries=[],
    datas=copy_metadata("network-atlas")
    + [
        (
            str(project / "src/network_atlas/resources/network-snapshot.schema.json"),
            "network_atlas/resources",
        ),
        (
            str(project / "src/network_atlas/resources/network-map.html"),
            "network_atlas/resources",
        )
    ],
    hiddenimports=[],
    hookspath=[],
    hooksconfig={},
    runtime_hooks=[],
    excludes=[],
    noarchive=False,
)
pyz = PYZ(analysis.pure)
executable = EXE(
    pyz,
    analysis.scripts,
    analysis.binaries,
    analysis.datas,
    [],
    name="network-atlas",
    debug=False,
    bootloader_ignore_signals=False,
    strip=False,
    upx=False,
    console=True,
)
