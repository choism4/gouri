#!/usr/bin/env python3
"""Alternating side-by-side build & size benchmark for a Gouri + Tauri pair.

Measures clean release build, 1-line warm incremental rebuild, and stripped
binary / .app bundle size. Alternates Gouri and Tauri across RUNS iterations,
records 1m/5m/15m load averages around each run, and saves raw runs plus
median/min/max summaries to JSON.

No GUI window is launched.
"""

from __future__ import annotations

import argparse
import json
import os
import platform
import re
import shutil
import statistics
import subprocess
import sys
import tempfile
import time
from datetime import datetime, timezone
from pathlib import Path


def now_ns() -> int:
    return time.perf_counter_ns()


def load_avg() -> list[float]:
    try:
        return [round(x, 2) for x in os.getloadavg()]
    except OSError:
        return []


def dir_bytes(path: Path) -> int:
    total = 0
    for root, _, files in os.walk(path):
        for name in files:
            fp = Path(root) / name
            if fp.is_file() and not fp.is_symlink():
                total += fp.stat().st_size
    return total


def free_gib(path: Path) -> float:
    return shutil.disk_usage(path).free / (1024 ** 3)


def check_disk_floor(path: Path, min_gib: float) -> float:
    free = free_gib(path)
    if free < min_gib:
        raise RuntimeError(
            f"Free space under {path} is {free:.2f} GiB, below floor {min_gib:.2f} GiB"
        )
    return round(free, 2)


def run_cmd(cmd: list[str], cwd: Path, env: dict[str, str]) -> float:
    t0 = now_ns()
    proc = subprocess.run(cmd, cwd=cwd, env=env, capture_output=True, text=True)
    t1 = now_ns()
    if proc.returncode != 0:
        sys.stderr.write(f"FAIL: {' '.join(cmd)} (cwd={cwd})\n")
        sys.stderr.write(proc.stderr[-4000:] + "\n")
        sys.stderr.write(proc.stdout[-2000:] + "\n")
        raise RuntimeError(f"command failed with exit {proc.returncode}")
    return round((t1 - t0) / 1_000_000.0, 2)


def summarize(values: list[float]) -> dict | None:
    if not values:
        return None
    return {
        "values": values,
        "median": round(statistics.median(values), 2),
        "min": round(min(values), 2),
        "max": round(max(values), 2),
        "count": len(values),
    }


def host_info() -> dict:
    info: dict = {
        "os": platform.system(),
        "arch": platform.machine(),
        "cpu_cores": os.cpu_count() or 0,
    }
    if info["os"] == "Darwin":
        for key, cmd in [
            ("os_version", ["sw_vers", "-productVersion"]),
            ("os_build", ["sw_vers", "-buildVersion"]),
            ("cpu", ["sysctl", "-n", "machdep.cpu.brand_string"]),
            ("memory_bytes", ["sysctl", "-n", "hw.memsize"]),
        ]:
            try:
                out = subprocess.check_output(cmd, text=True).strip()
                info[key] = int(out) if key == "memory_bytes" else out
            except Exception:
                pass
    try:
        info["go_version"] = subprocess.check_output(["go", "version"], text=True).strip()
    except Exception:
        pass
    try:
        info["rustc_version"] = subprocess.check_output(["rustc", "--version"], text=True).strip()
    except Exception:
        pass
    try:
        info["cargo_version"] = subprocess.check_output(["cargo", "--version"], text=True).strip()
    except Exception:
        pass
    return info


def mutate_go_marker(path: Path, run_idx: int) -> None:
    text = path.read_text(encoding="utf-8")
    if "var reproBenchMarker =" not in text:
        text += f"\nvar reproBenchMarker = {run_idx}\n"
    else:
        text = re.sub(r"var reproBenchMarker = \d+", f"var reproBenchMarker = {run_idx}", text)
    path.write_text(text, encoding="utf-8")


def mutate_rust_marker(path: Path, run_idx: int) -> None:
    text = path.read_text(encoding="utf-8")
    if "const REPRO_BENCH_MARKER: i32 =" not in text:
        text += f"\nconst REPRO_BENCH_MARKER: i32 = {run_idx};\n"
    else:
        text = re.sub(
            r"const REPRO_BENCH_MARKER: i32 = \d+;",
            f"const REPRO_BENCH_MARKER: i32 = {run_idx};",
            text,
        )
    # Also reference inside fn main or a pub fn so dead_code doesn't affect anything
    if "pub fn repro_bench_value()" not in text:
        text += "\n#[inline(never)]\npub fn repro_bench_value() -> i32 { REPRO_BENCH_MARKER }\n"
    path.write_text(text, encoding="utf-8")


def find_built_rust_bin(target_dir: Path, profile: str, explicit: str | None) -> Path:
    prof_dir = target_dir / profile
    if explicit:
        p = prof_dir / explicit
        if p.is_file():
            return p
        raise RuntimeError(f"Expected Rust binary not found: {p}")
    cands = [
        p for p in prof_dir.iterdir()
        if p.is_file() and os.access(p, os.X_OK) and not p.name.endswith((".d", ".dylib", ".so", ".a", ".rlib"))
    ]
    if len(cands) == 1:
        return cands[0]
    raise RuntimeError(f"Ambiguous Rust binaries in {prof_dir}: {[p.name for p in cands]}; pass --tauri-bin")


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--name", required=True)
    ap.add_argument("--work-dir", required=True, help="Temp/cache root (must exist)")
    ap.add_argument("--out-json", required=True)
    ap.add_argument("--runs", type=int, default=3)
    ap.add_argument("--min-free-gib", type=float, default=40.0)
    ap.add_argument("--skip-gouri", action="store_true")
    ap.add_argument("--skip-tauri", action="store_true")

    ap.add_argument("--gouri-dir", help="Go module directory containing go.mod")
    ap.add_argument("--gouri-pkg", default=".", help="Go package target relative to gouri-dir")
    ap.add_argument("--gouri-edit", help="Go file relative to gouri-dir to mutate for 1-line rebuild")
    ap.add_argument("--gouri-cli", help="Path to built gouri CLI for .app bundle sizing")
    ap.add_argument("--gouri-app-dir", help="Directory with gouri.conf.json (defaults to gouri-dir/gouri-pkg)")
    ap.add_argument("--gouri-profile", default="release", choices=["release", "dev"])
    ap.add_argument("--gouri-extra-flags", default="", help="Extra flags for go build")

    ap.add_argument("--tauri-dir", help="Directory containing Cargo.toml")
    ap.add_argument("--tauri-edit", default="src/main.rs", help="Rust file relative to tauri-dir to mutate")
    ap.add_argument("--tauri-bin", help="Built binary name in target/<profile>/")
    ap.add_argument("--tauri-profile", default="release", choices=["release", "debug"])
    ap.add_argument("--tauri-features", default="", help="Optional cargo --features value")
    ap.add_argument("--tauri-manifest-copy", action="store_true", help="Copy tauri-dir for incremental edits")
    ap.add_argument("--tauri-extra-args", nargs="*", default=[])
    ap.add_argument("--cargo-home", help="CARGO_HOME path")
    ap.add_argument("--gomodcache", help="GOMODCACHE path")
    args = ap.parse_args()

    work_root = Path(args.work_dir).resolve()
    work_root.mkdir(parents=True, exist_ok=True)
    run_tmp = Path(tempfile.mkdtemp(prefix=f"pair-{args.name}-", dir=work_root))

    base_env = os.environ.copy()
    base_env["TMPDIR"] = str(run_tmp / "tmp")
    base_env["GOTMPDIR"] = str(run_tmp / "gotmp")
    (run_tmp / "tmp").mkdir()
    (run_tmp / "gotmp").mkdir()
    if args.cargo_home:
        base_env["CARGO_HOME"] = args.cargo_home
        for var in ("RUSTC_WRAPPER", "RUSTC_WORKSPACE_WRAPPER", "CARGO_BUILD_RUSTC_WRAPPER", "CARGO_BUILD_JOBS", "CARGO_TARGET_DIR", "CARGO_INCREMENTAL", "GOMAXPROCS"):
            base_env.pop(var, None)
        base_env["CARGO_TERM_COLOR"] = "never"
    if args.gomodcache:
        base_env["GOMODCACHE"] = args.gomodcache

    gouri_clean_runs: list[dict] = []
    tauri_clean_runs: list[dict] = []
    gouri_incr_runs: list[dict] = []
    tauri_incr_runs: list[dict] = []
    gouri_bin_bytes: int | None = None
    gouri_bundle_bytes: int | None = None
    tauri_bin_bytes: int | None = None
    tauri_target_bytes: int | None = None
    gouri_cache_bytes: int | None = None
    # Match cmd/gouri/build.go: release uses -trimpath -ldflags="-s -w"; dev uses -trimpath only.
    gouri_flags = ["-trimpath", "-ldflags=-s -w"] if args.gouri_profile == "release" else ["-trimpath"]
    if args.gouri_extra_flags:
        gouri_flags = args.gouri_extra_flags.split() + gouri_flags

    cargo_args = ["cargo", "build"]
    if args.tauri_profile == "release":
        cargo_args.append("--release")
    if args.tauri_features:
        cargo_args.extend(["--features", args.tauri_features])
    if args.tauri_extra_args:
        cargo_args.extend(args.tauri_extra_args)

    try:
        # Prepare clean alternating schedule
        gouri_dir = Path(args.gouri_dir).resolve() if args.gouri_dir else None
        tauri_dir = Path(args.tauri_dir).resolve() if args.tauri_dir else None

        # Pre-fetch modules/crates (untimed) so clean build measures compilation, not network.
        if not args.skip_gouri and gouri_dir:
            check_disk_floor(work_root, args.min_free_gib)
            env = base_env.copy()
            env["CGO_ENABLED"] = "0"
            print(f"[{args.name}] go mod download...", flush=True)
            run_cmd(["go", "mod", "download"], gouri_dir, env)
        if not args.skip_tauri and tauri_dir:
            check_disk_floor(work_root, args.min_free_gib)
            env = base_env.copy()
            print(f"[{args.name}] cargo fetch...", flush=True)
            run_cmd(["cargo", "fetch"], tauri_dir, env)

        # Clean builds alternating: Gouri, Tauri, Gouri, Tauri, ...
        last_gouri_cache: Path | None = None
        last_tauri_target: Path | None = None
        for r in range(1, args.runs + 1):
            if not args.skip_gouri and gouri_dir:
                free_before = check_disk_floor(work_root, args.min_free_gib)
                gocache = run_tmp / f"gocache-{r}"
                gocache.mkdir()
                out_bin = run_tmp / f"gouri-clean-{r}"
                env = base_env.copy()
                env["CGO_ENABLED"] = "0"
                env["GOCACHE"] = str(gocache)
                l0 = load_avg()
                ms = run_cmd(["go", "build", *gouri_flags, "-o", str(out_bin), args.gouri_pkg], gouri_dir, env)
                l1 = load_avg()
                gouri_bin_bytes = out_bin.stat().st_size
                gouri_cache_bytes = dir_bytes(gocache)
                gouri_clean_runs.append({
                    "run": r, "ms": ms, "load_before": l0, "load_after": l1,
                    "free_gib_before": free_before, "cache_bytes": gouri_cache_bytes,
                })
                print(f"[{args.name}] Gouri clean run {r}: {ms:.2f} ms (load {l0}->{l1}, bin={gouri_bin_bytes} B)", flush=True)
                if last_gouri_cache and last_gouri_cache != gocache:
                    shutil.rmtree(last_gouri_cache, ignore_errors=True)
                last_gouri_cache = gocache

            if not args.skip_tauri and tauri_dir:
                free_before = check_disk_floor(work_root, args.min_free_gib)
                target_dir = run_tmp / f"target-{r}"
                target_dir.mkdir()
                env = base_env.copy()
                env["CARGO_TARGET_DIR"] = str(target_dir)
                l0 = load_avg()
                ms = run_cmd(cargo_args, tauri_dir, env)
                l1 = load_avg()
                bin_path = find_built_rust_bin(target_dir, args.tauri_profile, args.tauri_bin)
                tauri_bin_bytes = bin_path.stat().st_size
                tauri_target_bytes = dir_bytes(target_dir)
                tauri_clean_runs.append({
                    "run": r, "ms": ms, "load_before": l0, "load_after": l1,
                    "free_gib_before": free_before, "target_bytes": tauri_target_bytes,
                })
                print(f"[{args.name}] Tauri clean run {r}: {ms:.2f} ms (load {l0}->{l1}, bin={tauri_bin_bytes} B, target={tauri_target_bytes/(1024**3):.2f} GiB)", flush=True)
                if r < args.runs:
                    # Keep disk low: delete target dir before next cold run.
                    shutil.rmtree(target_dir, ignore_errors=True)
                else:
                    last_tauri_target = target_dir

        # Measure Gouri .app bundle size if CLI provided
        if not args.skip_gouri and args.gouri_cli and gouri_dir:
            check_disk_floor(work_root, args.min_free_gib)
            app_dir = Path(args.gouri_app_dir).resolve() if args.gouri_app_dir else (gouri_dir / args.gouri_pkg).resolve()
            bundle_out = run_tmp / "bundle-out"
            bundle_out.mkdir()
            env = base_env.copy()
            env["CGO_ENABLED"] = "0"
            if last_gouri_cache:
                env["GOCACHE"] = str(last_gouri_cache)
            proc = subprocess.run(
                [args.gouri_cli, "build", "--dir", str(app_dir), "--out", str(bundle_out), "--json"],
                cwd=gouri_dir, env=env, capture_output=True, text=True,
            )
            if proc.returncode == 0:
                info = json.loads(proc.stdout)
                bp = Path(info["bundlePath"])
                gouri_bundle_bytes = dir_bytes(bp)
                print(f"[{args.name}] Gouri .app bundle: {gouri_bundle_bytes} B ({gouri_bundle_bytes/(1024**2):.2f} MiB)", flush=True)
            else:
                print(f"[{args.name}] WARNING: gouri build failed: {proc.stderr[-1000:]}", flush=True)

        # Warm incremental 1-line rebuilds (isolated copies, alternating)
        gouri_incr_dir: Path | None = None
        gouri_edit_file: Path | None = None
        if not args.skip_gouri and gouri_dir and args.gouri_edit:
            check_disk_floor(work_root, args.min_free_gib)
            gouri_incr_dir = run_tmp / "gouri-incr"
            shutil.copytree(
                gouri_dir, gouri_incr_dir, symlinks=True,
                ignore=shutil.ignore_patterns(".git", "node_modules", "target", "dist-bin", "build"),
            )
            gouri_edit_file = gouri_incr_dir / args.gouri_edit
            mutate_go_marker(gouri_edit_file, 0)
            env = base_env.copy()
            env["CGO_ENABLED"] = "0"
            env["GOCACHE"] = str(last_gouri_cache)
            # Prime warm cache on isolated path
            run_cmd(["go", "build", *gouri_flags, "-o", str(run_tmp / "gouri-warm"), args.gouri_pkg], gouri_incr_dir, env)

        tauri_incr_dir: Path | None = None
        tauri_edit_file: Path | None = None
        if not args.skip_tauri and tauri_dir and args.tauri_edit:
            check_disk_floor(work_root, args.min_free_gib)
            tauri_incr_dir = run_tmp / "tauri-incr"
            shutil.copytree(
                tauri_dir, tauri_incr_dir, symlinks=True,
                ignore=shutil.ignore_patterns(".git", "node_modules", "target"),
            )
            tauri_edit_file = tauri_incr_dir / args.tauri_edit
            mutate_rust_marker(tauri_edit_file, 0)
            env = base_env.copy()
            env["CARGO_TARGET_DIR"] = str(last_tauri_target)
            # Prime warm target on isolated path
            run_cmd(cargo_args, tauri_incr_dir, env)

        for r in range(1, args.runs + 1):
            if gouri_incr_dir and gouri_edit_file and last_gouri_cache:
                free_before = check_disk_floor(work_root, args.min_free_gib)
                mutate_go_marker(gouri_edit_file, r)
                env = base_env.copy()
                env["CGO_ENABLED"] = "0"
                env["GOCACHE"] = str(last_gouri_cache)
                l0 = load_avg()
                ms = run_cmd(["go", "build", *gouri_flags, "-o", str(run_tmp / "gouri-incr-bin"), args.gouri_pkg], gouri_incr_dir, env)
                l1 = load_avg()
                gouri_incr_runs.append({"run": r, "ms": ms, "load_before": l0, "load_after": l1, "free_gib_before": free_before})
                print(f"[{args.name}] Gouri incr run {r}: {ms:.2f} ms (load {l0}->{l1})", flush=True)

            if tauri_incr_dir and tauri_edit_file and last_tauri_target:
                free_before = check_disk_floor(work_root, args.min_free_gib)
                mutate_rust_marker(tauri_edit_file, r)
                env = base_env.copy()
                env["CARGO_TARGET_DIR"] = str(last_tauri_target)
                l0 = load_avg()
                ms = run_cmd(cargo_args, tauri_incr_dir, env)
                l1 = load_avg()
                tauri_incr_runs.append({"run": r, "ms": ms, "load_before": l0, "load_after": l1, "free_gib_before": free_before})
                print(f"[{args.name}] Tauri incr run {r}: {ms:.2f} ms (load {l0}->{l1})", flush=True)

        result = {
            "name": args.name,
            "timestamp_utc": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
            "host": host_info(),
            "gouri": {
                "dir": str(gouri_dir) if gouri_dir else None,
                "pkg": args.gouri_pkg,
                "profile": args.gouri_profile,
                "flags": gouri_flags,
                "clean_build_ms": summarize([x["ms"] for x in gouri_clean_runs]),
                "incremental_build_ms": summarize([x["ms"] for x in gouri_incr_runs]),
                "clean_runs": gouri_clean_runs,
                "incremental_runs": gouri_incr_runs,
                "gocache_bytes": gouri_cache_bytes,
                "stripped_binary_bytes": gouri_bin_bytes,
                "app_bundle_bytes": gouri_bundle_bytes,
            },
            "tauri": {
                "dir": str(tauri_dir) if tauri_dir else None,
                "profile": args.tauri_profile,
                "clean_build_ms": summarize([x["ms"] for x in tauri_clean_runs]),
                "incremental_build_ms": summarize([x["ms"] for x in tauri_incr_runs]),
                "clean_runs": tauri_clean_runs,
                "incremental_runs": tauri_incr_runs,
                "target_bytes": tauri_target_bytes,
                "stripped_binary_bytes": tauri_bin_bytes,
            },
        }
        out_path = Path(args.out_json)
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
        print(f"[{args.name}] Saved {out_path}", flush=True)
    finally:
        shutil.rmtree(run_tmp, ignore_errors=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
