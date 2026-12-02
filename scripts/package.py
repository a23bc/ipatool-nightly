"""Package a binary, upstream license and source identity without dependencies."""

import argparse
import gzip
import hashlib
import io
import json
from pathlib import Path
import tarfile
from channels import archive_stem

TARGETS = (
    "macos-amd64", "macos-arm64",
    "linux-amd64", "linux-arm64",
    "windows-amd64", "windows-arm64",
)


def create_package(binary, license_file, metadata_file, target, go_version, output_dir):
    if target not in TARGETS:
        raise ValueError(f"Unsupported target: {target}")
    metadata = json.loads(Path(metadata_file).read_text())
    metadata.update({
        "target": target,
        "go_version": go_version,
        "signing": "ad-hoc" if target.startswith("macos-") else "unsigned",
    })
    output_dir = Path(output_dir)
    output_dir.mkdir(parents=True, exist_ok=True)
    stem = archive_stem(metadata.get("channel", "nightly"), target)
    name = f"{stem}.tar.gz"
    executable = "ipatool.exe" if target.startswith("windows-") else "ipatool"
    info_bytes = (json.dumps(metadata, indent=2) + "\n").encode()
    epoch = metadata["source_date_epoch"]
    with open(output_dir / name, "wb") as raw:
        with gzip.GzipFile(filename="", mode="wb", fileobj=raw, mtime=epoch) as compressed:
            with tarfile.open(fileobj=compressed, mode="w", format=tarfile.USTAR_FORMAT) as archive:
                for member_name, data, mode in (
                    (f"bin/{executable}", Path(binary).read_bytes(), 0o755),
                    ("LICENSE", Path(license_file).read_bytes(), 0o644),
                    ("build-info.json", info_bytes, 0o644),
                ):
                    member = tarfile.TarInfo(member_name)
                    member.size, member.mode, member.mtime = len(data), mode, epoch
                    archive.addfile(member, io.BytesIO(data))
    digest = hashlib.sha256((output_dir / name).read_bytes()).hexdigest()
    (output_dir / f"{name}.sha256sum").write_text(f"{digest}  {name}\n")
    metadata.update({
        "asset": name,
        "sha256": digest,
        "size": (output_dir / name).stat().st_size,
    })
    (output_dir / f"{stem}.json").write_text(
        json.dumps(metadata, indent=2) + "\n"
    )
    return metadata


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", required=True)
    parser.add_argument("--license", required=True)
    parser.add_argument("--metadata", required=True)
    parser.add_argument("--target", choices=TARGETS, required=True)
    parser.add_argument("--go-version", required=True)
    parser.add_argument("--output", default="dist")
    args = parser.parse_args()
    print(json.dumps(create_package(
        args.binary, args.license, args.metadata, args.target, args.go_version, args.output
    ), indent=2))


if __name__ == "__main__":
    main()
