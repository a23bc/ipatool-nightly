"""Resolve upstream main once so every platform builds exactly the same code."""

import datetime as dt
import json
import os
from pathlib import Path
import re
import subprocess


def api(endpoint):
    return json.loads(subprocess.check_output(["gh", "api", endpoint], text=True))


def main():
    upstream = "majd/ipatool"
    commit = api(f"repos/{upstream}/commits/main")
    sha = commit["sha"]
    if not re.fullmatch(r"[0-9a-f]{40}", sha):
        raise ValueError("Unexpected upstream commit SHA")
    tag = api(f"repos/{upstream}/releases/latest")["tag_name"]
    if not re.fullmatch(r"v?[0-9]+\.[0-9]+\.[0-9]+", tag):
        raise ValueError("Unexpected upstream stable version")
    now = dt.datetime.now(dt.timezone.utc)
    number = os.environ["GITHUB_RUN_NUMBER"]
    attempt = os.environ["GITHUB_RUN_ATTEMPT"]
    if not number.isdigit() or not attempt.isdigit():
        raise ValueError("Unexpected workflow run identity")
    version = f"{tag.lstrip('v')}-nightly.{now:%Y%m%d}.{number}.{attempt}+{sha[:12]}"
    repository = os.environ["GITHUB_REPOSITORY"]
    run_id = os.environ["GITHUB_RUN_ID"]
    metadata = {
        "schema_version": 1,
        "channel": "nightly",
        "version": version,
        "upstream_repository": upstream,
        "upstream_ref": "main",
        "upstream_commit": sha,
        "upstream_url": f"https://github.com/{upstream}/commit/{sha}",
        "source_date_epoch": int(dt.datetime.fromisoformat(
            commit["commit"]["committer"]["date"].replace("Z", "+00:00")
        ).timestamp()),
        "built_at": now.isoformat().replace("+00:00", "Z"),
        "build_repository": repository,
        "build_commit": os.environ["GITHUB_SHA"],
        "workflow_run_id": run_id,
        "workflow_run_attempt": int(attempt),
        "workflow_run_url": f"https://github.com/{repository}/actions/runs/{run_id}",
    }
    Path("metadata").mkdir(exist_ok=True)
    Path("metadata/build.json").write_text(json.dumps(metadata, indent=2) + "\n")
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        output.write(f"sha={sha}\nversion={version}\n")
    print(f"Building {upstream}@{sha} as {version}")


if __name__ == "__main__":
    main()
