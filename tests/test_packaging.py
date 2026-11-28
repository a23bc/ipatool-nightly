import json
from pathlib import Path
import sys
import tarfile
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from package import TARGETS, create_package
from manifest import create_manifest, release_notes


class PackagingTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.binary = self.root / "binary"
        self.binary.write_bytes(b"test binary\x00")
        self.license = self.root / "LICENSE"
        self.license.write_text("upstream license")
        self.metadata = self.root / "build.json"
        self.metadata.write_text(json.dumps({
            "version": "2.8.1-nightly.20261129.1.1+123456abcdef",
            "source_date_epoch": 1794958982,
            "upstream_commit": "a" * 40,
            "build_repository": "example/ipatool-nightly",
            "workflow_run_id": "123",
        }))
        self.dist = self.root / "dist"

    def package(self, target):
        return create_package(self.binary, self.license, self.metadata, target, "go test", self.dist)

    def all_packages(self):
        for target in TARGETS:
            self.package(target)

    def test_archive_keeps_binary_permissions_and_license(self):
        for target in ("macos-amd64", "windows-arm64"):
            with self.subTest(target=target):
                result = self.package(target)
                with tarfile.open(self.dist / result["asset"]) as archive:
                    binary = "bin/ipatool.exe" if target.startswith("windows") else "bin/ipatool"
                    self.assertEqual(archive.getmember(binary).mode, 0o755)
                    self.assertEqual(archive.extractfile(binary).read(), self.binary.read_bytes())
                    self.assertEqual(archive.extractfile("LICENSE").read(), b"upstream license")

    def test_manifest_verifies_every_platform(self):
        self.all_packages()
        manifest = create_manifest(self.dist, self.metadata)
        self.assertEqual({item["target"] for item in manifest["assets"]}, set(TARGETS))

    def test_nightly_link_downloads_are_bound_to_the_published_run(self):
        self.all_packages()
        manifest = create_manifest(self.dist, self.metadata)
        manifest.update({
            "upstream_repository": "majd/ipatool",
            "upstream_url": "https://github.com/majd/ipatool/commit/" + "a" * 40,
            "workflow_run_url": "https://github.com/example/ipatool-nightly/actions/runs/123",
        })
        notes = release_notes(manifest)
        for target in TARGETS:
            self.assertIn(
                f"https://nightly.link/example/ipatool-nightly/actions/runs/123/ipatool-{target}.zip",
                notes,
            )
        self.assertNotIn("/workflows/nightly.yml/main/", notes)

    def test_corrupt_archive_is_rejected(self):
        self.all_packages()
        with (self.dist / "ipatool-nightly-macos-amd64.tar.gz").open("ab") as output:
            output.write(b"corrupted")
        with self.assertRaisesRegex(ValueError, "checksum or size"):
            create_manifest(self.dist, self.metadata)

    def test_mixed_upstream_commits_are_rejected(self):
        self.all_packages()
        filename = self.dist / "ipatool-nightly-linux-arm64.json"
        metadata = json.loads(filename.read_text())
        metadata["upstream_commit"] = "b" * 40
        filename.write_text(json.dumps(metadata))
        with self.assertRaisesRegex(ValueError, "upstream_commit"):
            create_manifest(self.dist, self.metadata)

    def test_missing_platform_is_rejected(self):
        self.package("macos-amd64")
        with self.assertRaises(FileNotFoundError):
            create_manifest(self.dist, self.metadata)

    def test_incorrect_checksum_sidecar_is_rejected(self):
        self.all_packages()
        (self.dist / "ipatool-nightly-linux-amd64.tar.gz.sha256sum").write_text("wrong")
        with self.assertRaisesRegex(ValueError, "sidecar"):
            create_manifest(self.dist, self.metadata)

    def test_packaging_is_reproducible_for_identical_inputs(self):
        first = self.package("macos-amd64")
        second = self.package("macos-amd64")
        self.assertEqual(first["sha256"], second["sha256"])


if __name__ == "__main__":
    unittest.main()
