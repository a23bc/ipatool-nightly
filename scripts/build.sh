#!/usr/bin/env bash
set -euo pipefail

: "${TARGET:?}" "${GOOS:?}" "${GOARCH:?}" "${VERSION:?}" "${UPSTREAM_SHA:?}"
: "${BUILD_CHANNEL:?}"
root=$(pwd)
if command -v python3 >/dev/null 2>&1; then python=python3; else python=python; fi
test "$(git -C upstream rev-parse HEAD)" = "$UPSTREAM_SHA"
if [[ "${NATIVE_SMOKE:-true}" == true ]]; then
  test "$(go env GOHOSTOS)" = "$GOOS"
  test "$(go env GOHOSTARCH)" = "$GOARCH"
fi
mkdir -p .work
if [[ "$BUILD_CHANNEL" == nightly-patch || "$BUILD_CHANNEL" == stable-patch ]]; then
  "$python" scripts/apply_gui_session.py upstream
elif [[ "$BUILD_CHANNEL" != nightly ]]; then
  printf 'Unknown build channel: %s\n' "$BUILD_CHANNEL" >&2
  exit 1
fi
extension=""
if [[ "$GOOS" == windows ]]; then extension=.exe; fi
binary="$root/.work/ipatool$extension"
if [[ "$GOOS" == darwin ]]; then
  export CGO_CFLAGS="-mmacosx-version-min=10.15"
  export CGO_LDFLAGS="-mmacosx-version-min=10.15"
fi
(
  cd upstream
  go mod download
  go mod verify
  go build -trimpath -ldflags="-s -w -X github.com/majd/ipatool/v2/cmd.version=$VERSION" -o "$binary" .
)
if [[ "$GOOS" == darwin ]]; then
  codesign --force --sign - "$binary"
  codesign --verify --strict "$binary"
fi
if [[ "${NATIVE_SMOKE:-true}" == true ]]; then
  "$binary" --version | grep -F -- "$VERSION"
  if [[ "$BUILD_CHANNEL" != nightly ]]; then
    "$binary" --help | grep -F -- '--gui-encrypted-session-v1'
    "$binary" get-version-metadata-batch --help | grep -F -- '--concurrency'
    "$binary" get-version-metadata-pool --help | grep -F -- '--concurrency'
  elif "$binary" --help | grep -qF -- '--gui-encrypted-session-v1'; then
    printf 'Ordinary Nightly unexpectedly contains the GUI patch\n' >&2
    exit 1
  fi
  for command in auth search download purchase list-purchases list-versions get-version-metadata; do
    "$binary" "$command" --help >/dev/null
  done
else
  printf 'Cross-built %s; native execution is unavailable on this runner.\n' "$TARGET"
fi
"$python" scripts/package.py --binary "$binary" --license upstream/LICENSE \
  --metadata metadata/build.json --target "$TARGET" --go-version "$(go version)"
