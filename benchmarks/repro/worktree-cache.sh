#!/usr/bin/env bash
set -euo pipefail

# 20-worktree shared-GOCACHE measurement for Gouri (CGO_ENABLED=0).
# Usage:
#   git clone https://github.com/choism4/gouri && cd gouri && bash benchmarks/repro/worktree-cache.sh
#   WORKTREES=5 bash benchmarks/repro/worktree-cache.sh   # quicker check
#
# What this measures (the gouri side of the disk claim in
# docs/benchmarks/methodology.md):
#   1. Sequential: create N git worktrees of this repo at HEAD, build each
#      once against ONE fresh shared GOCACHE, and record build time plus
#      cache size after every worktree. If the cache is truly shared, its
#      size stays roughly flat after worktree #1 instead of multiplying.
#   2. Concurrent: repeat against another fresh shared GOCACHE with all
#      worktrees building in parallel (the parallel-agent scenario), and
#      record wall time and final cache size.
#
# What this does NOT measure: the Tauri side. There is no Rust toolchain
# assumption here, so no per-worktree target/ sum is produced. Pair the
# shared-GOCACHE figure below with a same-app Tauri target/ measurement
# before quoting a ratio; see the protocol in the methodology doc.
#
# Env:
#   WORKTREES     number of worktrees (default 20)
#   TARGET        package to build in each worktree (default ./cmd/gouri)
#   PARALLEL      max concurrent builds in phase 2 (default: all worktrees)
#   EDIT_FILE     optional file relative to worktree root to inject a unique
#                 one-line ping() marker per worktree
#   JSONL_OUT     optional path to append one JSONL record per worktree
#   MIN_FREE_GIB  optional free-space floor (stops before a worktree if below)
#   NICE_LEVEL    optional nice -n level for go build (e.g. 15)
#   TMPDIR / GOCACHE / GOTMPDIR are honoured as base locations when set:
#   temp worktrees go under TMPDIR, the fresh shared caches are created
#   under GOCACHE if set (never the cache itself, so an existing cache is
#   not polluted or measured), and GOTMPDIR is passed through to go build.
#
# No GUI/WebView is launched. Writes JSON to
# benchmarks/repro/worktree_last_run.json (gitignored) and prints a
# Markdown summary.

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_ROOT"

OUT_JSON="$REPO_ROOT/benchmarks/repro/worktree_last_run.json"
mkdir -p "$(dirname "$OUT_JSON")"

if ! command -v go >/dev/null 2>&1; then
  echo "FAIL: go toolchain not found in PATH" >&2
  exit 1
fi
if ! command -v python3 >/dev/null 2>&1; then
  echo "FAIL: python3 is required for timing and JSON formatting" >&2
  exit 1
fi

# Fall back to a writable user cache if the default GOMODCACHE is a dangling symlink.
DEFAULT_MODCACHE="$(go env GOMODCACHE)"
if [ -L "$DEFAULT_MODCACHE" ] && [ ! -e "$DEFAULT_MODCACHE" ]; then
  export GOMODCACHE="${XDG_CACHE_HOME:-$HOME/Library/Caches}/go-mod"
fi

WORKTREES="${WORKTREES:-20}"
TARGET="${TARGET:-./cmd/gouri}"
PARALLEL="${PARALLEL:-$WORKTREES}"
EDIT_FILE="${EDIT_FILE:-}"
JSONL_OUT="${JSONL_OUT:-}"
MIN_FREE_GIB="${MIN_FREE_GIB:-0}"
NICE_LEVEL="${NICE_LEVEL:-0}"
for v in "$WORKTREES" "$PARALLEL"; do
  case "$v" in
    ''|*[!0-9]*)
      echo "FAIL: WORKTREES and PARALLEL must be positive integers" >&2
      exit 1
      ;;
  esac
  if [ "$v" -lt 1 ]; then
    echo "FAIL: WORKTREES and PARALLEL must be positive integers" >&2
    exit 1
  fi
done
if [ "$PARALLEL" -gt "$WORKTREES" ]; then
  PARALLEL="$WORKTREES"
fi

TMP_BASE="${TMPDIR:-/tmp}"
CACHE_BASE="${GOCACHE:-$TMP_BASE}"
mkdir -p "$TMP_BASE" "$CACHE_BASE"
TMP_DIR="$(mktemp -d "$TMP_BASE/gouri-worktree-bench.XXXXXX")"
SEQ_CACHE="$(mktemp -d "$CACHE_BASE/gouri-worktree-seq-cache.XXXXXX")"
CONC_CACHE="$(mktemp -d "$CACHE_BASE/gouri-worktree-conc-cache.XXXXXX")"

MODE="copy"
cleanup() {
  if [ "$MODE" = "git-worktree" ]; then
    i=1
    while [ "$i" -le "$WORKTREES" ]; do
      git -C "$REPO_ROOT" worktree remove --force "$TMP_DIR/wt-$i" >/dev/null 2>&1 || true
      i=$((i + 1))
    done
    git -C "$REPO_ROOT" worktree prune >/dev/null 2>&1 || true
  fi
  rm -rf "$TMP_DIR" "$SEQ_CACHE" "$CONC_CACHE"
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

du_bytes() {
  du -sk "$1" | awk '{print $1 * 1024}'
}

free_bytes() {
  python3 -c 'import shutil, sys; print(shutil.disk_usage(sys.argv[1]).free)' "$1"
}

apply_edit() {
  # $1 = worktree dir, $2 = marker
  [ -n "$EDIT_FILE" ] || return 0
  python3 - "$1/$EDIT_FILE" "$2" <<'PY'
import re, sys
path, marker = sys.argv[1], sys.argv[2]
text = open(path, encoding="utf-8").read()
new_text, count = re.subn(r'return\s+"pong(?:-[^"]*)?:\s*"\s*\+\s*args\.Msg', f'return "pong-{marker}: " + args.Msg', text)
if count != 1:
    raise SystemExit(f"FAIL: expected 1 ping return match in {path}, got {count}")
open(path, "w", encoding="utf-8").write(new_text)
PY
}

append_jsonl() {
  [ -n "$JSONL_OUT" ] || return 0
  mkdir -p "$(dirname "$JSONL_OUT")"
  python3 - "$JSONL_OUT" "$@" <<'PY'
import json, os, sys
from datetime import datetime, timezone
out, wt, b, elapsed_s, free_b, marker = sys.argv[1:7]
rec = {
    "time_utc": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "side": "a",
    "setup": "gouri_shared_gocache",
    "worktree": int(wt),
    "bytes": int(b),
    "seconds": round(float(elapsed_s), 3),
    "free_bytes": int(free_b),
    "load_avg": [round(x, 2) for x in os.getloadavg()],
    "marker": marker or None,
}
with open(out, "a", encoding="utf-8") as f:
    f.write(json.dumps(rec, separators=(",", ":")) + "\n")
PY
}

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

echo "==> Creating $WORKTREES worktrees of $REPO_ROOT (target $TARGET)..."
if git -C "$REPO_ROOT" rev-parse --verify HEAD >/dev/null 2>&1; then
  MODE="git-worktree"
  i=1
  while [ "$i" -le "$WORKTREES" ]; do
    git -C "$REPO_ROOT" worktree add --detach "$TMP_DIR/wt-$i" HEAD >/dev/null 2>&1
    i=$((i + 1))
  done
else
  echo "    (no git HEAD here; falling back to plain copies, mode=copy)"
  MODE="copy"
  i=1
  while [ "$i" -le "$WORKTREES" ]; do
    python3 - "$REPO_ROOT" "$TMP_DIR/wt-$i" <<'PY'
import shutil, sys
shutil.copytree(
    sys.argv[1],
    sys.argv[2],
    ignore=shutil.ignore_patterns(".git", "node_modules", "last_run.json", "worktree_last_run.json"),
)
PY
    i=$((i + 1))
  done
fi

echo "==> Ensuring Go modules are downloaded (CGO_ENABLED=0)..."
CGO_ENABLED=0 go mod download

build_one() {
  # $1 = worktree dir, $2 = GOCACHE, $3 = output binary
  if [ "$NICE_LEVEL" -gt 0 ] 2>/dev/null && command -v nice >/dev/null 2>&1; then
    (cd "$1" && GOCACHE="$2" CGO_ENABLED=0 nice -n "$NICE_LEVEL" go build -trimpath -ldflags="-s -w" -o "$3" "$TARGET")
  else
    (cd "$1" && GOCACHE="$2" CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$3" "$TARGET")
  fi
}

echo "==> [1/2] Sequential builds, one shared fresh GOCACHE..."
SEQ_MS_LIST=""
SEQ_CACHE_LIST=""
ACTUAL_SEQ=0
i=1
while [ "$i" -le "$WORKTREES" ]; do
  if [ "$MIN_FREE_GIB" != "0" ]; then
    FREE_NOW="$(free_bytes "$TMP_BASE")"
    if ! python3 -c "import sys; sys.exit(0 if int(sys.argv[1]) / (1024**3) >= float(sys.argv[2]) else 1)" "$FREE_NOW" "$MIN_FREE_GIB"; then
      echo "STOP before wt-$i: free space below MIN_FREE_GIB=$MIN_FREE_GIB" >&2
      break
    fi
  fi
  MARKER=""
  if [ -n "$EDIT_FILE" ]; then
    MARKER="GOURI_WT_SEQ_${i}"
    apply_edit "$TMP_DIR/wt-$i" "$MARKER"
  fi
  t0="$(now_ns)"
  build_one "$TMP_DIR/wt-$i" "$SEQ_CACHE" "$TMP_DIR/bin-seq-$i"
  t1="$(now_ns)"
  MS="$(elapsed_ms "$t0" "$t1")"
  SEC="$(python3 -c "print($MS / 1000.0)")"
  CB="$(dir_bytes "$SEQ_CACHE")"
  SEQ_MS_LIST="$SEQ_MS_LIST $MS"
  SEQ_CACHE_LIST="$SEQ_CACHE_LIST $CB"
  append_jsonl "$i" "$(du_bytes "$SEQ_CACHE")" "$SEC" "$(free_bytes "$TMP_BASE")" "$MARKER"
  ACTUAL_SEQ="$i"
  i=$((i + 1))
done

echo "==> [2/2] Concurrent builds (parallel=$PARALLEL), one shared fresh GOCACHE..."
CONC_START_NS="$(now_ns)"
running=0
i=1
while [ "$i" -le "$WORKTREES" ]; do
  (
    if build_one "$TMP_DIR/wt-$i" "$CONC_CACHE" "$TMP_DIR/bin-conc-$i" >"$TMP_DIR/conc-$i.log" 2>&1; then
      echo 0 >"$TMP_DIR/conc-$i.exit"
    else
      echo 1 >"$TMP_DIR/conc-$i.exit"
    fi
  ) &
  running=$((running + 1))
  if [ "$running" -ge "$PARALLEL" ]; then
    wait
    running=0
  fi
  i=$((i + 1))
done
wait
CONC_END_NS="$(now_ns)"
CONC_WALL_MS="$(elapsed_ms "$CONC_START_NS" "$CONC_END_NS")"
CONC_CACHE_BYTES="$(dir_bytes "$CONC_CACHE")"

i=1
while [ "$i" -le "$WORKTREES" ]; do
  if [ "$(cat "$TMP_DIR/conc-$i.exit")" != "0" ]; then
    echo "FAIL: concurrent build in worktree $i failed" >&2
    cat "$TMP_DIR/conc-$i.log" >&2
    exit 1
  fi
  i=$((i + 1))
done

python3 - "$OUT_JSON" \
  "$DATE_UTC" "$GIT_SHA" "$OS_NAME" "$OS_VERSION" "$ARCH_NAME" "$CPU_MODEL" "$CPU_CORES" "$GO_VERSION" \
  "$WORKTREES" "$TARGET" "$MODE" "$PARALLEL" "$SEQ_MS_LIST" "$SEQ_CACHE_LIST" \
  "$CONC_WALL_MS" "$CONC_CACHE_BYTES" <<'PY'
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
    worktrees,
    target,
    mode,
    parallel,
    seq_ms_list,
    seq_cache_list,
    conc_wall_ms,
    conc_cache_bytes,
) = sys.argv[1:]

seq_ms = [float(x) for x in seq_ms_list.split()]
seq_cache = [int(float(x)) for x in seq_cache_list.split()]
conc_wall = float(conc_wall_ms)
conc_cache = int(conc_cache_bytes)
n = int(worktrees)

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
    "worktrees": n,
    "target": target,
    "mode": mode,
    "sequential": {
        "build_ms_per_worktree": seq_ms,
        "cache_bytes_after_each_worktree": seq_cache,
        "first_build_ms": seq_ms[0] if seq_ms else None,
        "last_build_ms": seq_ms[-1] if seq_ms else None,
        "final_shared_gocache_bytes": seq_cache[-1] if seq_cache else None,
        "final_shared_gocache_mib": round(seq_cache[-1] / (1024 * 1024), 2) if seq_cache else None,
        "cache_growth_after_first_worktree_bytes": (seq_cache[-1] - seq_cache[0]) if len(seq_cache) > 1 else 0,
    },
    "concurrent": {
        "parallel": int(parallel),
        "wall_ms": conc_wall,
        "final_shared_gocache_bytes": conc_cache,
        "final_shared_gocache_mib": round(conc_cache / (1024 * 1024), 2),
    },
    "note": (
        "Gouri side only: one shared GOCACHE for all worktrees. "
        "No Tauri target/ measurement is included; do not quote a ratio "
        "from this file alone."
    ),
}

with open(out_json, "w", encoding="utf-8") as f:
    json.dump(report, f, indent=2)
    f.write("\n")

def fmt_ms(v):
    if v is None:
        return "n/a"
    if v >= 1000.0:
        return f"{v / 1000.0:.3f} s ({v:.1f} ms)"
    return f"{v:.1f} ms"

def fmt_mib(b):
    if b is None:
        return "n/a"
    return f"{b / (1024 * 1024):.2f} MiB ({b:,} B)"

print()
print(f"### Gouri {n}-Worktree Shared-GOCACHE Results")
print()
print(f"- **Host:** {os_version.strip()} (`{arch_name}`, {cpu_model.strip()}, {cpu_cores} cores)")
print(f"- **Toolchain:** `{go_version.strip()}` (`CGO_ENABLED=0`) · commit `{git_sha}` · mode `{mode}` · target `{target}`")
print()
print("| Metric | Measured Result |")
print("| --- | --- |")
print(f"| Worktree #1 build (cold shared `GOCACHE`) | **{fmt_ms(seq_ms[0] if seq_ms else None)}** |")
print(f"| Worktree #{n} build (warm shared `GOCACHE`) | **{fmt_ms(seq_ms[-1] if seq_ms else None)}** |")
print(f"| Shared `GOCACHE` after worktree #1 | **{fmt_mib(seq_cache[0] if seq_cache else None)}** |")
print(f"| Shared `GOCACHE` after all {n} worktrees (sequential) | **{fmt_mib(seq_cache[-1] if seq_cache else None)}** |")
print(f"| Cache growth from worktree #2..#{n} combined | **{fmt_mib(report['sequential']['cache_growth_after_first_worktree_bytes'])}** |")
print(f"| Concurrent wall time (parallel={parallel}, fresh shared `GOCACHE`) | **{fmt_ms(conc_wall)}** |")
print(f"| Shared `GOCACHE` after concurrent builds | **{fmt_mib(conc_cache)}** |")
print()
print("Gouri side only — no Tauri `target/` sum is measured by this script.")
print("Saved JSON report to: benchmarks/repro/worktree_last_run.json")
PY
