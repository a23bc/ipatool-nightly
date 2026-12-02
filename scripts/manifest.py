"""Verify every platform before publishing one nightly channel manifest."""

import argparse
import hashlib
import json
from pathlib import Path
import tarfile

from package import TARGETS
from channels import GUI_PATCH, archive_stem, artifact_name, is_patched


def create_manifest(directory, metadata_file):
    directory = Path(directory)
    expected = json.loads(Path(metadata_file).read_text())
    channel = expected.get("channel", "nightly")
    outputs = []
    for target in TARGETS:
        stem = archive_stem(channel, target)
        name = f"{stem}.tar.gz"
        metadata = json.loads((directory / f"{stem}.json").read_text())
        for key, value in expected.items():
            if metadata.get(key) != value:
                raise ValueError(f"{target}: mismatched {key}")
        if metadata.get("target") != target or metadata.get("asset") != name:
            raise ValueError(f"{target}: mismatched target or asset")
        data = (directory / name).read_bytes()
        digest = hashlib.sha256(data).hexdigest()
        if metadata.get("sha256") != digest or metadata.get("size") != len(data):
            raise ValueError(f"{target}: archive checksum or size mismatch")
        if (directory / f"{name}.sha256sum").read_text() != f"{digest}  {name}\n":
            raise ValueError(f"{target}: checksum sidecar mismatch")
        executable = "ipatool.exe" if target.startswith("windows-") else "ipatool"
        with tarfile.open(directory / name) as archive:
            members = archive.getmembers()
            if {member.name for member in members} != {f"bin/{executable}", "LICENSE", "build-info.json"}:
                raise ValueError(f"{target}: unexpected archive contents")
            if len(members) != 3 or any(not member.isfile() for member in members):
                raise ValueError(f"{target}: unexpected archive entries")
            if archive.getmember(f"bin/{executable}").mode != 0o755:
                raise ValueError(f"{target}: binary is not executable")
            embedded = json.load(archive.extractfile("build-info.json"))
            if any(embedded.get(key) != value for key, value in expected.items()):
                raise ValueError(f"{target}: embedded source identity mismatch")
            if embedded.get("target") != target:
                raise ValueError(f"{target}: embedded platform mismatch")
        base = f"https://github.com/{expected['build_repository']}/releases/download/{channel}"
        outputs.append({**metadata, "url": f"{base}/{name}", "checksum_url": f"{base}/{name}.sha256sum"})
    manifest = {**expected, "assets": outputs}
    (directory / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
    (directory / "SHA256SUMS").write_text("".join(
        f"{item['sha256']}  {item['asset']}\n" for item in outputs
    ))
    return manifest


def release_notes(manifest):
    channel = manifest.get("channel", "nightly")
    patched = is_patched(channel)
    notes = (
        f"Unofficial **{channel}** build of [{manifest['upstream_repository']}]"
        f"({manifest['upstream_url']}) from **{manifest.get('upstream_ref', 'main')}**.\n\n"
        f"Version: `{manifest['version']}`  \n"
        f"Source commit: `{manifest['upstream_commit']}`  \n"
        f"[Build and test run]({manifest['workflow_run_url']})\n\n"
    )
    if patched:
        notes += (
            f"Includes the optional **{GUI_PATCH}** patch. IPATool GUI can store each account's "
            "credentials (including the Apple password) and cookies in AES-256-GCM encrypted files "
            "instead of ipatool's shared OS credential item. The key arrives through one-shot stdin. "
            "This avoids repeated ipatool Keychain-item prompts. The GUI's OS-protected key can still "
            "require authorization when the keychain is locked or app signing changes.\n\n"
            "Tradeoffs: our maintained patch is not an upstream official binary. A separate session "
            "requires signing in again the first time. Recovery needs both encrypted files and the "
            "matching OS-protected key/settings; losing the key makes files unreadable. All selected "
            "module engines must support the protocol. The GUI preserves the original session for rollback.\n\n"
        )
    else:
        notes += "**No local source patches. Ordinary Nightly does not support GUI independent encryption.**\n\n"
    notes += (
        ("Stable Patch uses the upstream release baseline; our patch can still introduce bugs.\n\n"
         if channel == "stable-patch" else "This follows unreleased main and may contain regressions.\n\n") +
        "All six archives include the executable, upstream MIT license and build-info.json. "
        "Verify the SHA-256 sidecar or SHA256SUMS before running. macOS binaries are ad-hoc signed, "
        "not notarized. Windows ARM64 is cross-built; the other five targets receive native CLI "
        "startup/help smoke tests. CI does not use an Apple account or validate App Store downloads.\n\n"
        "This rolling channel is replaced after the next complete successful build. "
        "The manifest identifies the exact source commit and build.\n\n"
        "## nightly.link ZIP downloads\n\n"
        "These links are pinned to this build run, including manually forced builds.\n\n"
    )
    notes += "\n".join(
        f"- [{item['target']}](https://nightly.link/{manifest['build_repository']}/actions/runs/"
        f"{manifest['workflow_run_id']}/{artifact_name(channel, item['target'])}.zip)"
        for item in manifest["assets"]
    ) + "\n"
    return notes


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--directory", default="dist")
    parser.add_argument("--metadata", default="metadata/build.json")
    args = parser.parse_args()
    manifest = create_manifest(args.directory, args.metadata)
    Path("metadata/release-notes.md").write_text(release_notes(manifest))
    print(f"Verified all {len(manifest['assets'])} platform archives")


if __name__ == "__main__":
    main()
