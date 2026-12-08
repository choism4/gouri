#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

if [ "${GOURI_GUI_TESTS:-}" != "1" ]; then
  echo "SKIP: Gate 3 opens native windows; set GOURI_GUI_TESTS=1 to run it (CI sets it; do not run it on a desktop someone is using)."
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
SCREENSHOT_PATH="/tmp/gouri-gate3.png"

cleanup() {
  if [ -n "$WATCHDOG_PID" ]; then
    pkill -P "$WATCHDOG_PID" >/dev/null 2>&1 || true
    kill "$WATCHDOG_PID" >/dev/null 2>&1 || true
  fi
  if [ -n "$APP_PID" ] && kill -0 "$APP_PID" >/dev/null 2>&1; then
    kill -TERM "$APP_PID" >/dev/null 2>&1 || true
    sleep 0.3
    kill -KILL "$APP_PID" >/dev/null 2>&1 || true
  fi
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

BIN="$TMP_DIR/gouri-smoke-app"
OUT_LOG="$TMP_DIR/stdout.log"
ERR_LOG="$TMP_DIR/stderr.log"
rm -f "$SCREENSHOT_PATH"

echo "==> [Gate 3.1] Building ./examples/smoke-app with CGO_ENABLED=0..."
CGO_ENABLED=0 go build -o "$BIN" ./examples/smoke-app

echo "==> [Gate 3.2] Launching smoke-app --hold 3s..."
TOTAL_START=$(perl -MTime::HiRes=time -e 'printf "%.3f\n", time')
"$BIN" --hold 3s >"$OUT_LOG" 2>"$ERR_LOG" &
APP_PID=$!

(
  sleep 7
  if kill -0 "$APP_PID" >/dev/null 2>&1; then
    echo "FAIL: Gate 3 watchdog timed out after 7s" >&2
    kill -TERM "$APP_PID" >/dev/null 2>&1 || true
    sleep 0.3
    kill -KILL "$APP_PID" >/dev/null 2>&1 || true
  fi
) >/dev/null 2>&1 &
WATCHDOG_PID=$!
disown "$WATCHDOG_PID" 2>/dev/null || true

sleep 1.5

if ! kill -0 "$APP_PID" >/dev/null 2>&1; then
  echo "FAIL: smoke-app exited prematurely before 1.5s hold check" >&2
  cat "$ERR_LOG" >&2 || true
  exit 1
fi
echo "PASS: Process alive (PID $APP_PID)."

echo "==> [Gate 3.3] Inspecting window via macOS System Events (osascript)..."
set +e
OSA_OUT="$(osascript -e "tell application \"System Events\" to tell (first application process whose unix id is $APP_PID) to get {name, (count of windows), (name of windows)}" 2>&1)"
OSA_STATUS=$?
set -e
if [ "$OSA_STATUS" -eq 0 ]; then
  echo "PASS: System Events window info: $OSA_OUT"
else
  echo "NOTE: osascript System Events restricted or unavailable ($OSA_OUT); continuing with PID & DOM smoke verification."
fi

echo "==> [Gate 3.4] Capturing screenshot to $SCREENSHOT_PATH..."
set +e
CAP_OUT="$(screencapture -x "$SCREENSHOT_PATH" 2>&1)"
CAP_STATUS=$?
set -e
if [ "$CAP_STATUS" -eq 0 ] && [ -s "$SCREENSHOT_PATH" ]; then
  FILE_SIZE=$(wc -c < "$SCREENSHOT_PATH" | tr -d ' ')
  DIMS="$(sips -g pixelWidth -g pixelHeight "$SCREENSHOT_PATH" 2>/dev/null | awk -F': ' '/pixelWidth|pixelHeight/{printf "%s=%s ", $1, $2}' | xargs)"
  NON_BLANK="$(python3 - "$SCREENSHOT_PATH" <<'PY'
import struct, sys, zlib
with open(sys.argv[1], "rb") as f:
    data = f.read()
if not data.startswith(b"\x89PNG\r\n\x1a\n"):
    print("invalid-png")
    sys.exit(0)
pos = 8
idat = bytearray()
while pos + 8 <= len(data):
    length, ctype = struct.unpack(">I4s", data[pos:pos+8])
    chunk = data[pos+8:pos+8+length]
    pos += 12 + length
    if ctype == b"IDAT":
        idat.extend(chunk)
raw = zlib.decompress(bytes(idat))
step = max(1, len(raw) // 16384)
sample = raw[::step]
print(f"uniqueSampleBytes={len(set(sample))}")
PY
)"
  echo "PASS: Screenshot captured ($SCREENSHOT_PATH, ${FILE_SIZE} bytes, ${DIMS}, ${NON_BLANK})"
else
  echo "NOTE: screencapture skipped/restricted ($CAP_OUT); continuing with strict DOM & exit verification."
fi

echo "==> [Gate 3.5] Waiting for clean app exit..."
set +e
wait "$APP_PID"
EXIT_CODE=$?
set -e
APP_PID=""

pkill -P "$WATCHDOG_PID" >/dev/null 2>&1 || true
kill "$WATCHDOG_PID" >/dev/null 2>&1 || true
WATCHDOG_PID=""

TOTAL_END=$(perl -MTime::HiRes=time -e 'printf "%.3f\n", time')
TOTAL_SECS=$(perl -e "printf '%.3f', $TOTAL_END - $TOTAL_START")

if [ "$EXIT_CODE" -ne 0 ]; then
  echo "FAIL: smoke-app exited with code $EXIT_CODE" >&2
  cat "$ERR_LOG" >&2 || true
  exit 1
fi

if ! grep -q '"smoke.pass"' "$ERR_LOG"; then
  echo "FAIL: smoke-app failed to record DOM/IPC smoke.pass during hold run" >&2
  cat "$ERR_LOG" >&2 || true
  exit 1
fi
if ! grep -q '"pong: hello"' "$ERR_LOG" || ! grep -q '1048576' "$ERR_LOG"; then
  echo "FAIL: smoke-app stderr missing expected IPC or 1048576 byte verification" >&2
  cat "$ERR_LOG" >&2 || true
  exit 1
fi

cat "$ERR_LOG"
echo "PASS: Gate 3 passed in ${TOTAL_SECS}s."
