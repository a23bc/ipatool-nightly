"""Resolve upstream main once so every platform builds exactly the same code."""

import datetime as dt
import json
import os
from pathlib import Path
import re

from check_updates import UPSTREAM, api, build_decision, published_manifest, recipe_digest
from channels import GUI_PATCH, is_patched, validate_channel


def stable_release():
    release = api(f"repos/{UPSTREAM}/releases/latest")
    tag = release["tag_name"]
    if release.get("prerelease") or release.get("draft") or not re.fullmatch(r"v?[0-9]+\.[0-9]+\.[0-9]+", tag):
        raise ValueError("Unexpected upstream stable release")
    return tag


def main():
    upstream = UPSTREAM
    channel = validate_channel(os.environ.get("BUILD_CHANNEL", "nightly"))
    tag = stable_release() if channel == "stable-patch" else None
    upstream_ref = tag or "main"
    commit = api(f"repos/{upstream}/commits/{'tags/' + tag if tag else 'main'}")
    sha = commit["sha"]
    if not re.fullmatch(r"[0-9a-f]{40}", sha):
        raise ValueError("Unexpected upstream commit SHA")
    repository = os.environ["GITHUB_REPOSITORY"]
    recipe = recipe_digest(Path(__file__).resolve().parents[1])
    force = os.environ.get("FORCE_REBUILD", "false")
    if force not in ("true", "false"):
        raise ValueError("Unexpected force-rebuild value")
    if force == "true" or os.environ["GITHUB_EVENT_NAME"] == "push":
        should_build, reason = True, "Rebuilding after build-script changes or an explicit force request."
    else:
        should_build, reason = build_decision(
            sha, recipe, published_manifest(repository, channel), repository, channel, upstream_ref
        )
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        output.write(f"sha={sha}\nshould_build={str(should_build).lower()}\n")
    summary = (
        f"## {channel} build decision\n\n{reason}\n\n"
        f"Upstream commit: {sha}\n\nBuild recipe: {recipe}\n\n"
        + ("Full build requested.\n" if should_build else "Skipped compilation and publication; existing downloads are unchanged.\n")
    )
    if os.environ.get("GITHUB_STEP_SUMMARY"):
        with open(os.environ["GITHUB_STEP_SUMMARY"], "a") as output:
            output.write(summary)
    print(reason)
    if not should_build:
        return
    tag = tag or stable_release()
    now = dt.datetime.now(dt.timezone.utc)
    number = os.environ["GITHUB_RUN_NUMBER"]
    attempt = os.environ["GITHUB_RUN_ATTEMPT"]
    if not number.isdigit() or not attempt.isdigit():
        raise ValueError("Unexpected workflow run identity")
    version = f"{tag.lstrip('v')}-{channel}.{now:%Y%m%d}.{number}.{attempt}+{sha[:12]}"
    run_id = os.environ["GITHUB_RUN_ID"]
    metadata = {
        "schema_version": 1,
        "channel": channel,
        "version": version,
        "upstream_repository": upstream,
        "upstream_ref": upstream_ref,
        "upstream_commit": sha,
        "upstream_url": f"https://github.com/{upstream}/commit/{sha}",
        "source_date_epoch": int(dt.datetime.fromisoformat(
            commit["commit"]["committer"]["date"].replace("Z", "+00:00")
        ).timestamp()),
        "built_at": now.isoformat().replace("+00:00", "Z"),
        "build_repository": repository,
        "build_commit": os.environ["GITHUB_SHA"],
        "build_recipe_sha256": recipe,
        "source_patches": [GUI_PATCH] if is_patched(channel) else [],
        "gui_session_protocol": int(is_patched(channel)),
        "workflow_run_id": run_id,
        "workflow_run_attempt": int(attempt),
        "workflow_run_url": f"https://github.com/{repository}/actions/runs/{run_id}",
    }
    Path("metadata").mkdir(exist_ok=True)
    Path("metadata/build.json").write_text(json.dumps(metadata, indent=2) + "\n")
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        output.write(f"version={version}\n")
    print(f"Building {upstream}@{sha} as {version}")


if __name__ == "__main__":
    main()
