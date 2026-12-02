"""Decide whether the last successfully published nightly needs rebuilding."""

import hashlib
import json
from pathlib import Path
import re
import subprocess
from channels import GUI_PATCH, is_patched, validate_channel

UPSTREAM = "majd/ipatool"


def api(endpoint, *, allow_missing=False, accept="application/vnd.github+json"):
    result = subprocess.run(
        ["gh", "api", "--include", "-H", f"Accept: {accept}", endpoint],
        capture_output=True, text=True, timeout=60, check=False,
    )
    headers, separator, body = result.stdout.partition("\n\n")
    status = re.match(r"HTTP/\S+\s+(\d{3})\b", headers)
    if not separator or not status:
        raise RuntimeError(f"Cannot read GitHub API response for {endpoint}")
    status = int(status[1])
    if status == 404 and allow_missing:
        return None
    if result.returncode or status != 200:
        raise RuntimeError(f"GitHub API request failed with HTTP {status}: {endpoint}")
    return json.loads(body)


def recipe_digest(root):
    root = Path(root)
    files = list((root / ".github/workflows").glob("*.yml"))
    files.extend((root / ".github/workflows").glob("*.yaml"))
    for directory in ("scripts", "tests", "patches"):
        files.extend(path for path in (root / directory).rglob("*")
                     if path.is_file() and "__pycache__" not in path.parts
                     and path.suffix != ".pyc")
    digest = hashlib.sha256()
    for path in sorted(files):
        name = path.relative_to(root).as_posix().encode()
        data = path.read_bytes()
        digest.update(name + b"\0" + str(len(data)).encode() + b"\0" + data)
    return digest.hexdigest()


def published_manifest(repository, channel="nightly"):
    validate_channel(channel)
    release = api(f"repos/{repository}/releases/tags/{channel}", allow_missing=True)
    if release is None:
        return None
    if release.get("draft") or release.get("prerelease") != (channel != "stable-patch"):
        raise ValueError(f"Unexpected published release state for {channel}")
    assets = [asset for asset in release["assets"] if asset["name"] == "manifest.json"]
    if not assets:
        return None
    if len(assets) != 1 or type(assets[0].get("id")) is not int or assets[0]["id"] <= 0:
        raise ValueError("Unexpected nightly manifest asset")
    return api(
        f"repos/{repository}/releases/assets/{assets[0]['id']}",
        accept="application/octet-stream",
    )


def build_decision(sha, recipe, manifest, repository, channel="nightly", upstream_ref="main"):
    validate_channel(channel)
    if manifest is None:
        return True, f"No published {channel} manifest exists yet."
    expected = {
        "schema_version": 1, "channel": channel, "build_repository": repository,
        "upstream_repository": UPSTREAM,
    }
    if not isinstance(manifest, dict) or any(manifest.get(k) != v for k, v in expected.items()):
        raise ValueError("Unexpected published channel identity")
    previous_ref = manifest.get("upstream_ref")
    if not isinstance(previous_ref, str) or not re.fullmatch(r"main|v?[0-9]+\.[0-9]+\.[0-9]+", previous_ref):
        raise ValueError("Unexpected published upstream reference")
    if previous_ref != upstream_ref:
        return True, "The upstream release reference has changed."
    patches = [GUI_PATCH] if is_patched(channel) else []
    if manifest.get("source_patches", []) != patches or manifest.get("gui_session_protocol", 0) != int(is_patched(channel)):
        return True, "The channel's patch capabilities have changed."
    if not isinstance(manifest.get("upstream_commit"), str) or not re.fullmatch(
        r"[0-9a-f]{40}", manifest["upstream_commit"]
    ):
        raise ValueError("Unexpected published upstream SHA")
    previous_recipe = manifest.get("build_recipe_sha256")
    if previous_recipe is not None and (
        not isinstance(previous_recipe, str) or not re.fullmatch(r"[0-9a-f]{64}", previous_recipe)
    ):
        raise ValueError("Unexpected published build recipe fingerprint")
    if manifest["upstream_commit"] != sha:
        return True, f"Upstream {upstream_ref} has changed since the last published {channel}."
    if previous_recipe != recipe:
        return True, "The build recipe has changed or has no recorded fingerprint yet."
    run_id = str(manifest.get("workflow_run_id", ""))
    if not re.fullmatch(r"[0-9]+", run_id):
        raise ValueError("Unexpected published workflow run ID")
    run = api(f"repos/{repository}/actions/runs/{run_id}")
    if run.get("status") != "completed" or run.get("conclusion") != "success":
        return True, "The published manifest does not belong to a successful completed run."
    return False, f"Upstream {upstream_ref} and the build recipe match the last successful {channel}."
