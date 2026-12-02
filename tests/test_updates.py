import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from check_updates import api, build_decision, published_manifest, recipe_digest
import resolve

REPOSITORY = "example/ipatool-nightly"
SHA = "a" * 40
RECIPE = "c" * 64


def manifest(**changes):
    return {
        "schema_version": 1, "channel": "nightly",
        "upstream_repository": "majd/ipatool", "upstream_ref": "main",
        "upstream_commit": SHA, "build_recipe_sha256": RECIPE,
        "build_repository": REPOSITORY, "workflow_run_id": "123",
        **changes,
    }


class DecisionTests(unittest.TestCase):
    def test_unchanged_upstream_and_recipe_skip_after_successful_publication(self):
        with patch("check_updates.api", return_value={"status": "completed", "conclusion": "success"}) as request:
            self.assertFalse(build_decision(SHA, RECIPE, manifest(), REPOSITORY)[0])
            request.assert_called_once_with(f"repos/{REPOSITORY}/actions/runs/123")

    def test_new_upstream_builds_even_after_a_previous_unsuccessful_attempt(self):
        with patch("check_updates.api") as request:
            self.assertTrue(build_decision("b" * 40, RECIPE, manifest(), REPOSITORY)[0])
            request.assert_not_called()

    def test_recipe_changes_retry_even_if_the_upstream_commit_is_unchanged(self):
        self.assertTrue(build_decision(SHA, "d" * 64, manifest(), REPOSITORY)[0])

    def test_first_build_and_legacy_manifest_without_a_recipe_build_once(self):
        self.assertTrue(build_decision(SHA, RECIPE, None, REPOSITORY)[0])
        previous = manifest()
        del previous["build_recipe_sha256"]
        self.assertTrue(build_decision(SHA, RECIPE, previous, REPOSITORY)[0])

    def test_incomplete_or_failed_publication_never_suppresses_a_retry(self):
        for status, conclusion in (("completed", "failure"), ("completed", "cancelled"), ("in_progress", None)):
            with self.subTest(status=status, conclusion=conclusion), patch(
                "check_updates.api", return_value={"status": status, "conclusion": conclusion},
            ):
                self.assertTrue(build_decision(SHA, RECIPE, manifest(), REPOSITORY)[0])

    def test_malformed_or_foreign_manifest_is_an_error_instead_of_a_skip(self):
        for previous in ([], manifest(build_repository="other/repo"), manifest(upstream_commit="bad"),
                         manifest(build_recipe_sha256="bad"), manifest(workflow_run_id="bad")):
            with self.subTest(manifest=previous), self.assertRaises(ValueError):
                build_decision(SHA, RECIPE, previous, REPOSITORY)

    def test_only_build_inputs_affect_the_recipe_fingerprint(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / ".github/workflows").mkdir(parents=True)
            (root / ".github/workflows/nightly.yml").write_text("workflow")
            (root / "scripts/__pycache__").mkdir(parents=True)
            (root / "tests").mkdir()
            script = root / "scripts/build.sh"
            script.write_text("build")
            original = recipe_digest(root)
            (root / "README.md").write_text("documentation only")
            (root / "scripts/__pycache__/compiled.pyc").write_bytes(b"compiled")
            self.assertEqual(recipe_digest(root), original)
            script.write_text("new compiler options")
            self.assertNotEqual(recipe_digest(root), original)
            script.write_text("build")
            (root / "tests/new_test.py").write_text("test")
            self.assertNotEqual(recipe_digest(root), original)


class ApiTests(unittest.TestCase):
    def response(self, status, data, returncode=0):
        return SimpleNamespace(returncode=returncode, stdout=f"HTTP/2.0 {status} OK\nContent-Type: application/json\n\n" + json.dumps(data))

    def test_json_response_and_manifest_download_accept_header(self):
        with patch("check_updates.subprocess.run", return_value=self.response(200, {"ok": True})) as run:
            self.assertEqual(api("repos/example/asset", accept="application/octet-stream"), {"ok": True})
            self.assertIn("Accept: application/octet-stream", run.call_args.args[0])

    def test_only_expected_404_is_treated_as_missing(self):
        with patch("check_updates.subprocess.run", return_value=self.response(404, {}, 1)):
            self.assertIsNone(api("missing", allow_missing=True))
            with self.assertRaises(RuntimeError):
                api("missing")

    def test_auth_rate_limit_server_and_network_errors_are_not_no_update(self):
        for status in (401, 403, 429, 500):
            with self.subTest(status=status), patch("check_updates.subprocess.run", return_value=self.response(status, {}, 1)):
                with self.assertRaises(RuntimeError):
                    api("endpoint", allow_missing=True)
        with patch("check_updates.subprocess.run", side_effect=subprocess.TimeoutExpired("gh", 60)):
            with self.assertRaises(subprocess.TimeoutExpired):
                api("endpoint", allow_missing=True)

    def test_invalid_response_is_not_a_successful_check(self):
        with patch("check_updates.subprocess.run", return_value=SimpleNamespace(returncode=1, stdout="")):
            with self.assertRaises(RuntimeError):
                api("endpoint", allow_missing=True)

    def test_release_manifest_is_loaded_by_asset_id(self):
        release = {"draft": False, "prerelease": True, "assets": [{"name": "manifest.json", "id": 456}]}
        with patch("check_updates.api", side_effect=[release, manifest()]) as request:
            self.assertEqual(published_manifest(REPOSITORY), manifest())
            self.assertEqual(request.call_args.args, (f"repos/{REPOSITORY}/releases/assets/456",))
            self.assertEqual(request.call_args.kwargs, {"accept": "application/octet-stream"})

    def test_absent_release_or_manifest_allows_initial_build(self):
        for release in (None, {"draft": False, "prerelease": True, "assets": []}):
            with patch("check_updates.api", return_value=release):
                self.assertIsNone(published_manifest(REPOSITORY))

    def test_draft_releases_cannot_be_used_as_published_state(self):
        with patch("check_updates.api", return_value={"draft": True, "prerelease": True, "assets": []}):
            with self.assertRaises(ValueError):
                published_manifest(REPOSITORY)


class ResolveTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        previous = Path.cwd()
        os.chdir(self.root)
        self.addCleanup(os.chdir, previous)
        environment = patch.dict(os.environ, {
            "GITHUB_REPOSITORY": REPOSITORY, "GITHUB_EVENT_NAME": "schedule",
            "GITHUB_OUTPUT": str(self.root / "output"),
            "GITHUB_STEP_SUMMARY": str(self.root / "summary"),
            "GITHUB_RUN_NUMBER": "5", "GITHUB_RUN_ATTEMPT": "1",
            "GITHUB_RUN_ID": "456", "GITHUB_SHA": "e" * 40,
            "FORCE_REBUILD": "false", "BUILD_CHANNEL": "nightly",
        })
        environment.start()
        self.addCleanup(environment.stop)
        self.request = patch("resolve.api", side_effect=[
            {"sha": SHA, "commit": {"committer": {"date": "2026-11-29T00:00:00Z"}}},
            {"tag_name": "v2.8.1"},
        ]).start()
        self.addCleanup(patch.stopall)
        patch("resolve.recipe_digest", return_value=RECIPE).start()

    def test_skip_does_not_generate_new_version_metadata_or_query_stable_release(self):
        with patch("resolve.published_manifest", return_value=manifest()), patch(
            "resolve.build_decision", return_value=(False, "Unchanged"),
        ):
            resolve.main()
        self.assertEqual(self.request.call_count, 1)
        self.assertFalse((self.root / "metadata").exists())
        self.assertIn("should_build=false", (self.root / "output").read_text())
        self.assertNotIn("version=", (self.root / "output").read_text())
        self.assertIn("Skipped compilation and publication", (self.root / "summary").read_text())

    def test_changed_upstream_generates_metadata_with_recipe_fingerprint(self):
        with patch("resolve.published_manifest", return_value=manifest(upstream_commit="b" * 40)):
            resolve.main()
        metadata = json.loads((self.root / "metadata/build.json").read_text())
        self.assertEqual(metadata["upstream_commit"], SHA)
        self.assertEqual(metadata["build_recipe_sha256"], RECIPE)
        self.assertIn("should_build=true", (self.root / "output").read_text())

    def test_build_script_push_or_manual_force_always_rebuilds(self):
        for event, force in (("push", "false"), ("workflow_dispatch", "true")):
            self.request.side_effect = [
                {"sha": SHA, "commit": {"committer": {"date": "2026-11-29T00:00:00Z"}}},
                {"tag_name": "v2.8.1"},
            ]
            with self.subTest(event=event), patch.dict(os.environ, {"GITHUB_EVENT_NAME": event, "FORCE_REBUILD": force}), patch(
                "resolve.published_manifest",
            ) as previous:
                resolve.main()
                previous.assert_not_called()
                self.assertTrue((self.root / "metadata/build.json").exists())

    def test_comparison_error_fails_instead_of_reporting_no_change(self):
        with patch("resolve.published_manifest", side_effect=RuntimeError("HTTP 500")):
            with self.assertRaises(RuntimeError):
                resolve.main()
        self.assertFalse((self.root / "output").exists())


if __name__ == "__main__":
    unittest.main()
