#!/usr/bin/env bash
set -euo pipefail

# Self-contained reproducible benchmark for Gouri (CGO_ENABLED=0).
# Usage:
#   git clone https://github.com/choism4/gouri && cd gouri && bash benchmarks/repro/bench.sh
#   RUNS=3 bash benchmarks/repro/bench.sh   # repeat each timed metric; report median + range
#
# RUNS defaults to 1 (quick check). Use RUNS=3 (or more) for numbers you
# intend to publish: metrics.* in the JSON are then medians, and runs.*
# carries every raw value with min/max. Sizes are measured once.
#
# Measures:
#   1. Clean build of examples/smoke-app (fresh temporary GOCACHE, -trimpath -ldflags="-s -w")
#   2. Warm incremental rebuild after a 1-line edit (isolated temp copy; working tree stays clean)
#   3. Populated GOCACHE disk size
#   4. Stripped binary and macOS .app bundle size (macOS only for .app)
#   5. `gouri dev --dir examples/smoke-app --smoke-test` wall time (macOS only)
#   6. `CGO_ENABLED=0` cross-compile times for linux/amd64 and windows/amd64
#
# Writes JSON to benchmarks/repro/last_run.json (gitignored) and prints a Markdown summary.

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_ROOT"

OUT_JSON="$REPO_ROOT/benchmarks/repro/last_run.json"
mkdir -p "$(dirname "$OUT_JSON")"

# Fall back to a writable user cache if the default GOMODCACHE is a dangling symlink.
DEFAULT_MODCACHE="$(go env GOMODCACHE)"
if [ -L "$DEFAULT_MODCACHE" ] && [ ! -e "$DEFAULT_MODCACHE" ]; then
  export GOMODCACHE="${XDG_CACHE_HOME:-$HOME/Library/Caches}/go-mod"
fi

if ! command -v go >/dev/null 2>&1; then
  echo "FAIL: go toolchain not found in PATH" >&2
  exit 1
fi
if ! command -v python3 >/dev/null 2>&1; then
  echo "FAIL: python3 is required for sub-millisecond timing and JSON formatting" >&2
  exit 1
fi

TMP_DIR="$(mktemp -d)"
cleanup() {
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

now_ns() {
  python3 -c 'import time; print(time.perf_counter_ns())'
}

elapsed_ms() {
  python3 -c "print(round(($2 - $1) / 1_000_000.0, 2))"
}

dir_bytes() {
  python3 -c '
import os, sys
total = 0
for root, _, files in os.walk(sys.argv[1]):
    for f in files:
        fp = os.path.join(root, f)
        if os.path.isfile(fp):
            total += os.path.getsize(fp)
print(total)
' "$1"
}

RUNS="${RUNS:-1}"
case "$RUNS" in
  ''|*[!0-9]*)
    echo "FAIL: RUNS must be a positive integer (got '$RUNS')" >&2
    exit 1
    ;;
esac
if [ "$RUNS" -lt 1 ]; then
  echo "FAIL: RUNS must be a positive integer (got '$RUNS')" >&2
  exit 1
fi

OS_NAME="$(uname -s)"
ARCH_NAME="$(uname -m)"
GO_VERSION="$(go version)"
DATE_UTC="$(date -u +"%Y-%m-%dT%H:%M:%SZ")"
GIT_SHA="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"

if [ "$OS_NAME" = "Darwin" ]; then
  CPU_MODEL="$(sysctl -n machdep.cpu.brand_string 2>/dev/null || echo unknown)"
  CPU_CORES="$(sysctl -n hw.ncpu 2>/dev/null || echo 0)"
  OS_VERSION="$(sw_vers -productName 2>/dev/null || echo macOS) $(sw_vers -productVersion 2>/dev/null || echo '')"
else
  CPU_MODEL="$(awk -F: '/model name/{gsub(/^[ \t]+/, "", $2); print $2; exit}' /proc/cpuinfo 2>/dev/null || echo unknown)"
  CPU_CORES="$(nproc 2>/dev/null || echo 0)"
  OS_VERSION="$OS_NAME $(uname -r)"
fi

TOTAL_START_NS="$(now_ns)"

echo "==> [1/6] Ensuring Go modules are downloaded (CGO_ENABLED=0)..."
CGO_ENABLED=0 go mod download

# Space-separated raw values per timed metric; the report step computes
# median/min/max. Empty string means "not measured on this OS".
CLEAN_LIST=""
INCR_LIST=""
GOCACHE_LIST=""
SMOKE_LIST=""
CROSS_LINUX_LIST=""
CROSS_WINDOWS_LIST=""
STRIPPED_BIN_BYTES="null"
APP_BUNDLE_BYTES="null"
FRESH_GOCACHE=""

if [ "$OS_NAME" = "Darwin" ]; then
  CLEAN_TARGET="./examples/smoke-app"
else
  CLEAN_TARGET="./cmd/gouri"
  echo "==> [2-5/6] Non-macOS host ($OS_NAME): measuring cross-platform clean build of ./cmd/gouri..."
fi

echo "==> [2/6] Clean build of $CLEAN_TARGET (fresh GOCACHE per run, CGO_ENABLED=0, RUNS=$RUNS)..."
run=1
while [ "$run" -le "$RUNS" ]; do
  FRESH_GOCACHE="$TMP_DIR/gocache-$run"
  mkdir -p "$FRESH_GOCACHE"
  CLEAN_BIN="$TMP_DIR/clean-bin-$run"
  t0="$(now_ns)"
  GOCACHE="$FRESH_GOCACHE" CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$CLEAN_BIN" "$CLEAN_TARGET"
  t1="$(now_ns)"
  CLEAN_LIST="$CLEAN_LIST $(elapsed_ms "$t0" "$t1")"
  GOCACHE_LIST="$GOCACHE_LIST $(dir_bytes "$FRESH_GOCACHE")"
  STRIPPED_BIN_BYTES="$(python3 -c 'import os, sys; print(os.path.getsize(sys.argv[1]))' "$CLEAN_BIN")"
  run=$((run + 1))
done
# FRESH_GOCACHE now holds the last clean run's cache: warm for incremental.

if [ "$OS_NAME" = "Darwin" ]; then
  echo "==> [3/6] Warm incremental rebuild after 1-line touch (isolated temp copy, RUNS=$RUNS)..."
  INCR_REPO="$TMP_DIR/incr-repo"
  mkdir -p "$INCR_REPO"
  cp "$REPO_ROOT/go.mod" "$REPO_ROOT/go.sum" "$INCR_REPO/"
  cp -R "$REPO_ROOT/pkg" "$REPO_ROOT/examples" "$INCR_REPO/"
  printf '\nvar reproBenchMarker = 0\n' >> "$INCR_REPO/examples/smoke-app/main.go"
  # Prime cache for the isolated copy path.
  (cd "$INCR_REPO" && GOCACHE="$FRESH_GOCACHE" CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TMP_DIR/smoke-app-warm" ./examples/smoke-app)
  run=1
  while [ "$run" -le "$RUNS" ]; do
    # 1-line edit (new marker value each run) + timed incremental rebuild.
    python3 - "$INCR_REPO/examples/smoke-app/main.go" "$run" <<'PYEOF'
import pathlib, re, sys
p = pathlib.Path(sys.argv[1])
p.write_text(re.sub(r"var reproBenchMarker = \d+", f"var reproBenchMarker = {sys.argv[2]}", p.read_text()))
PYEOF
    t0="$(now_ns)"
    (cd "$INCR_REPO" && GOCACHE="$FRESH_GOCACHE" CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TMP_DIR/smoke-app-incr" ./examples/smoke-app)
    t1="$(now_ns)"
    INCR_LIST="$INCR_LIST $(elapsed_ms "$t0" "$t1")"
    run=$((run + 1))
  done

  echo "==> [4/6] Packaging stripped .app bundle via gouri build..."
  GOURI_CLI="$TMP_DIR/gouri"
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$GOURI_CLI" ./cmd/gouri
  "$GOURI_CLI" build --dir "$REPO_ROOT/examples/smoke-app" --out "$TMP_DIR/bundle-out" --json >"$TMP_DIR/build.json"
  APP_BUNDLE_PATH="$(python3 -c 'import json, sys; print(json.load(open(sys.argv[1]))["bundlePath"])' "$TMP_DIR/build.json")"
  APP_BUNDLE_BYTES="$(dir_bytes "$APP_BUNDLE_PATH")"

  echo "==> [5/6] Running gouri dev --dir examples/smoke-app --smoke-test (RUNS=$RUNS)..."
  run=1
  while [ "$run" -le "$RUNS" ]; do
    t0="$(now_ns)"
    "$GOURI_CLI" dev --dir "$REPO_ROOT/examples/smoke-app" --smoke-test --timeout 10s >"$TMP_DIR/smoke.out" 2>"$TMP_DIR/smoke.err"
    t1="$(now_ns)"
    if ! grep -q '"smoke.pass"' "$TMP_DIR/smoke.err"; then
      echo "FAIL: gouri dev --smoke-test did not emit smoke.pass" >&2
      cat "$TMP_DIR/smoke.err" >&2
      exit 1
    fi
    SMOKE_LIST="$SMOKE_LIST $(elapsed_ms "$t0" "$t1")"
    run=$((run + 1))
  done
fi

echo "==> [6/6] Measuring CGO_ENABLED=0 cross-compile times (linux/amd64 & windows/amd64, warm default GOCACHE, RUNS=$RUNS)..."
CROSS_PKGS=(./pkg/core ./pkg/ipc ./pkg/migrate ./pkg/plugin ./pkg/protocol ./pkg/runtime)

run=1
while [ "$run" -le "$RUNS" ]; do
  t0="$(now_ns)"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build "${CROSS_PKGS[@]}"
  t1="$(now_ns)"
  CROSS_LINUX_LIST="$CROSS_LINUX_LIST $(elapsed_ms "$t0" "$t1")"

  t0="$(now_ns)"
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build "${CROSS_PKGS[@]}"
  t1="$(now_ns)"
  CROSS_WINDOWS_LIST="$CROSS_WINDOWS_LIST $(elapsed_ms "$t0" "$t1")"
  run=$((run + 1))
done

TOTAL_END_NS="$(now_ns)"
TOTAL_WALL_MS="$(elapsed_ms "$TOTAL_START_NS" "$TOTAL_END_NS")"

python3 - "$OUT_JSON" \
  "$DATE_UTC" "$GIT_SHA" "$OS_NAME" "$OS_VERSION" "$ARCH_NAME" "$CPU_MODEL" "$CPU_CORES" "$GO_VERSION" \
  "$RUNS" "$CLEAN_TARGET" "$CLEAN_LIST" "$INCR_LIST" "$GOCACHE_LIST" "$STRIPPED_BIN_BYTES" "$APP_BUNDLE_BYTES" \
  "$SMOKE_LIST" "$CROSS_LINUX_LIST" "$CROSS_WINDOWS_LIST" "$TOTAL_WALL_MS" <<'PY'
import json
import sys

(
    out_json,
    date_utc,
    git_sha,
    os_name,
    os_version,
    arch_name,
    cpu_model,
    cpu_cores,
    go_version,
    runs_count,
    clean_target,
    clean_list,
    incr_list,
    gocache_list,
    stripped_bin_bytes,
    app_bundle_bytes,
    smoke_list,
    cross_linux_list,
    cross_windows_list,
    total_wall_ms,
) = sys.argv[1:]

def parse_num(v):
    if v == "null":
        return None
    if "." in v:
        return float(v)
    return int(v)

import statistics

def parse_list(v):
    return [float(x) for x in v.split()]

def summarize(values):
    if not values:
        return None
    return {
        "values": values,
        "median": statistics.median(values),
        "min": min(values),
        "max": max(values),
        "count": len(values),
    }

clean_s = summarize(parse_list(clean_list))
incr_s = summarize(parse_list(incr_list))
gocache_s = summarize([int(float(x)) for x in gocache_list.split()])
smoke_s = summarize(parse_list(smoke_list))
linux_s = summarize(parse_list(cross_linux_list))
windows_s = summarize(parse_list(cross_windows_list))

clean_v = clean_s["median"] if clean_s else None
incr_v = incr_s["median"] if incr_s else None
gocache_b = int(gocache_s["median"]) if gocache_s else 0
bin_b = parse_num(stripped_bin_bytes)
bundle_b = parse_num(app_bundle_bytes)
smoke_v = smoke_s["median"] if smoke_s else None
linux_v = linux_s["median"] if linux_s else None
windows_v = windows_s["median"] if windows_s else None
total_v = float(total_wall_ms)
runs_n = int(runs_count)

report = {
    "timestamp_utc": date_utc,
    "git_sha": git_sha,
    "host": {
        "os": os_name,
        "os_version": os_version.strip(),
        "arch": arch_name,
        "cpu": cpu_model.strip(),
        "cores": int(cpu_cores) if cpu_cores.isdigit() else 0,
        "go_version": go_version.strip(),
    },
    "metrics": {
        "clean_build_target": clean_target,
        "clean_build_ms": clean_v,
        "incremental_build_ms": incr_v,
        "gocache_bytes": gocache_b,
        "gocache_mib": round(gocache_b / (1024 * 1024), 2),
        "stripped_binary_bytes": bin_b,
        "stripped_binary_mib": round(bin_b / (1024 * 1024), 2) if bin_b is not None else None,
        "app_bundle_bytes": bundle_b,
        "app_bundle_mib": round(bundle_b / (1024 * 1024), 2) if bundle_b is not None else None,
        "smoke_test_wall_ms": smoke_v,
        "cross_compile_linux_amd64_ms": linux_v,
        "cross_compile_windows_amd64_ms": windows_v,
        "total_bench_wall_ms": total_v,
    },
    "runs": {
        "count": runs_n,
        "note": "metrics.* are medians when count > 1; values below are the raw runs",
        "clean_build_ms": clean_s,
        "incremental_build_ms": incr_s,
        "gocache_bytes": gocache_s,
        "smoke_test_wall_ms": smoke_s,
        "cross_compile_linux_amd64_ms": linux_s,
        "cross_compile_windows_amd64_ms": windows_s,
    },
}

with open(out_json, "w", encoding="utf-8") as f:
    json.dump(report, f, indent=2)
    f.write("\n")

def fmt_ms(v):
    if v is None:
        return "n/a (macOS only)"
    if v >= 1000.0:
        return f"{v / 1000.0:.3f} s ({v:.1f} ms)"
    return f"{v:.1f} ms"

def fmt_mib(b):
    if b is None:
        return "n/a (macOS only)"
    return f"{b / (1024 * 1024):.2f} MiB ({b:,} B)"

print()
print("### Gouri Reproducible Benchmark Results")
print()
print(f"- **Host:** {os_version.strip()} (`{arch_name}`, {cpu_model.strip()}, {cpu_cores} cores)")
print(f"- **Toolchain:** `{go_version.strip()}` (`CGO_ENABLED=0`) · commit `{git_sha}`")
print()
print("| Metric | Measured Result |")
print("| --- | --- |")
def fmt_summary(summary, fmt):
    if summary is None:
        return fmt(None)
    if summary["count"] > 1:
        return f"{fmt(summary['median'])} (median of {summary['count']}, range {fmt(summary['min'])}-{fmt(summary['max'])})"
    return fmt(summary["median"])

print(f"| Clean build (`{clean_target}`, fresh `GOCACHE` per run, `-s -w`) | **{fmt_summary(clean_s, fmt_ms)}** |")
print(f"| Warm incremental rebuild (1-line edit) | **{fmt_summary(incr_s, fmt_ms)}** |")
print(f"| Populated `GOCACHE` disk size | **{fmt_summary(gocache_s, fmt_mib)}** |")
print(f"| Stripped binary size (`-s -w`) | **{fmt_mib(bin_b)}** |")
print(f"| Stripped `.app` bundle size (`gouri build`) | **{fmt_mib(bundle_b)}** |")
print(f"| `gouri dev --smoke-test` wall time (build + WKWebView + IPC) | **{fmt_summary(smoke_s, fmt_ms)}** |")
print(f"| Cross-compile `linux/amd64` (`CGO_ENABLED=0`, 6 core pkgs) | **{fmt_summary(linux_s, fmt_ms)}** |")
print(f"| Cross-compile `windows/amd64` (`CGO_ENABLED=0`, 6 core pkgs) | **{fmt_summary(windows_s, fmt_ms)}** |")
print(f"| Total benchmark wall time | **{fmt_ms(total_v)}** |")
print()
print(f"Saved JSON report to: benchmarks/repro/last_run.json")
PY
