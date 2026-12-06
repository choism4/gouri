#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_ROOT"

# Fall back to a writable user cache if the default GOMODCACHE is a dangling symlink.
DEFAULT_MODCACHE="$(go env GOMODCACHE)"
if [ -L "$DEFAULT_MODCACHE" ] && [ ! -e "$DEFAULT_MODCACHE" ]; then
  export GOMODCACHE="${XDG_CACHE_HOME:-$HOME/Library/Caches}/go-mod"
fi

OUT_MP4="$REPO_ROOT/docs/assets/demo.mp4"
mkdir -p "$(dirname "$OUT_MP4")"

TMP_DIR="$(mktemp -d)"
APP_PID=""
cleanup() {
  if [ -n "$APP_PID" ] && kill -0 "$APP_PID" >/dev/null 2>&1; then
    kill -TERM "$APP_PID" >/dev/null 2>&1 || true
    sleep 0.2
    kill -KILL "$APP_PID" >/dev/null 2>&1 || true
  fi
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

now_ns() {
  python3 -c 'import time; print(time.perf_counter_ns())'
}

elapsed_ms() {
  python3 -c "print(round(($2 - $1) / 1_000_000.0, 3))"
}

echo "==> [Demo 1] Building gouri CLI (CGO_ENABLED=0)..."
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TMP_DIR/gouri-cli" ./cmd/gouri

echo "==> [Demo 2] Running gouri migrate ./examples/tauri-legacy-fixture..."
t0="$(now_ns)"
"$TMP_DIR/gouri-cli" migrate "$REPO_ROOT/examples/tauri-legacy-fixture" --out "$TMP_DIR/migrated" > "$TMP_DIR/migrate.log"
t1="$(now_ns)"
MIGRATE_MS="$(elapsed_ms "$t0" "$t1")"
cat "$TMP_DIR/migrate.log"
echo "    migrate elapsed: ${MIGRATE_MS} ms"

echo "==> [Demo 3] Running gouri build --dir ./examples/smoke-app..."
t0="$(now_ns)"
"$TMP_DIR/gouri-cli" build --dir "$REPO_ROOT/examples/smoke-app" --out "$TMP_DIR/build" --json > "$TMP_DIR/build-report.json"
t1="$(now_ns)"
BUILD_WALL_MS="$(elapsed_ms "$t0" "$t1")"
cat "$TMP_DIR/build-report.json"
echo "    build wall elapsed: ${BUILD_WALL_MS} ms"

APP_BIN="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["binaryPath"])' "$TMP_DIR/build-report.json")"

echo "==> [Demo 4] Launching built .app bundle and capturing live macOS window..."
"$APP_BIN" --hold 5s >"$TMP_DIR/smoke.out" 2>"$TMP_DIR/smoke.err" &
APP_PID=$!

READY=0
for _ in $(seq 1 80); do
  if [ -f "$TMP_DIR/smoke.err" ] && grep -q '"smoke.pass"' "$TMP_DIR/smoke.err" 2>/dev/null; then
    READY=1
    break
  fi
  if ! kill -0 "$APP_PID" >/dev/null 2>&1; then
    break
  fi
  sleep 0.05
done

if [ "$READY" -ne 1 ]; then
  echo "FAIL: Built smoke-app did not record smoke.pass" >&2
  cat "$TMP_DIR/smoke.err" >&2 || true
  exit 1
fi

sleep 0.35

WID="$(swift -e '
import Cocoa
let pid = Int32(CommandLine.arguments[1])!
if let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] {
  for w in list {
    if let ownerPid = w[kCGWindowOwnerPID as String] as? Int32, ownerPid == pid,
       let num = w[kCGWindowNumber as String] as? Int,
       let layer = w[kCGWindowLayer as String] as? Int, layer == 0 {
      print(num)
      break
    }
  }
}
' "$APP_PID" 2>/dev/null || true)"

SCREENSHOT_PNG="$TMP_DIR/smoke_window.png"
if [ -n "$WID" ]; then
  screencapture -l "$WID" -x "$SCREENSHOT_PNG"
else
  screencapture -x "$SCREENSHOT_PNG"
fi

wait "$APP_PID"
APP_PID=""

grep '"smoke.pass"' "$TMP_DIR/smoke.err" | head -n 1 > "$TMP_DIR/smoke_pass.json"
echo "    captured window screenshot ($SCREENSHOT_PNG) and verified smoke.pass"

echo "==> [Demo 5] Rendering 300 composited 1280x720 frames (10.0s @ 30fps)..."
FRAMES_DIR="$TMP_DIR/frames"
python3 "$REPO_ROOT/scripts/benchmark/render_demo_frames.py" \
  --frames-dir "$FRAMES_DIR" \
  --migrate-log "$TMP_DIR/migrate.log" \
  --migrate-ms "$MIGRATE_MS" \
  --build-report-json "$TMP_DIR/build-report.json" \
  --build-wall-ms "$BUILD_WALL_MS" \
  --smoke-screenshot "$SCREENSHOT_PNG" \
  --smoke-stderr-json "$TMP_DIR/smoke_pass.json"

echo "==> [Demo 6] Encoding H.264 MP4 -> $OUT_MP4..."
TMP_MP4="$TMP_DIR/demo.mp4"
if command -v ffmpeg >/dev/null 2>&1; then
  ffmpeg -y -loglevel error -framerate 30 -i "$FRAMES_DIR/frame_%04d.png" \
    -c:v libx264 -pix_fmt yuv420p -crf 23 -movflags +faststart "$TMP_MP4"
else
  swiftc -O "$REPO_ROOT/scripts/benchmark/encode_mp4.swift" -o "$TMP_DIR/encode_mp4"
  "$TMP_DIR/encode_mp4" "$FRAMES_DIR" 30 "$TMP_MP4"
fi
mv -f "$TMP_MP4" "$OUT_MP4"
rm -f "$OUT_MP4".sb-* 2>/dev/null || true

echo "==> [Demo 7] Verifying $OUT_MP4..."
MP4_BYTES="$(stat -f%z "$OUT_MP4")"
FILE_INFO="$(file "$OUT_MP4")"
MP4_META="$(swift -e '
import AVFoundation
import Foundation
let url = URL(fileURLWithPath: CommandLine.arguments[1])
let asset = AVURLAsset(url: url)
let sem = DispatchSemaphore(value: 0)
Task {
    let durTime = try await asset.load(.duration)
    let tracks = try await asset.loadTracks(withMediaType: .video)
    var size = CGSize.zero
    var fps: Float = 0
    if let t = tracks.first {
        size = try await t.load(.naturalSize)
        fps = try await t.load(.nominalFrameRate)
    }
    print(String(format: "duration=%.2fs resolution=%.0fx%.0f fps=%.1f tracks=%d", CMTimeGetSeconds(durTime), size.width, size.height, fps, tracks.count))
    sem.signal()
}
sem.wait()
' "$OUT_MP4")"

echo "    size_bytes=$MP4_BYTES"
echo "    file_type=$FILE_INFO"
echo "    av_meta=$MP4_META"
if [ "$MP4_BYTES" -le 0 ] || [ "$MP4_BYTES" -gt 5242880 ]; then
  echo "FAIL: demo.mp4 size out of expected bounds ($MP4_BYTES bytes)" >&2
  exit 1
fi
echo "PASS: Demo video written and verified at $OUT_MP4"
