# ipatool nightly builds

[![Nightly builds](https://github.com/a23bc/ipatool-nightly/actions/workflows/nightly.yml/badge.svg)](https://github.com/a23bc/ipatool-nightly/actions/workflows/nightly.yml)

Unofficial nightly builds of the **ipatool command-line engine** from
[majd/ipatool](https://github.com/majd/ipatool). This repository maintains build
automation, not a fork of the engine source. Each run resolves upstream `main` to
one full commit SHA and builds that same commit for every platform.

Updates are checked daily at **03:17 Asia/Shanghai (19:17 UTC)**. GitHub schedules
may start late. If upstream main and the build recipe match the last successfully
published nightly, compilation and publication are skipped; the version number
and existing downloads stay unchanged. Build-script, workflow or test changes
on main always trigger a rebuild. Manual dispatch checks for changes by default;
select **force** in Run workflow to rebuild the same source explicitly.
Only a run with passing upstream Go tests and all six platform builds updates the rolling
[nightly prerelease](https://github.com/a23bc/ipatool-nightly/releases/tag/nightly).

The published manifest records a fingerprint of the workflow, scripts and tests.
This also retries a failed build-script update even when upstream has not changed.
Failed attempts never replace the comparison baseline; API failures fail the check
instead of being reported as no change. Documentation-only edits do not rebuild.

## Downloads

| Platform | Direct tar.gz |
| --- | --- |
| macOS Intel / x64 | [macos-amd64](https://github.com/a23bc/ipatool-nightly/releases/download/nightly/ipatool-nightly-macos-amd64.tar.gz) |
| macOS Apple Silicon | [macos-arm64](https://github.com/a23bc/ipatool-nightly/releases/download/nightly/ipatool-nightly-macos-arm64.tar.gz) |
| Linux x64 | [linux-amd64](https://github.com/a23bc/ipatool-nightly/releases/download/nightly/ipatool-nightly-linux-amd64.tar.gz) |
| Linux ARM64 | [linux-arm64](https://github.com/a23bc/ipatool-nightly/releases/download/nightly/ipatool-nightly-linux-arm64.tar.gz) |
| Windows x64 | [windows-amd64](https://github.com/a23bc/ipatool-nightly/releases/download/nightly/ipatool-nightly-windows-amd64.tar.gz) |
| Windows ARM64 | [windows-arm64](https://github.com/a23bc/ipatool-nightly/releases/download/nightly/ipatool-nightly-windows-arm64.tar.gz) |

For **nightly.link ZIPs**, use the six run-specific links in the
[latest nightly release notes](https://github.com/a23bc/ipatool-nightly/releases/tag/nightly).
Workflow/branch latest-success links are intentionally not used: a successful
no-change check has no build artifacts, and nightly.link does not include manual
dispatches in that lookup. Run-specific links always identify the published build.

The nightly.link ZIP wraps the tarball, SHA-256 sidecar and platform metadata.
Actions artifacts are retained for 90 days; nightly.link cannot serve expired
artifacts. Release downloads persist independently of artifact retention. The
first successful build must finish before these links become available.

Each tarball contains:

```text
bin/ipatool          # bin/ipatool.exe on Windows
LICENSE             # original upstream MIT license
build-info.json     # full upstream/build commits, version and workflow URL
```

The release also includes `<archive>.sha256sum`, `SHA256SUMS`, and
[manifest.json](https://github.com/a23bc/ipatool-nightly/releases/download/nightly/manifest.json).
The manifest records the exact engine version, source commit, workflow run,
platforms, download URLs and digests. Compare the full source/build identity
when checking nightly updates: semantic-version build metadata alone is not enough.
Rolling assets update in place; a checksum mismatch during publication should
cause a retry, never bypass verification.

## Verify and run on macOS Intel

```bash
mkdir ipatool-nightly-test
cd ipatool-nightly-test
curl -fLO https://github.com/a23bc/ipatool-nightly/releases/download/nightly/ipatool-nightly-macos-amd64.tar.gz
curl -fLO https://github.com/a23bc/ipatool-nightly/releases/download/nightly/ipatool-nightly-macos-amd64.tar.gz.sha256sum
shasum -a 256 -c ipatool-nightly-macos-amd64.tar.gz.sha256sum
tar -xzf ipatool-nightly-macos-amd64.tar.gz
./bin/ipatool --version
```

Select the appropriate archive for other platforms. macOS builds are ad-hoc
signed, **not Developer ID signed or notarized**. Use an existing authorized Apple
account for local testing. CI never needs, stores or uploads Apple credentials.

For IPATool GUI, select the extracted `bin/ipatool` (`bin/ipatool.exe` on Windows)
as the custom engine path. Keep the stable engine available for rollback. This
repository builds the engine; a GUI update-channel switch is separate work.
Clear the custom engine path to return to the existing managed stable engine.

## Validation

- Go is selected from the pinned upstream commit's `go.mod`.
- Dependencies are checked with `go mod verify`.
- Upstream `go generate ./...` and `go test -timeout 20m ./...` run on macOS Intel.
- macOS Intel/ARM, Linux x64/ARM and Windows x64 execute `--version` and command
  `--help` smoke tests on native runners. Windows ARM64 is cross-built on Windows
  x64; CI does not execute that target natively.
- Packaging checks reject missing platforms, mixed commits and invalid checksums.
- CI does **not** validate authenticated App Store operations. Login recovery,
  search, version history and real downloads need a separate local smoke test.
- Actions are pinned to commit SHAs. Build jobs are read-only; only the final
  publish job can write release assets.

Run the packaging checks with Python 3; no third-party dependencies are needed:

```bash
python3 -m unittest discover -s tests -v
```

The automation is MIT licensed. Engine archives include the original upstream
MIT license and attribution. These are unofficial experimental builds.

See the [local smoke-test results](docs/smoke-test-2026-11-29.md) for verified
App Store behavior and the remaining macOS download limitation.
