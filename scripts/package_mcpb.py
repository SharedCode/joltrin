#!/usr/bin/env python3
"""Bundle released Joltrin MCP binaries and generate registry metadata."""

import argparse
import hashlib
import json
from pathlib import Path
import shutil
import stat
import zipfile

ROOT = Path(__file__).resolve().parents[1]
ASSET_TARGETS = {
    "darwin": ("darwin", {"amd64": "amd64", "arm64": "arm64"}),
    "linux": ("linux", {"amd64": "amd64", "arm64": "arm64"}),
    "win32": ("windows", {"amd64": "amd64.exe", "arm64": "arm64.exe"}),
}


def bundle_manifest(platform: str, version: str) -> dict:
    if platform == "win32":
        entry = "server/sop-mcp-server-launcher.exe"
        config = {"command": "${__dirname}\\server\\sop-mcp-server-launcher.exe", "args": []}
    else:
        entry = "server/launch.sh"
        config = {"command": "${__dirname}/server/launch.sh", "args": []}
    return {
        "manifest_version": "0.3",
        "name": "joltrin",
        "display_name": "Joltrin",
        "version": version,
        "description": "Verify AI agent actions against recorded runbook steps.",
        "author": {"name": "SharedCode", "url": "https://github.com/SharedCode"},
        "repository": {"type": "git", "url": "https://github.com/SharedCode/joltrin"},
        "homepage": "https://joltrinhq.com/",
        "documentation": "https://github.com/SharedCode/joltrin#connect-it-to-an-mcp-agent",
        "support": "https://github.com/SharedCode/joltrin/issues",
        "license": "MIT",
        "server": {"type": "binary", "entry_point": entry, "mcp_config": config},
        "compatibility": {"platforms": [platform]},
    }


def add_file(archive: zipfile.ZipFile, source: Path, name: str, executable: bool = False) -> None:
    info = zipfile.ZipInfo(name)
    info.compress_type = zipfile.ZIP_DEFLATED
    info.create_system = 3
    mode = stat.S_IFREG | (0o755 if executable else 0o644)
    info.external_attr = mode << 16
    archive.writestr(info, source.read_bytes())


def package(version: str, binary_dir: Path, output_dir: Path) -> Path:
    clean_version = version.removeprefix("v")
    output_dir.mkdir(parents=True, exist_ok=True)
    for platform, (release_os, architectures) in ASSET_TARGETS.items():
        staging = output_dir / f".joltrin-mcpb-{platform}"
        if staging.exists():
            shutil.rmtree(staging)
        server_dir = staging / "server"
        server_dir.mkdir(parents=True)
        for arch, suffix in architectures.items():
            asset = binary_dir / f"sop-mcp-server-{release_os}-{suffix}"
            if not asset.is_file():
                raise FileNotFoundError(f"release binary not found: {asset}")
            shutil.copyfile(asset, server_dir / f"sop-mcp-server-{arch}{'.exe' if platform == 'win32' else ''}")
        if platform == "win32":
            launcher = binary_dir / "sop-mcp-server-launcher.exe"
            if not launcher.is_file():
                raise FileNotFoundError(f"Windows launcher not found: {launcher}")
            shutil.copyfile(launcher, server_dir / launcher.name)
        else:
            launcher = ROOT / "mcpb" / "launch.sh"
            shutil.copyfile(launcher, server_dir / launcher.name)
        manifest_path = staging / "manifest.json"
        manifest_path.write_text(json.dumps(bundle_manifest(platform, clean_version), indent=2) + "\n")
        archive_path = output_dir / f"joltrin-mcpb-{platform}.mcpb"
        with zipfile.ZipFile(archive_path, "w") as archive:
            add_file(archive, manifest_path, "manifest.json")
            add_file(archive, ROOT / "LICENSE", "LICENSE")
            for file in sorted(server_dir.iterdir()):
                add_file(archive, file, f"server/{file.name}", executable=file.suffix != ".ps1")
        shutil.rmtree(staging)
    return write_server_json(clean_version, output_dir)


def write_server_json(version: str, output_dir: Path) -> Path:
    packages = []
    for platform in ASSET_TARGETS:
        asset_name = f"joltrin-mcpb-{platform}.mcpb"
        digest = hashlib.sha256((output_dir / asset_name).read_bytes()).hexdigest()
        packages.append({
            "registryType": "mcpb",
            "identifier": f"https://github.com/SharedCode/joltrin/releases/download/v{version}/{asset_name}",
            "fileSha256": digest,
            "transport": {"type": "stdio"},
        })
    metadata = {
        "$schema": "https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json",
        "name": "io.github.sharedcode/joltrin",
        "title": "Joltrin",
        "description": "Verify AI agent actions against recorded runbook steps.",
        "repository": {"url": "https://github.com/SharedCode/joltrin", "source": "github"},
        "version": version,
        "packages": packages,
    }
    path = output_dir / "server.json"
    path.write_text(json.dumps(metadata, indent=2) + "\n")
    return path


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version", help="Release version, with or without a leading v")
    parser.add_argument("--binary-dir", type=Path, required=True, help="Directory containing release binaries")
    parser.add_argument("--output-dir", type=Path, required=True, help="Directory for MCPB files and server.json")
    args = parser.parse_args()
    path = package(args.version, args.binary_dir, args.output_dir)
    print(path)


if __name__ == "__main__":
    main()
