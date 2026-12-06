#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_ROOT"

# Fall back to a writable user cache if the default GOMODCACHE is a dangling symlink.
DEFAULT_MODCACHE="$(go env GOMODCACHE)"
if [ -L "$DEFAULT_MODCACHE" ] && [ ! -e "$DEFAULT_MODCACHE" ]; then
  export GOMODCACHE="${XDG_CACHE_HOME:-$HOME/Library/Caches}/go-mod"
fi

OUT_DIR="$REPO_ROOT/docs/benchmarks"
mkdir -p "$OUT_DIR"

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
  local start_ns="$1"
  local end_ns="$2"
  python3 -c "print(round(($end_ns - $start_ns) / 1_000_000.0, 3))"
}

echo "==> [Bench 0] Ensuring Go modules are cached in GOMODCACHE ($GOMODCACHE)..."
CGO_ENABLED=0 go mod download

echo "==> [Bench 1] Collecting environment metadata..."
MACOS_PRODUCT="$(sw_vers -productName)"
MACOS_VERSION="$(sw_vers -productVersion)"
MACOS_BUILD="$(sw_vers -buildVersion)"
CPU_BRAND="$(sysctl -n machdep.cpu.brand_string)"
CPU_CORES="$(sysctl -n hw.ncpu)"
MEM_BYTES="$(sysctl -n hw.memsize)"
ARCH="$(uname -m)"
GO_VERSION="$(go version)"
DATE_UTC="$(date -u +"%Y-%m-%dT%H:%M:%SZ")"
GIT_SHA="$(git rev-parse HEAD)"
GIT_SHORT_SHA="$(git rev-parse --short HEAD)"
GIT_BRANCH="$(git rev-parse --abbrev-ref HEAD)"

echo "==> [Bench 2] Measuring Gouri clean build (CGO_ENABLED=0, fresh GOCACHE, 3 runs)..."
CLEAN_RUNS_MS=()
for i in 1 2 3; do
  FRESH_GOCACHE="$TMP_DIR/clean-gocache-$i"
  mkdir -p "$FRESH_GOCACHE"
  t0="$(now_ns)"
  GOCACHE="$FRESH_GOCACHE" CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TMP_DIR/smoke-clean-$i" ./examples/smoke-app
  t1="$(now_ns)"
  ms="$(elapsed_ms "$t0" "$t1")"
  CLEAN_RUNS_MS+=("$ms")
  echo "    clean build run $i: ${ms} ms"
done

echo "==> [Bench 3] Measuring Gouri incremental build (warm GOCACHE, 1-line edit in temp copy, 3 runs)..."
INCR_REPO="$TMP_DIR/incr-repo"
INCR_GOCACHE="$TMP_DIR/incr-gocache"
mkdir -p "$INCR_REPO" "$INCR_GOCACHE"
cp "$REPO_ROOT/go.mod" "$REPO_ROOT/go.sum" "$INCR_REPO/"
cp -R "$REPO_ROOT/pkg" "$REPO_ROOT/cmd" "$REPO_ROOT/examples" "$INCR_REPO/"
cat <<'EOF' >> "$INCR_REPO/examples/smoke-app/main.go"

// benchIncrMarker is mutated in this isolated temp copy for incremental build timing.
var benchIncrMarker = 0
EOF

(cd "$INCR_REPO" && GOCACHE="$INCR_GOCACHE" CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TMP_DIR/smoke-incr-warm" ./examples/smoke-app)

INCR_RUNS_MS=()
for i in 1 2 3; do
  python3 - "$INCR_REPO/examples/smoke-app/main.go" "$i" <<'PY'
import pathlib, re, sys
p = pathlib.Path(sys.argv[1])
txt = p.read_text()
txt = re.sub(r"var benchIncrMarker = \d+", f"var benchIncrMarker = {sys.argv[2]}", txt)
p.write_text(txt)
PY
  t0="$(now_ns)"
  (cd "$INCR_REPO" && GOCACHE="$INCR_GOCACHE" CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TMP_DIR/smoke-incr-$i" ./examples/smoke-app)
  t1="$(now_ns)"
  ms="$(elapsed_ms "$t0" "$t1")"
  INCR_RUNS_MS+=("$ms")
  echo "    incremental build run $i: ${ms} ms"
done

echo "==> [Bench 4] Measuring Agent Verification Loop (scripts/gate1.sh and scripts/gate2.sh, 3 runs each)..."
GATE1_RUNS_MS=()
for i in 1 2 3; do
  t0="$(now_ns)"
  bash "$REPO_ROOT/scripts/gate1.sh" >"$TMP_DIR/gate1-$i.log" 2>&1
  t1="$(now_ns)"
  ms="$(elapsed_ms "$t0" "$t1")"
  GATE1_RUNS_MS+=("$ms")
  echo "    gate1 run $i: ${ms} ms"
done

GATE2_RUNS_MS=()
for i in 1 2 3; do
  t0="$(now_ns)"
  bash "$REPO_ROOT/scripts/gate2.sh" >"$TMP_DIR/gate2-$i.log" 2>&1
  t1="$(now_ns)"
  ms="$(elapsed_ms "$t0" "$t1")"
  GATE2_RUNS_MS+=("$ms")
  echo "    gate2 run $i: ${ms} ms"
done

echo "==> [Bench 5] Measuring binary sizes and gouri build .app bundle size..."
CGO_ENABLED=0 go build -o "$TMP_DIR/smoke-unstripped" ./examples/smoke-app
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TMP_DIR/smoke-stripped" ./examples/smoke-app
UNSTRIPPED_BYTES="$(stat -f%z "$TMP_DIR/smoke-unstripped")"
STRIPPED_BYTES="$(stat -f%z "$TMP_DIR/smoke-stripped")"

CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TMP_DIR/gouri-cli" ./cmd/gouri
t0="$(now_ns)"
"$TMP_DIR/gouri-cli" build --dir "$REPO_ROOT/examples/smoke-app" --out "$TMP_DIR/bundle-out" --json >"$TMP_DIR/build-report.json"
t1="$(now_ns)"
GOURI_BUILD_WALL_MS="$(elapsed_ms "$t0" "$t1")"
APP_BUNDLE_PATH="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["bundlePath"])' "$TMP_DIR/build-report.json")"
APP_BUNDLE_TOTAL_BYTES="$(python3 -c '
import os, sys
total = 0
for root, _, files in os.walk(sys.argv[1]):
    for f in files:
        total += os.path.getsize(os.path.join(root, f))
print(total)
' "$APP_BUNDLE_PATH")"
APP_BUNDLE_DU_KIB="$(du -sk "$APP_BUNDLE_PATH" | awk '{print $1}')"
echo "    unstripped=$UNSTRIPPED_BYTES B, stripped=$STRIPPED_BYTES B, bundle=$APP_BUNDLE_TOTAL_BYTES B (du=${APP_BUNDLE_DU_KIB} KiB)"

echo "==> [Bench 6] Measuring live Go backend RSS memory after WebView load (3 runs)..."
RSS_RUNS_KIB=()
for i in 1 2 3; do
  RSS_ERR="$TMP_DIR/rss-err-$i.log"
  "$TMP_DIR/smoke-stripped" --hold 3s >"$TMP_DIR/rss-out-$i.log" 2>"$RSS_ERR" &
  APP_PID=$!

  READY=0
  for _ in $(seq 1 80); do
    if [ -f "$RSS_ERR" ] && grep -q '"smoke.pass"' "$RSS_ERR" 2>/dev/null; then
      READY=1
      break
    fi
    if ! kill -0 "$APP_PID" >/dev/null 2>&1; then
      break
    fi
    sleep 0.05
  done

  if [ "$READY" -ne 1 ]; then
    echo "FAIL: smoke-app --hold 3s did not reach smoke.pass in run $i" >&2
    cat "$RSS_ERR" >&2 || true
    exit 1
  fi

  RSS_KIB="$(ps -o rss= -p "$APP_PID" | tr -d ' ')"
  RSS_RUNS_KIB+=("$RSS_KIB")
  wait "$APP_PID"
  APP_PID=""
  echo "    RSS run $i: ${RSS_KIB} KiB"
done

echo "==> [Bench 7] Measuring dependency module count..."
MOD_LIST_FILE="$TMP_DIR/modules.txt"
CGO_ENABLED=0 go list -m all > "$MOD_LIST_FILE"

echo "==> [Bench 8] Measuring binary gouri:// transfer speed (smoke-test 1 MiB & protocol 4 MiB)..."
SMOKE_TRANSFER_FILE="$TMP_DIR/smoke-transfers.jsonl"
: > "$SMOKE_TRANSFER_FILE"
for i in 1 2 3 4 5; do
  ERR_FILE="$TMP_DIR/transfer-err-$i.log"
  "$TMP_DIR/smoke-stripped" --smoke-test >"$TMP_DIR/transfer-out-$i.log" 2>"$ERR_FILE"
  grep '"smoke.pass"' "$ERR_FILE" >> "$SMOKE_TRANSFER_FILE"
done

PROTO_TEST_LOG="$TMP_DIR/protocol-4mib.log"
CGO_ENABLED=0 go test -v -count=1 -run TestRouter_BinaryFastPathAndConfig ./pkg/protocol > "$PROTO_TEST_LOG"

echo "==> [Bench 9] Testing pure-Go cross-compilation (CGO_ENABLED=0, Linux & Windows amd64)..."
t0="$(now_ns)"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./pkg/core ./pkg/ipc ./pkg/migrate
t1="$(now_ns)"
LINUX_CORE_MS="$(elapsed_ms "$t0" "$t1")"

t0="$(now_ns)"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./pkg/core ./pkg/ipc ./pkg/migrate
t1="$(now_ns)"
WINDOWS_CORE_MS="$(elapsed_ms "$t0" "$t1")"

t0="$(now_ns)"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./pkg/core ./pkg/ipc ./pkg/migrate ./pkg/plugin ./pkg/protocol ./pkg/runtime
t1="$(now_ns)"
LINUX_ALL_MS="$(elapsed_ms "$t0" "$t1")"

t0="$(now_ns)"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./pkg/core ./pkg/ipc ./pkg/migrate ./pkg/plugin ./pkg/protocol ./pkg/runtime
t1="$(now_ns)"
WINDOWS_ALL_MS="$(elapsed_ms "$t0" "$t1")"

echo "    cross-compile linux/amd64 core=${LINUX_CORE_MS}ms all_pure_go=${LINUX_ALL_MS}ms"
echo "    cross-compile windows/amd64 core=${WINDOWS_CORE_MS}ms all_pure_go=${WINDOWS_ALL_MS}ms"

echo "==> [Bench 10] Writing results.json, bench_report.md, and SVG charts..."
python3 "$REPO_ROOT/scripts/benchmark/render.py" \
  --out-dir "$OUT_DIR" \
  --macos-product "$MACOS_PRODUCT" \
  --macos-version "$MACOS_VERSION" \
  --macos-build "$MACOS_BUILD" \
  --cpu-brand "$CPU_BRAND" \
  --cpu-cores "$CPU_CORES" \
  --mem-bytes "$MEM_BYTES" \
  --arch "$ARCH" \
  --go-version "$GO_VERSION" \
  --date-utc "$DATE_UTC" \
  --git-sha "$GIT_SHA" \
  --git-short-sha "$GIT_SHORT_SHA" \
  --git-branch "$GIT_BRANCH" \
  --clean-runs "${CLEAN_RUNS_MS[*]}" \
  --incr-runs "${INCR_RUNS_MS[*]}" \
  --gate1-runs "${GATE1_RUNS_MS[*]}" \
  --gate2-runs "${GATE2_RUNS_MS[*]}" \
  --unstripped-bytes "$UNSTRIPPED_BYTES" \
  --stripped-bytes "$STRIPPED_BYTES" \
  --build-report-json "$TMP_DIR/build-report.json" \
  --app-bundle-total-bytes "$APP_BUNDLE_TOTAL_BYTES" \
  --app-bundle-du-kib "$APP_BUNDLE_DU_KIB" \
  --gouri-build-wall-ms "$GOURI_BUILD_WALL_MS" \
  --rss-runs-kib "${RSS_RUNS_KIB[*]}" \
  --mod-list-file "$MOD_LIST_FILE" \
  --go-mod-file "$REPO_ROOT/go.mod" \
  --smoke-transfer-file "$SMOKE_TRANSFER_FILE" \
  --proto-test-log "$PROTO_TEST_LOG" \
  --linux-core-ms "$LINUX_CORE_MS" \
  --windows-core-ms "$WINDOWS_CORE_MS" \
  --linux-all-ms "$LINUX_ALL_MS" \
  --windows-all-ms "$WINDOWS_ALL_MS"

echo "PASS: Benchmarks complete. Outputs written to $OUT_DIR"
