#!/usr/bin/env bash
# Gate 4: real-OS-input E2E harness.
#
# Builds e2e/gate4/app (a plain Gouri app), launches it once per scenario and
# drives it with genuine OS input (CGEventPost on macOS, SendInput on Windows,
# XTest on X11). Each scenario asserts that the process stays alive and that the
# page observed the expected trusted DOM events over IPC.
#
# WARNING: this moves the real mouse pointer and types on the real keyboard of
# the machine it runs on. It skips unless GOURI_GUI_TESTS=1, which only CI and
# disposable containers (Linux under Xvfb in Docker) set.
#
# Environment:
#   GATE4_MODE        blocking (default): skip e2e/gate4/known_failures.txt entries for this OS (or OS/arch)
#                     known: run only those entries; fails if any of them passes (stale entry)
#                     all: run everything
#   GATE4_RUN         go test -run pattern (default: all scenarios)
#   GATE4_SKIP        extra go test -skip pattern
#   GATE4_TIMEOUT     go test timeout (default 20m)
#   GATE4_ALLOW_SKIP  1 = skip (instead of fail) when the OS forbids synthetic input
#   GATE4_TEST_BIN    build the test binary to this path and run it from there
#                     (lets CI grant macOS Accessibility to a stable path)
#   GATE4_XVFB        1 = on Linux without $DISPLAY, start Xvfb + a window manager
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

if [ "${GOURI_GUI_TESTS:-}" != "1" ]; then
  echo "SKIP: Gate 4 opens native windows and sends OS input; set GOURI_GUI_TESTS=1 to run it (CI sets it; do not run it on a desktop someone is using)."
  exit 0
fi

DEFAULT_MODCACHE="$(go env GOMODCACHE)"
if [ -L "$DEFAULT_MODCACHE" ] && [ ! -e "$DEFAULT_MODCACHE" ]; then
  export GOMODCACHE="${XDG_CACHE_HOME:-$HOME/Library/Caches}/go-mod"
fi
export CGO_ENABLED=0

XVFB_PID=""
WM_PID=""
cleanup() {
  if [ -n "$WM_PID" ]; then kill "$WM_PID" >/dev/null 2>&1 || true; fi
  if [ -n "$XVFB_PID" ]; then kill "$XVFB_PID" >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT

if [ "$(uname -s)" = "Linux" ] && [ -z "${DISPLAY:-}" ]; then
  if [ "${GATE4_XVFB:-1}" != "1" ] || ! command -v Xvfb >/dev/null 2>&1; then
    echo "FAIL: no \$DISPLAY and Xvfb unavailable; install xvfb or export DISPLAY." >&2
    exit 1
  fi
  export DISPLAY=":94"
  echo "==> [Gate 4] Starting Xvfb on $DISPLAY"
  Xvfb "$DISPLAY" -screen 0 1600x1000x24 -nolisten tcp >/dev/null 2>&1 &
  XVFB_PID=$!
  for _ in $(seq 1 50); do
    if xdpyinfo -display "$DISPLAY" >/dev/null 2>&1 || [ -e "/tmp/.X11-unix/X${DISPLAY#:}" ]; then break; fi
    sleep 0.1
  done
  if command -v openbox >/dev/null 2>&1; then
    echo "==> [Gate 4] Starting openbox window manager"
    openbox >/dev/null 2>&1 &
    WM_PID=$!
    sleep 1
  else
    echo "WARN: no window manager (openbox) found; resize/minimize/fullscreen scenarios need one." >&2
  fi
fi

echo "==> [Gate 4.1] go vet (gate4 tag)"
go vet -tags gate4 ./e2e/gate4/...

case "$(uname -s)" in
  Darwin) GOOS_NAME=darwin ;;
  Linux) GOOS_NAME=linux ;;
  MINGW*|MSYS*|CYGWIN*) GOOS_NAME=windows ;;
  *) GOOS_NAME="$(go env GOOS)" ;;
esac
GOARCH_NAME="$(go env GOARCH)"
# A known_failures.txt line applies when its first field is "*", this GOOS, or
# this GOOS/GOARCH (for a defect seen on one architecture only).
KNOWN_AWK='$1 !~ /^#/ && NF >= 4 && ($1 == "*" || $1 == os || $1 == os "/" arch)'
KNOWN="$(awk -v os="$GOOS_NAME" -v arch="$GOARCH_NAME" "$KNOWN_AWK { print \$2 }" e2e/gate4/known_failures.txt | sort -u | paste -sd'|' -)"
if [ -n "$KNOWN" ]; then
  echo "==> [Gate 4] Known failures on $GOOS_NAME/$GOARCH_NAME (see e2e/gate4/known_failures.txt):"
  awk -v os="$GOOS_NAME" -v arch="$GOARCH_NAME" "$KNOWN_AWK { print \"    \" \$0 }" e2e/gate4/known_failures.txt
fi

RUN="${GATE4_RUN:-}"
SKIP="${GATE4_SKIP:-}"
case "${GATE4_MODE:-blocking}" in
  blocking)
    if [ -n "$KNOWN" ]; then SKIP="${SKIP:+$SKIP|}^($KNOWN)\$"; fi ;;
  known)
    if [ -z "$KNOWN" ]; then echo "No known failures on $GOOS_NAME/$GOARCH_NAME."; exit 0; fi
    RUN="^($KNOWN)\$" ;;
  all) ;;
  *) echo "FAIL: unknown GATE4_MODE=${GATE4_MODE}" >&2; exit 1 ;;
esac

ARGS=(-test.v -test.count=1 -test.timeout "${GATE4_TIMEOUT:-20m}")
if [ -n "$RUN" ]; then ARGS+=(-test.run "$RUN"); fi
if [ -n "$SKIP" ]; then ARGS+=(-test.skip "$SKIP"); fi

TEST_BIN="${GATE4_TEST_BIN:-}"
if [ -z "$TEST_BIN" ]; then
  TEST_BIN="$(mktemp -d)/gate4.test"
fi
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) case "$TEST_BIN" in *.exe) ;; *) TEST_BIN="$TEST_BIN.exe" ;; esac ;; esac

echo "==> [Gate 4.1] Harness unit tests (fakes only, no OS input)"
GOURI_GUI_TESTS= go test -count=1 ./e2e/gate4/osinput
GOURI_GUI_TESTS= go test -count=1 -tags gate4 -run '^TestRetry' ./e2e/gate4

echo "==> [Gate 4.2] Building harness test binary: $TEST_BIN"
go test -c -tags gate4 -o "$TEST_BIN" ./e2e/gate4

echo "==> [Gate 4.3] Running real-OS-input scenarios"
cd e2e/gate4
if [ "${GATE4_MODE:-blocking}" != "known" ]; then
  "$TEST_BIN" "${ARGS[@]}"
  echo "PASS: Gate 4 passed."
  exit 0
fi

# Known mode: every listed scenario is expected to fail. One that passes means
# its defect is fixed and the known_failures.txt line is stale; one with no
# result means the run itself broke. Both fail this step.
LOG="$(mktemp)"
set +e
"$TEST_BIN" "${ARGS[@]}" 2>&1 | tee "$LOG"
set -e
STALE=()
MISSING=()
for name in ${KNOWN//|/ }; do
  if grep -qE "^--- PASS: ${name} " "$LOG"; then
    STALE+=("$name")
  elif ! grep -qE "^--- (FAIL|SKIP): ${name} " "$LOG"; then
    MISSING+=("$name")
  fi
done
for name in "${STALE[@]+"${STALE[@]}"}"; do
  echo "::error title=Stale Gate 4 known failure::$name now passes on $GOOS_NAME/$GOARCH_NAME; remove its line from e2e/gate4/known_failures.txt"
  echo "FAIL: $name passes on $GOOS_NAME/$GOARCH_NAME but is listed in e2e/gate4/known_failures.txt; remove the line." >&2
done
for name in "${MISSING[@]+"${MISSING[@]}"}"; do
  echo "FAIL: $name produced no test result (harness crashed or timed out)." >&2
done
if [ "${#STALE[@]}" -gt 0 ] || [ "${#MISSING[@]}" -gt 0 ]; then
  exit 1
fi
echo "PASS: all known failures still fail as listed on $GOOS_NAME/$GOARCH_NAME."
