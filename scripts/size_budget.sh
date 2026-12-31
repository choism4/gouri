#!/usr/bin/env bash
set -euo pipefail

# Binary size and linker DCE regression guard for Gouri desktop builds.
# Fails when gouri-starter, smoke-app, a gouri init app, or migrated fixture
# apps exceed their stripped release budgets, link reflect.Method /
# reflect.MethodByName, or link non-init crypto/tls functions on macOS/Windows.

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

TARGET_OS="${GOOS:-$(go env GOOS)}"
TARGET_ARCH="${GOARCH:-$(go env GOARCH)}"
TARGET="${TARGET_OS}/${TARGET_ARCH}"

# Default budgets in bytes (~3% above measured stripped release builds).
case "$TARGET" in
  darwin/arm64)
    DEFAULT_STARTER_BYTES=15693000
    DEFAULT_SMOKE_BYTES=17949000
    DEFAULT_INIT_BYTES=16013000
    DEFAULT_MIG_LEGACY_BYTES=16012000
    DEFAULT_MIG_SETUP_BYTES=16150000
    ;;
  darwin/amd64)
    DEFAULT_STARTER_BYTES=16631000
    DEFAULT_SMOKE_BYTES=19089000
    DEFAULT_INIT_BYTES=17000000
    DEFAULT_MIG_LEGACY_BYTES=17000000
    DEFAULT_MIG_SETUP_BYTES=17150000
    ;;
  linux/amd64)
    DEFAULT_STARTER_BYTES=17518000
    DEFAULT_SMOKE_BYTES=18361000
    DEFAULT_INIT_BYTES=17838000
    DEFAULT_MIG_LEGACY_BYTES=17826000
    DEFAULT_MIG_SETUP_BYTES=17961000
    ;;
  windows/amd64)
    DEFAULT_STARTER_BYTES=17215000
    DEFAULT_SMOKE_BYTES=19650000
    DEFAULT_INIT_BYTES=17576000
    DEFAULT_MIG_LEGACY_BYTES=17565000
    DEFAULT_MIG_SETUP_BYTES=17696000
    ;;
  *)
    DEFAULT_STARTER_BYTES=17518000
    DEFAULT_SMOKE_BYTES=19650000
    DEFAULT_INIT_BYTES=17838000
    DEFAULT_MIG_LEGACY_BYTES=17826000
    DEFAULT_MIG_SETUP_BYTES=17961000
    ;;
esac

MAX_STARTER_BYTES="${GOURI_MAX_STARTER_BYTES:-$DEFAULT_STARTER_BYTES}"
MAX_SMOKE_BYTES="${GOURI_MAX_SMOKE_BYTES:-$DEFAULT_SMOKE_BYTES}"
MAX_INIT_BYTES="${GOURI_MAX_INIT_BYTES:-$DEFAULT_INIT_BYTES}"
MAX_MIG_LEGACY_BYTES="${GOURI_MAX_MIG_LEGACY_BYTES:-$DEFAULT_MIG_LEGACY_BYTES}"
MAX_MIG_SETUP_BYTES="${GOURI_MAX_MIG_SETUP_BYTES:-$DEFAULT_MIG_SETUP_BYTES}"

PROD_LDFLAGS='-s -w -X github.com/choism4/gouri/internal/buildmode.production=1'

WORK_TMP="$(mktemp -d "${TMPDIR:-/tmp}/gouri-size-budget.XXXXXX")"
trap 'rm -rf "$WORK_TMP"' EXIT

file_bytes() {
  python3 -c 'import os, sys; print(os.path.getsize(sys.argv[1]))' "$1"
}

verify_binary() {
  local name="$1"
  local stripped="$2"
  local symbols="$3"
  local limit="$4"
  local check_no_tls="$5"

  local bytes
  bytes="$(file_bytes "$stripped")"
  local mib
  mib="$(python3 -c "print(f'{int($bytes)/1048576:.2f}')")"
  local limit_mib
  limit_mib="$(python3 -c "print(f'{int($limit)/1048576:.2f}')")"

  echo "[$name $TARGET] stripped=${bytes} B (${mib} MiB), budget=${limit} B (${limit_mib} MiB)"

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
  echo "[$name $TARGET] PASS: zero reflect.Method/MethodByName symbols linked."

  if [[ "$check_no_tls" == "true" ]]; then
    # Go 1.26.12's crypto/tls.init calls crypto/tls.policySetting; ignore those
    # init-only symbols so any real TLS usage (Dial, Config, Conn, etc.) fails.
    local tls_funcs
    tls_funcs="$(go tool nm "$symbols" | grep -E ' [Tt] crypto/tls\.' | grep -vE ' crypto/tls\.(init|policySetting)$' || true)"
    if [[ -n "$tls_funcs" ]]; then
      echo "FAIL: $name links crypto/tls functions on $TARGET:" >&2
      echo "$tls_funcs" | head -n 20 >&2
      exit 1
    fi
    echo "[$name $TARGET] PASS: zero non-init crypto/tls functions linked."
  fi
}

check_target() {
  local name="$1"
  local pkg="$2"
  local limit="$3"
  local check_no_tls="$4"
  local ext=""
  if [[ "$TARGET_OS" == "windows" ]]; then
    ext=".exe"
  fi

  local stripped="$WORK_TMP/${name}_stripped${ext}"
  local symbols="$WORK_TMP/${name}_sym${ext}"

  CGO_ENABLED=0 GOOS="$TARGET_OS" GOARCH="$TARGET_ARCH" go build -trimpath -ldflags="-s -w" -o "$stripped" "$pkg"
  CGO_ENABLED=0 GOOS="$TARGET_OS" GOARCH="$TARGET_ARCH" go build -trimpath -o "$symbols" "$pkg"
  verify_binary "$name" "$stripped" "$symbols" "$limit" "$check_no_tls"
}

check_generated_app() {
  local name="$1"
  local dir="$2"
  local limit="$3"
  local check_no_tls="$4"
  local ext=""
  if [[ "$TARGET_OS" == "windows" ]]; then
    ext=".exe"
  fi

  local stripped="$WORK_TMP/${name}_stripped${ext}"
  local symbols="$WORK_TMP/${name}_sym${ext}"

  (cd "$dir" && CGO_ENABLED=0 GOOS="$TARGET_OS" GOARCH="$TARGET_ARCH" go build -trimpath -ldflags="$PROD_LDFLAGS" -o "$stripped" .)
  (cd "$dir" && CGO_ENABLED=0 GOOS="$TARGET_OS" GOARCH="$TARGET_ARCH" go build -trimpath -o "$symbols" .)
  verify_binary "$name" "$stripped" "$symbols" "$limit" "$check_no_tls"
}

CHECK_NO_TLS=false
if [[ "$TARGET_OS" == "darwin" || "$TARGET_OS" == "windows" ]]; then
  CHECK_NO_TLS=true
fi

check_target "gouri-starter" "./benchmarks/repro/gouri-starter" "$MAX_STARTER_BYTES" "$CHECK_NO_TLS"
check_target "smoke-app" "./examples/smoke-app" "$MAX_SMOKE_BYTES" "false"

# Build the CLI for the host OS/arch, then scaffold and check generated apps.
HOST_OS="$(go env GOHOSTOS)"
HOST_ARCH="$(go env GOHOSTARCH)"
GOURI_BIN="$WORK_TMP/gouri-cli"
if [[ "$HOST_OS" == "windows" ]]; then
  GOURI_BIN="$WORK_TMP/gouri-cli.exe"
fi
CGO_ENABLED=0 GOOS="$HOST_OS" GOARCH="$HOST_ARCH" go build -trimpath -o "$GOURI_BIN" ./cmd/gouri

"$GOURI_BIN" init InitSample --dir "$WORK_TMP/init-app" --gouri-replace "$REPO_ROOT" >/dev/null
"$GOURI_BIN" migrate "$REPO_ROOT/examples/tauri-legacy-fixture/src-tauri" --out "$WORK_TMP/mig-legacy" --pkg main --gouri-replace "$REPO_ROOT" >/dev/null
"$GOURI_BIN" migrate "$REPO_ROOT/pkg/migrate/testdata/setupwindows/src-tauri" --out "$WORK_TMP/mig-setup" --pkg main --gouri-replace "$REPO_ROOT" >/dev/null

check_generated_app "gouri-init" "$WORK_TMP/init-app" "$MAX_INIT_BYTES" "$CHECK_NO_TLS"
check_generated_app "migrate-legacy" "$WORK_TMP/mig-legacy" "$MAX_MIG_LEGACY_BYTES" "$CHECK_NO_TLS"
check_generated_app "migrate-setup" "$WORK_TMP/mig-setup" "$MAX_MIG_SETUP_BYTES" "$CHECK_NO_TLS"

echo "PASS: Binary size & DCE budget checks passed for $TARGET."
