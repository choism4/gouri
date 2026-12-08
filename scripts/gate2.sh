#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

if [ "${GOURI_GUI_TESTS:-}" != "1" ]; then
  echo "SKIP: Gate 2 opens native windows; set GOURI_GUI_TESTS=1 to run it (CI sets it; do not run it on a desktop someone is using)."
  exit 0
fi

# Fall back to a writable user cache if the default GOMODCACHE is a dangling symlink.
DEFAULT_MODCACHE="$(go env GOMODCACHE)"
if [ -L "$DEFAULT_MODCACHE" ] && [ ! -e "$DEFAULT_MODCACHE" ]; then
  export GOMODCACHE="${XDG_CACHE_HOME:-$HOME/Library/Caches}/go-mod"
fi

TMP_DIR="$(mktemp -d)"
APP_PID=""
WATCHDOG_PID=""

cleanup() {
  if [ -n "$WATCHDOG_PID" ]; then
    pkill -P "$WATCHDOG_PID" >/dev/null 2>&1 || true
    kill "$WATCHDOG_PID" >/dev/null 2>&1 || true
  fi
  if [ -n "$APP_PID" ] && kill -0 "$APP_PID" >/dev/null 2>&1; then
    kill -TERM "$APP_PID" >/dev/null 2>&1 || true
    sleep 0.2
    kill -KILL "$APP_PID" >/dev/null 2>&1 || true
  fi
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

BIN="$TMP_DIR/gouri-smoke-app"
OUT_LOG="$TMP_DIR/stdout.log"
ERR_LOG="$TMP_DIR/stderr.log"

echo "==> [Gate 2.1] Building ./examples/smoke-app with CGO_ENABLED=0..."
BUILD_START=$(perl -MTime::HiRes=time -e 'printf "%.3f\n", time')
CGO_ENABLED=0 go build -o "$BIN" ./examples/smoke-app
BUILD_END=$(perl -MTime::HiRes=time -e 'printf "%.3f\n", time')
BUILD_SECS=$(perl -e "printf '%.3f', $BUILD_END - $BUILD_START")
echo "PASS: Built smoke-app in ${BUILD_SECS}s."

echo "==> [Gate 2.2] Running smoke-app --smoke-test (5s watchdog)..."
RUN_START=$(perl -MTime::HiRes=time -e 'printf "%.3f\n", time')
"$BIN" --smoke-test >"$OUT_LOG" 2>"$ERR_LOG" &
APP_PID=$!

(
  sleep 5
  if kill -0 "$APP_PID" >/dev/null 2>&1; then
    echo "FAIL: Gate 2 watchdog timed out after 5s" >&2
    kill -TERM "$APP_PID" >/dev/null 2>&1 || true
    sleep 0.3
    kill -KILL "$APP_PID" >/dev/null 2>&1 || true
  fi
) >/dev/null 2>&1 &
WATCHDOG_PID=$!
disown "$WATCHDOG_PID" 2>/dev/null || true

set +e
wait "$APP_PID"
EXIT_CODE=$?
set -e
APP_PID=""

pkill -P "$WATCHDOG_PID" >/dev/null 2>&1 || true
kill "$WATCHDOG_PID" >/dev/null 2>&1 || true
WATCHDOG_PID=""

RUN_END=$(perl -MTime::HiRes=time -e 'printf "%.3f\n", time')
RUN_SECS=$(perl -e "printf '%.3f', $RUN_END - $RUN_START")

if [ "$EXIT_CODE" -ne 0 ]; then
  echo "FAIL: smoke-app exited with code $EXIT_CODE" >&2
  echo "--- stderr ---" >&2
  cat "$ERR_LOG" >&2 || true
  exit 1
fi

echo "==> [Gate 2.3] Verifying structured stderr log assertions..."
if ! grep -q '"smoke.pass"' "$ERR_LOG"; then
  echo "FAIL: stderr log missing \"smoke.pass\"" >&2
  cat "$ERR_LOG" >&2
  exit 1
fi
if ! grep -q '"pong: hello"' "$ERR_LOG"; then
  echo "FAIL: stderr log missing \"pong: hello\"" >&2
  cat "$ERR_LOG" >&2
  exit 1
fi
if ! grep -q '1048576' "$ERR_LOG"; then
  echo "FAIL: stderr log missing 1048576 binary bytes verification" >&2
  cat "$ERR_LOG" >&2
  exit 1
fi

cat "$ERR_LOG"
echo "PASS: Gate 2 passed in ${RUN_SECS}s (build ${BUILD_SECS}s)."
