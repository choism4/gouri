#!/usr/bin/env bash
set -euo pipefail

# Binary size and linker DCE regression guard for Gouri desktop builds.
# Ensures starter binaries do not regress by linking reflect.Type.Method /
# reflect.Value.Method or unexpectedly inflating stripped release footprints.

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

# Default budget in bytes (17.5 MiB = 18,350,080 B; down from ~20.4 MiB before DCE fix).
MAX_STARTER_BYTES="${GOURI_MAX_STARTER_BYTES:-18350080}"
MAX_SMOKE_BYTES="${GOURI_MAX_SMOKE_BYTES:-19398656}"

WORK_TMP="$(mktemp -d "${TMPDIR:-/tmp}/gouri-size-budget.XXXXXX")"
trap 'rm -rf "$WORK_TMP"' EXIT

file_bytes() {
  python3 -c 'import os, sys; print(os.path.getsize(sys.argv[1]))' "$1"
}

check_target() {
  local name="$1"
  local pkg="$2"
  local limit="$3"

  local stripped="$WORK_TMP/${name}_stripped"
  local symbols="$WORK_TMP/${name}_sym"

  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$stripped" "$pkg"
  CGO_ENABLED=0 go build -trimpath -o "$symbols" "$pkg"

  local bytes
  bytes="$(file_bytes "$stripped")"
  local mib
  mib="$(python3 -c "print(f'{int($bytes)/1048576:.2f}')")"
  local limit_mib
  limit_mib="$(python3 -c "print(f'{int($limit)/1048576:.2f}')")"

  echo "[$name] stripped=${bytes} B (${mib} MiB), budget=${limit} B (${limit_mib} MiB)"

  if (( bytes > limit )); then
    echo "FAIL: $name binary (${mib} MiB) exceeds budget (${limit_mib} MiB)" >&2
    exit 1
  fi

  local forbidden
  forbidden="$(go tool nm "$symbols" | grep -E 'reflect\.\(\*(rtype|interfaceType|Value)\)\.Method(ByName)?$|reflect\.Value\.Method(ByName)?$' || true)"
  if [[ -n "$forbidden" ]]; then
    echo "FAIL: $name links reflect.Method/MethodByName (disables Go linker DCE):" >&2
    echo "$forbidden" >&2
    exit 1
  fi
  echo "[$name] PASS: zero reflect.Method/MethodByName symbols linked."
}

check_target "gouri-starter" "./benchmarks/repro/gouri-starter" "$MAX_STARTER_BYTES"
check_target "hello-world" "./examples/hello-world" "$MAX_STARTER_BYTES"
check_target "smoke-app" "./examples/smoke-app" "$MAX_SMOKE_BYTES"
echo "PASS: Binary size & DCE budget checks passed."
