# Local smoke test — 2026-11-29

Test date uses Asia/Shanghai. The version date uses UTC.

- Engine: `2.8.1-nightly.20261128.2.1+3b02b4c55576`.
- Source: upstream `majd/ipatool` main commit
  [`3b02b4c55576562f2a55284cda9db9a4411d3067`](https://github.com/majd/ipatool/commit/3b02b4c55576562f2a55284cda9db9a4411d3067).
- [Build run](https://github.com/a23bc/ipatool-nightly/actions/runs/46186722821).
- Local target: macOS Intel (`darwin/amd64`), using the actual CI artifact.
- Integration target: IPATool GUI 0.3.3, existing authorized account. No new app
  licenses were acquired and no credentials or downloaded apps were uploaded.

## Results

| Check | Result |
| --- | --- |
| Download the run's Intel artifact through nightly.link | Passed, HTTP 200 |
| Download through nightly.link's latest-successful main link | Passed, HTTP 200; same artifact digest |
| Anonymous release download and checksum/manifest verification | Passed, HTTP 200; same tarball as the tested artifact |
| Upstream Go tests and all six CI builds | Passed |
| Outer artifact digest versus GitHub API | Passed, SHA-256 matched |
| Inner tarball digest versus its sidecar and metadata | Passed |
| Native executable architecture | Passed, Mach-O x86_64 |
| Ad-hoc code-signature verification | Passed |
| Reported engine version and source commit | Matched the build metadata |
| Existing login recovery | Passed; account identity matched locally |
| iPhone search for LocalSend | Passed |
| iPhone search for WO Mic | Passed |
| WO Mic version history | Passed, 6 version identifiers |
| WO Mic download without acquiring a license | Passed |
| IPA ZIP integrity, application payload and bundle ID | Passed |
| GUI custom-engine detection | Passed; recognized the nightly engine |
| GUI search for LocalSend | Passed; actual results were displayed |
| Existing stable executable and download queue | Preserved |
| macOS search for The Unarchiver | Passed |
| The Unarchiver macOS version history | Failed, external version ID missing |
| The Unarchiver macOS download | Failed before transfer, external version ID missing |

## Remaining limitation

The storefront-discovery failure seen with stable 2.8.1 did not recur in these
searches or the iOS version-history/download test. The macOS test reached a
different error from the unmodified upstream engine:

```text
macOS purchase configuration has no external version id for the requested app
```

This is a partial business-function pass, not a claim that all App Store
operations work. The macOS download path needs further upstream investigation.

Only the Intel build received local authenticated testing. CI startup/help
checks on other targets are not authenticated App Store tests. Windows ARM64 is
cross-built and has no native execution test.
