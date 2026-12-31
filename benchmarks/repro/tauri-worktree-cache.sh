#!/usr/bin/env bash
set -euo pipefail

# Tauri/Rust side of the 20-worktree disk measurement in
# docs/benchmarks/methodology.md. Pair with worktree-cache.sh (gouri side).
#
# Usage:
#   APP_DIR=/path/to/tauri-app bash benchmarks/repro/tauri-worktree-cache.sh
#   APP_DIR=/path/to/tauri-app WORKTREES=5 bash benchmarks/repro/tauri-worktree-cache.sh
#   APP_DIR=/path/to/tauri-app PHASE=concurrent bash benchmarks/repro/tauri-worktree-cache.sh
#
# What this measures:
#   N worktrees (git worktrees at HEAD when APP_DIR is a git checkout,
#   plain copies otherwise) of the SAME Tauri app, each built once with
#   `cargo build` (debug profile by default). Every worktree keeps its own
#   default target/ directory, exactly as parallel agents checking out
#   the app would. Reports per-worktree build time, per-worktree target/
#   size, and the summed target/ footprint.
#
# What this does NOT measure:
#   - The frontend build or `tauri build` bundling. `cargo build` only,
#     so the disk figure is a lower bound for a full Tauri dev setup.
#   - node_modules. Copies exclude it; git worktrees do not contain it
#     unless committed. Frontend deps are identical in both stacks and
#     must be excluded or counted symmetrically (methodology doc).
#   - sccache. If RUSTC_WRAPPER/sccache is active it is recorded in the
#     JSON, never enabled by this script. Workarounds are a separate
#     claim and must be reported separately.
#
# Env:
#   APP_DIR        Tauri app checkout (required). Manifest is detected at
#                  src-tauri/Cargo.toml, else Cargo.toml; override with
#                  MANIFEST_REL (path relative to APP_DIR).
#   WORKTREES      number of worktrees (default 20)
#   PHASE          sequential (default) or concurrent. Concurrent builds
#                  all worktrees at once (PARALLEL caps it) and records
#                  wall time; disk is summed the same way.
#   PARALLEL       max concurrent builds in PHASE=concurrent
#                  (default: all worktrees)
#   SHARED_TARGET  1 = point every worktree at ONE CARGO_TARGET_DIR.
#                  This is the "just share target/" workaround control:
#                  disk stops multiplying, but Cargo's file lock
#                  serializes the builds. Recorded in the JSON; never
#                  mix with the baseline.
#   CARGO_PROFILE  debug (default) or release
#   CARGO_BIN      cargo executable (default: cargo)
#   EDIT_FILE      optional file relative to worktree root to inject a unique
#                  one-line ping() marker per worktree
#   BIN_NAME       optional built binary name for marker verification
#   JSONL_OUT      optional path to append one JSONL record per worktree
#   MIN_FREE_GIB   optional free-space floor (stops before a worktree if below)
#   NICE_LEVEL     optional nice -n level for cargo build (e.g. 15)
#   OUT_JSON       result path (default:
#                  benchmarks/repro/tauri_worktree_last_run.json in this
#                  repo, gitignored)
#   KEEP           1 = keep the temp worktrees for inspection
#   TMPDIR         base location for temp worktrees when set
#
# WARNING: the baseline really builds N copies. For a large app that is
# N x target/ of disk (the headline app: ~3.7 GB x 20) and N cold Rust
# builds of time. Start with WORKTREES=3 to sanity-check, and check free
# disk first. No GUI/WebView is launched.

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

APP_DIR="${APP_DIR:-}"
WORKTREES="${WORKTREES:-20}"
PHASE="${PHASE:-sequential}"
PARALLEL="${PARALLEL:-$WORKTREES}"
SHARED_TARGET="${SHARED_TARGET:-0}"
CARGO_PROFILE="${CARGO_PROFILE:-debug}"
CARGO_BIN="${CARGO_BIN:-cargo}"
EDIT_FILE="${EDIT_FILE:-}"
BIN_NAME="${BIN_NAME:-}"
JSONL_OUT="${JSONL_OUT:-}"
MIN_FREE_GIB="${MIN_FREE_GIB:-0}"
NICE_LEVEL="${NICE_LEVEL:-0}"
OUT_JSON="${OUT_JSON:-$REPO_ROOT/benchmarks/repro/tauri_worktree_last_run.json}"
KEEP="${KEEP:-0}"

fail() { echo "FAIL: $1" >&2; exit 1; }

[ -n "$APP_DIR" ] || fail "APP_DIR is required (path to a Tauri app checkout)"
[ -d "$APP_DIR" ] || fail "APP_DIR is not a directory: $APP_DIR"
APP_DIR="$(cd "$APP_DIR" && pwd)"

case "$PHASE" in sequential|concurrent) ;; *) fail "PHASE must be sequential or concurrent" ;; esac
case "$CARGO_PROFILE" in debug|release) ;; *) fail "CARGO_PROFILE must be debug or release" ;; esac
case "$SHARED_TARGET" in 0|1) ;; *) fail "SHARED_TARGET must be 0 or 1" ;; esac
for v in "$WORKTREES" "$PARALLEL"; do
  case "$v" in ''|*[!0-9]*) fail "WORKTREES and PARALLEL must be positive integers" ;; esac
  [ "$v" -ge 1 ] || fail "WORKTREES and PARALLEL must be positive integers"
done
[ "$PARALLEL" -le "$WORKTREES" ] || PARALLEL="$WORKTREES"

command -v python3 >/dev/null 2>&1 || fail "python3 is required for timing and JSON formatting"
command -v "$CARGO_BIN" >/dev/null 2>&1 || fail "cargo not found: $CARGO_BIN (set CARGO_BIN)"

if [ -n "${MANIFEST_REL:-}" ]; then
  [ -f "$APP_DIR/$MANIFEST_REL" ] || fail "MANIFEST_REL not found under APP_DIR: $MANIFEST_REL"
elif [ -f "$APP_DIR/src-tauri/Cargo.toml" ]; then
  MANIFEST_REL="src-tauri/Cargo.toml"
elif [ -f "$APP_DIR/Cargo.toml" ]; then
  MANIFEST_REL="Cargo.toml"
else
  fail "no Cargo.toml at src-tauri/Cargo.toml or Cargo.toml under APP_DIR (set MANIFEST_REL)"
fi
MANIFEST_DIR_REL="$(dirname "$MANIFEST_REL")"

TMP_BASE="${TMPDIR:-/tmp}"
mkdir -p "$TMP_BASE" "$(dirname "$OUT_JSON")"
TMP_DIR="$(mktemp -d "$TMP_BASE/gouri-tauri-worktree-bench.XXXXXX")"
SHARED_TARGET_DIR="$TMP_DIR/shared-target"

MODE="copy"
cleanup() {
  if [ "$KEEP" = "1" ]; then
    echo "KEEP=1: temp worktrees left at $TMP_DIR" >&2
    return
  fi
  if [ "$MODE" = "git-worktree" ]; then
    i=1
    while [ "$i" -le "$WORKTREES" ]; do
      git -C "$APP_DIR" worktree remove --force "$TMP_DIR/wt-$i" >/dev/null 2>&1 || true
      i=$((i + 1))
    done
    git -C "$APP_DIR" worktree prune >/dev/null 2>&1 || true
  fi
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

now_ns() { python3 -c 'import time; print(time.perf_counter_ns())'; }
elapsed_ms() { python3 -c "print(round(($2 - $1) / 1_000_000.0, 2))"; }
dir_bytes() {
  python3 -c '
import os, sys
total = 0
for root, _, files in os.walk(sys.argv[1]):
    for f in files:
        fp = os.path.join(root, f)
        if os.path.isfile(fp) and not os.path.islink(fp):
            total += os.path.getsize(fp)
print(total)
' "$1"
}

du_bytes() {
  [ -d "$1" ] || { echo 0; return; }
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
new_text, count = re.subn(r'format!\("pong(?:-[^"]*)?:\s*\{msg\}"\)', f'format!("pong-{marker}: {{msg}}")', text)
if count != 1:
    raise SystemExit(f"FAIL: expected 1 ping format! match in {path}, got {count}")
open(path, "w", encoding="utf-8").write(new_text)
PY
}

append_jsonl() {
  [ -n "$JSONL_OUT" ] || return 0
  mkdir -p "$(dirname "$JSONL_OUT")"
  python3 - "$JSONL_OUT" "$@" <<'PY'
import json, os, sys
from datetime import datetime, timezone
out, side, setup, wt, b, elapsed_s, free_b, marker, lock_waited = sys.argv[1:10]
rec = {
    "time_utc": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "side": side,
    "setup": setup,
    "worktree": int(wt),
    "bytes": int(b),
    "seconds": round(float(elapsed_s), 3),
    "free_bytes": int(free_b),
    "load_avg": [round(x, 2) for x in os.getloadavg()],
    "marker": marker or None,
    "lock_waited": lock_waited == "1",
}
with open(out, "a", encoding="utf-8") as f:
    f.write(json.dumps(rec, separators=(",", ":")) + "\n")
PY
}

OS_NAME="$(uname -s)"
ARCH_NAME="$(uname -m)"
DATE_UTC="$(date -u +"%Y-%m-%dT%H:%M:%SZ")"
APP_GIT_SHA="$(git -C "$APP_DIR" rev-parse --short HEAD 2>/dev/null || echo unknown)"
CARGO_VERSION="$("$CARGO_BIN" --version 2>/dev/null || echo unknown)"
RUSTC_VERSION="$(rustc --version 2>/dev/null || echo unknown)"
if [ "$OS_NAME" = "Darwin" ]; then
  CPU_MODEL="$(sysctl -n machdep.cpu.brand_string 2>/dev/null || echo unknown)"
  CPU_CORES="$(sysctl -n hw.ncpu 2>/dev/null || echo 0)"
  OS_VERSION="$(sw_vers -productName 2>/dev/null || echo macOS) $(sw_vers -productVersion 2>/dev/null || echo '')"
else
  CPU_MODEL="$(awk -F: '/model name/{gsub(/^[ \t]+/, "", $2); print $2; exit}' /proc/cpuinfo 2>/dev/null || echo unknown)"
  CPU_CORES="$(nproc 2>/dev/null || echo 0)"
  OS_VERSION="$OS_NAME $(uname -r)"
fi

FREE_BYTES="$(python3 -c 'import shutil,sys; print(shutil.disk_usage(sys.argv[1]).free)' "$TMP_BASE")"
echo "==> App: $APP_DIR (manifest $MANIFEST_REL, commit $APP_GIT_SHA)"
echo "==> $WORKTREES worktrees, phase=$PHASE, profile=$CARGO_PROFILE, shared_target=$SHARED_TARGET"
echo "==> Free disk under $TMP_BASE: $(python3 -c "print(f'{$FREE_BYTES / (1024**3):.1f} GiB')") — baseline needs roughly WORKTREES x one target/"

echo "==> Creating $WORKTREES worktrees..."
if git -C "$APP_DIR" rev-parse --verify HEAD >/dev/null 2>&1; then
  MODE="git-worktree"
  i=1
  while [ "$i" -le "$WORKTREES" ]; do
    git -C "$APP_DIR" worktree add --detach "$TMP_DIR/wt-$i" HEAD >/dev/null 2>&1 \
      || fail "git worktree add failed for wt-$i (dirty checkout or stale worktree registration?)"
    i=$((i + 1))
  done
else
  echo "    (no git HEAD in APP_DIR; falling back to plain copies, mode=copy)"
  MODE="copy"
  i=1
  while [ "$i" -le "$WORKTREES" ]; do
    python3 - "$APP_DIR" "$TMP_DIR/wt-$i" <<'PY'
import shutil, sys
shutil.copytree(
    sys.argv[1],
    sys.argv[2],
    ignore=shutil.ignore_patterns(
        ".git", "node_modules", "target",
        "last_run.json", "worktree_last_run.json", "tauri_worktree_last_run.json",
    ),
)
PY
    i=$((i + 1))
  done
fi

build_one() {
  # $1 = worktree dir. Always pass CARGO_TARGET_DIR explicitly so a host
  # ~/.cargo/config.toml [build] target-dir cannot silently merge baseline runs.
  local tdir
  tdir="$(target_dir_of "$1")"
  local -a cmd=("$CARGO_BIN" build --locked --manifest-path "$MANIFEST_REL")
  if [ "$CARGO_PROFILE" = "release" ]; then
    cmd+=(--release)
  fi
  if [ "$NICE_LEVEL" -gt 0 ] 2>/dev/null && command -v nice >/dev/null 2>&1; then
    (cd "$1" && CARGO_TARGET_DIR="$tdir" nice -n "$NICE_LEVEL" "${cmd[@]}")
  else
    (cd "$1" && CARGO_TARGET_DIR="$tdir" "${cmd[@]}")
  fi
}

target_dir_of() {
  if [ "$SHARED_TARGET" = "1" ]; then
    echo "$SHARED_TARGET_DIR"
  elif [ "$MANIFEST_DIR_REL" = "." ]; then
    echo "$1/target"
  else
    echo "$1/$MANIFEST_DIR_REL/target"
  fi
}

MS_LIST=""
TARGET_LIST=""
WALL_MS=""

if [ "$PHASE" = "sequential" ]; then
  echo "==> Sequential builds (each worktree cold)..."
  WALL_START="$(now_ns)"
  TOTAL_DU_BYTES=0
  SIDE_ID="b"
  SETUP_ID="tauri_per_worktree_target"
  if [ "$SHARED_TARGET" = "1" ]; then
    SIDE_ID="c"
    SETUP_ID="tauri_shared_target"
  fi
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
      MARKER="TAURI_WT_${SIDE_ID}_${i}"
      apply_edit "$TMP_DIR/wt-$i" "$MARKER"
    fi
    t0="$(now_ns)"
    build_one "$TMP_DIR/wt-$i" >"$TMP_DIR/build-$i.log" 2>&1 || {
      echo "FAIL: cargo build failed in worktree $i" >&2; tail -n 40 "$TMP_DIR/build-$i.log" >&2; exit 1; }
    t1="$(now_ns)"
    MS="$(elapsed_ms "$t0" "$t1")"
    SEC="$(python3 -c "print($MS / 1000.0)")"
    TDIR="$(target_dir_of "$TMP_DIR/wt-$i")"
    MS_LIST="$MS_LIST $MS"
    TARGET_LIST="$TARGET_LIST $(dir_bytes "$TDIR")"
    CUR_DU="$(du_bytes "$TDIR")"
    if [ "$SHARED_TARGET" = "1" ]; then
      TOTAL_DU_BYTES="$CUR_DU"
    else
      TOTAL_DU_BYTES=$((TOTAL_DU_BYTES + CUR_DU))
    fi
    LOCKED=0
    grep -q "Blocking waiting for file lock" "$TMP_DIR/build-$i.log" && LOCKED=1 || true
    append_jsonl "$SIDE_ID" "$SETUP_ID" "$i" "$TOTAL_DU_BYTES" "$SEC" "$(free_bytes "$TMP_BASE")" "$MARKER" "$LOCKED"
    echo "    wt-$i done"
    i=$((i + 1))
  done
  WALL_MS="$(elapsed_ms "$WALL_START" "$(now_ns)")"
else
  echo "==> Concurrent builds (parallel=$PARALLEL, each worktree cold)..."
  i=1
  while [ "$i" -le "$WORKTREES" ]; do
    if [ -n "$EDIT_FILE" ]; then
      apply_edit "$TMP_DIR/wt-$i" "TAURI_WT_CONC_${i}"
    fi
    i=$((i + 1))
  done
  WALL_START="$(now_ns)"
  running=0
  i=1
  while [ "$i" -le "$WORKTREES" ]; do
    (
      t0="$(now_ns)"
      if build_one "$TMP_DIR/wt-$i" >"$TMP_DIR/build-$i.log" 2>&1; then echo 0 >"$TMP_DIR/build-$i.exit";
      else echo 1 >"$TMP_DIR/build-$i.exit"; fi
      elapsed_ms "$t0" "$(now_ns)" >"$TMP_DIR/build-$i.ms"
    ) &
    running=$((running + 1))
    if [ "$running" -ge "$PARALLEL" ]; then wait; running=0; fi
    i=$((i + 1))
  done
  wait
  WALL_MS="$(elapsed_ms "$WALL_START" "$(now_ns)")"
  LOCK_WAIT_COUNT=0
  i=1
  while [ "$i" -le "$WORKTREES" ]; do
    if [ "$(cat "$TMP_DIR/build-$i.exit")" != "0" ]; then
      echo "FAIL: cargo build failed in worktree $i" >&2; tail -n 40 "$TMP_DIR/build-$i.log" >&2; exit 1
    fi
    if grep -q "Blocking waiting for file lock" "$TMP_DIR/build-$i.log"; then
      LOCK_WAIT_COUNT=$((LOCK_WAIT_COUNT + 1))
    fi
    MS_LIST="$MS_LIST $(cat "$TMP_DIR/build-$i.ms")"
    TARGET_LIST="$TARGET_LIST $(dir_bytes "$(target_dir_of "$TMP_DIR/wt-$i")")"
    i=$((i + 1))
  done
  echo "    Lock waits ('Blocking waiting for file lock'): $LOCK_WAIT_COUNT/$WORKTREES"
fi

python3 - "$OUT_JSON" \
  "$DATE_UTC" "$APP_GIT_SHA" "$OS_NAME" "$OS_VERSION" "$ARCH_NAME" "$CPU_MODEL" "$CPU_CORES" \
  "$CARGO_VERSION" "$RUSTC_VERSION" "$WORKTREES" "$MODE" "$PHASE" "$PARALLEL" \
  "$SHARED_TARGET" "$CARGO_PROFILE" "$MANIFEST_REL" \
  "${RUSTC_WRAPPER:-}" "${SCCACHE_DIR:-}" \
  "$MS_LIST" "$TARGET_LIST" "$WALL_MS" <<'PY'
import json
import sys

(out_json, date_utc, app_sha, os_name, os_version, arch_name, cpu_model,
 cpu_cores, cargo_version, rustc_version, worktrees, mode, phase, parallel,
 shared_target, profile, manifest_rel, rustc_wrapper, sccache_dir,
 ms_list, target_list, wall_ms) = sys.argv[1:]

ms = [float(x) for x in ms_list.split()]
targets = [int(float(x)) for x in target_list.split()]
n = int(worktrees)
shared = shared_target == "1"
# With a shared target dir every entry measures the same directory;
# the footprint is that directory once, not n times.
total_target = targets[-1] if (shared and targets) else sum(targets)

report = {
    "timestamp_utc": date_utc,
    "app_git_sha": app_sha,
    "host": {
        "os": os_name,
        "os_version": os_version.strip(),
        "arch": arch_name,
        "cpu": cpu_model.strip(),
        "cores": int(cpu_cores) if cpu_cores.isdigit() else 0,
        "cargo_version": cargo_version.strip(),
        "rustc_version": rustc_version.strip(),
    },
    "worktrees": n,
    "mode": mode,
    "phase": phase,
    "parallel": int(parallel) if phase == "concurrent" else 1,
    "shared_target_dir": shared,
    "cargo_profile": profile,
    "manifest": manifest_rel,
    "rustc_wrapper": rustc_wrapper or None,
    "sccache_dir_env": sccache_dir or None,
    "build_ms_per_worktree": ms,
    "target_bytes_per_worktree": targets,
    "total_target_bytes": total_target,
    "total_target_gib": round(total_target / (1024 ** 3), 3),
    "mean_target_bytes": round(total_target / n) if (n and not shared) else None,
    "wall_ms": float(wall_ms),
    "note": (
        "Tauri/Rust side only: cargo build per worktree, frontend build "
        "and node_modules excluded, so disk is a lower bound. "
        + ("SHARED_TARGET control run: one CARGO_TARGET_DIR, builds "
           "serialize on Cargo's file lock; do not mix with baseline. "
           if shared else
           "Baseline: per-worktree target/, no shared CARGO_TARGET_DIR. ")
        + "Pair with worktree_last_run.json (gouri shared GOCACHE) from "
          "the same machine before quoting a ratio."
    ),
}

with open(out_json, "w", encoding="utf-8") as f:
    json.dump(report, f, indent=2)
    f.write("\n")

def fmt_ms(v):
    return f"{v / 1000.0:.3f} s ({v:.1f} ms)" if v >= 1000.0 else f"{v:.1f} ms"

def fmt_gib(b):
    return f"{b / (1024 ** 3):.3f} GiB ({b:,} B)"

print()
print(f"### Tauri {n}-Worktree target/ Results ({phase}"
      + (", SHARED_TARGET control" if shared else ", baseline") + ")")
print()
print(f"- **Host:** {os_version.strip()} (`{arch_name}`, {cpu_model.strip()}, {cpu_cores} cores)")
print(f"- **Toolchain:** `{cargo_version.strip()}` · `{rustc_version.strip()}` · profile `{profile}` · app commit `{app_sha}` · mode `{mode}`")
if rustc_wrapper:
    print(f"- **RUSTC_WRAPPER active:** `{rustc_wrapper}` — workaround run, report separately")
print()
print("| Metric | Measured Result |")
print("| --- | --- |")
print(f"| Worktree #1 build (cold `target/`) | **{fmt_ms(ms[0])}** |")
print(f"| Worktree #{n} build | **{fmt_ms(ms[-1])}** |")
print(f"| Wall time ({phase}) | **{fmt_ms(float(wall_ms))}** |")
if not shared:
    print(f"| Mean `target/` per worktree | **{fmt_gib(report['mean_target_bytes'])}** |")
print(f"| Total `target/` footprint ({'shared once' if shared else f'sum of {n}'}) | **{fmt_gib(total_target)}** |")
print()
print("Tauri side only — frontend build and node_modules excluded (lower bound).")
print(f"Saved JSON report to: {out_json}")
PY
