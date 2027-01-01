#!/usr/bin/env python3
"""Reproducible single-build and 20-worktree benchmark for real showcase apps.

Supports open-pencil (choism4/open-pencil-gouri @ daa099745) and neohtop
(choism4/neohtop-gouri @ 83858851e). Measures in one clean job with an
isolated CARGO_HOME (registry/git only, no wrapper, no jobs limit,
CARGO_TERM_COLOR=never, CARGO_INCREMENTAL unset) and CGO_ENABLED=0:

  1. Single builds (3 runs each):
     - Clean debug (fresh GOCACHE / fresh CARGO_TARGET_DIR)
     - 1-line incremental rebuild (warm debug cache)
     - Clean release (fresh GOCACHE / fresh CARGO_TARGET_DIR, upstream profile)
  2. Multi-worktree disk (default N=20, debug + release matching README rows):
     - a. Gouri shared GOCACHE (tracks cache only and cache + all kept binaries)
     - c. Tauri shared CARGO_TARGET_DIR (debug + release)
     - b. Tauri per-worktree target/ (debug + release, stops cleanly at floor)

Never modifies upstream repositories or opens GUI windows.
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
import time
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

ANSI_RE = re.compile(r"\x1b\[[0-9;]*[A-Za-z]")

APP_SPECS: dict[str, dict[str, Any]] = {
    "open-pencil": {
        "gouri_dir": "gouri-backend",
        "gouri_edit": "gouri-backend/domain_system.go",
        "gouri_edit_re": r"memorySettleReads\s*=\s*\d+",
        "gouri_edit_fn": lambda m: f"memorySettleReads = {m}",
        "tauri_manifest": "desktop/Cargo.toml",
        "tauri_bin": "OpenPencil",
        "tauri_edit": "desktop/src/system/env.rs",
        "tauri_edit_anchor": "pub fn sharing_disabled_by_env() -> bool {",
        "tauri_edit_kind": "rust_fn_marker",
        "gouri_marker_anchor": "func (s *SystemDomain) MemoryPressure() string {",
        "gouri_marker_alt": "memorySettleReads = ",
    },
    "neohtop": {
        "gouri_dir": "gouri-backend",
        "gouri_edit": "gouri-backend/main.go",
        "gouri_edit_re": r"return KillProcess\(args\.PID\), nil",
        "tauri_manifest": "src-tauri/Cargo.toml",
        "tauri_bin": "neohtop",
        "tauri_edit": "src-tauri/src/commands.rs",
        "tauri_edit_re": r"Ok\(ProcessMonitor::kill_process\(&sys, pid\)\)",
    },
}


def utc_now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def load_avg() -> list[float]:
    try:
        return [round(x, 2) for x in os.getloadavg()]
    except OSError:
        return []


def free_bytes(path: Path) -> int:
    return shutil.disk_usage(path if path.exists() else path.parent).free


def du_bytes(path: Path, follow_symlinks: bool = False, timeout: int = 600) -> int:
    if not path.exists():
        return 0
    flag = "-skL" if follow_symlinks else "-sk"
    proc = subprocess.run(["du", flag, str(path)], capture_output=True, text=True, timeout=timeout, check=False)
    lines = proc.stdout.strip().splitlines()
    if not lines:
        return 0
    return int(lines[0].split()[0]) * 1024


def cmd_output(cmd: list[str], cwd: Path | None = None) -> str:
    try:
        proc = subprocess.run(cmd, cwd=cwd, capture_output=True, text=True, timeout=20, check=False)
        return proc.stdout.strip() if proc.returncode == 0 else ""
    except (OSError, subprocess.TimeoutExpired):
        return ""


def prepare_clean_cargo_env(base_env: dict[str, str], work_dir: Path) -> tuple[dict[str, str], Path]:
    env = dict(base_env)
    orig = Path(env.get("CARGO_HOME") or (Path.home() / ".cargo"))
    clean = work_dir / "cargo-home-clean"
    if clean.exists():
        cleanup_clean_cargo_home(clean)
    clean.mkdir(parents=True, exist_ok=True)
    for sub in ("registry", "git"):
        src = orig / sub
        dst = clean / sub
        if src.exists() or src.is_symlink():
            os.symlink(src.resolve() if src.is_symlink() else src, dst)
    for var in (
        "RUSTC_WRAPPER",
        "RUSTC_WORKSPACE_WRAPPER",
        "CARGO_BUILD_RUSTC_WRAPPER",
        "CARGO_BUILD_JOBS",
        "CARGO_TARGET_DIR",
        "CARGO_INCREMENTAL",
        "GOMAXPROCS",
    ):
        env.pop(var, None)
    env["CARGO_HOME"] = str(clean)
    env["CARGO_TERM_COLOR"] = "never"
    env["CGO_ENABLED"] = "0"
    return env, clean


def cleanup_clean_cargo_home(clean: Path) -> None:
    if not clean.exists():
        return
    for entry in list(clean.iterdir()):
        if entry.is_symlink() or entry.is_file():
            entry.unlink()
        else:
            shutil.rmtree(entry, ignore_errors=True)
    shutil.rmtree(clean, ignore_errors=True)


def append_jsonl(path: Path, rec: dict[str, Any]) -> None:
    with path.open("a", encoding="utf-8") as f:
        f.write(json.dumps(rec, separators=(",", ":")) + "\n")
        f.flush()


def prepare_frontend_stubs(app: str, checkout: Path) -> None:
    if app == "open-pencil":
        dist = checkout / "dist"
        if not dist.exists():
            dist.mkdir(parents=True, exist_ok=True)
            (dist / "index.html").write_text("<!doctype html><html><body>bench</body></html>\n", encoding="utf-8")
    elif app == "neohtop":
        build_dir = checkout / "build"
        gouri_dist = checkout / "gouri-backend" / "dist"
        if not build_dir.exists() and gouri_dist.is_dir():
            shutil.copytree(gouri_dist, build_dir)


def apply_edit(app: str, wt: Path, side: str, marker: str, idx: int) -> None:
    if app == "open-pencil":
        if side == "a":
            p = wt / "gouri-backend" / "domain_system.go"
            txt = p.read_text(encoding="utf-8")
            new_txt, n = re.subn(r"memorySettleReads\s*=\s*\d+", f"memorySettleReads = {6 + idx}", txt, count=1)
            if n != 1:
                raise RuntimeError(f"open-pencil gouri edit failed in {p}")
            # Ensure a unique compiled marker string too.
            if '\tbenchSwarmMarker = "' in new_txt:
                new_txt = re.sub(r'\tbenchSwarmMarker = "[^"]*"', f'\tbenchSwarmMarker = "{marker}"', new_txt, count=1)
            else:
                new_txt = new_txt.replace(
                    f"memorySettleReads = {6 + idx}",
                    f'memorySettleReads = {6 + idx}\n\tbenchSwarmMarker = "{marker}"',
                    1,
                )
            p.write_text(new_txt, encoding="utf-8")
        else:
            p = wt / "desktop" / "src" / "system" / "env.rs"
            txt = p.read_text(encoding="utf-8")
            stmt = f'    let _ = std::hint::black_box("{marker}");\n'
            if 'std::hint::black_box("SHOWCASE_' in txt:
                new_txt, n = re.subn(r'    let _ = std::hint::black_box\("SHOWCASE_[^"]*"\);\n', stmt, txt, count=1)
            else:
                anchor = "pub fn sharing_disabled_by_env() -> bool {\n"
                if anchor not in txt:
                    raise RuntimeError(f"open-pencil tauri anchor missing in {p}")
                new_txt = txt.replace(anchor, anchor + stmt, 1)
                n = 1
            if n != 1:
                raise RuntimeError(f"open-pencil tauri edit failed in {p}")
            p.write_text(new_txt, encoding="utf-8")
    else:
        if side == "a":
            p = wt / "gouri-backend" / "main.go"
            txt = p.read_text(encoding="utf-8")
            stmt = f'\t\t_ = "{marker}"\n\t\treturn KillProcess(args.PID), nil'
            if '_ = "SHOWCASE_' in txt:
                new_txt, n = re.subn(r'\t\t_ = "SHOWCASE_[^"]*"\n\t\treturn KillProcess\(args\.PID\), nil', stmt, txt, count=1)
            else:
                new_txt, n = re.subn(r"\t\treturn KillProcess\(args\.PID\), nil", stmt, txt, count=1)
            if n != 1:
                raise RuntimeError(f"neohtop gouri edit failed in {p}")
            p.write_text(new_txt, encoding="utf-8")
        else:
            p = wt / "src-tauri" / "src" / "commands.rs"
            txt = p.read_text(encoding="utf-8")
            stmt = f'    let _ = std::hint::black_box("{marker}");\n    Ok(ProcessMonitor::kill_process(&sys, pid))'
            if 'std::hint::black_box("SHOWCASE_' in txt:
                new_txt, n = re.subn(r'    let _ = std::hint::black_box\("SHOWCASE_[^"]*"\);\n    Ok\(ProcessMonitor::kill_process\(&sys, pid\)\)', stmt, txt, count=1)
            else:
                new_txt, n = re.subn(r"    Ok\(ProcessMonitor::kill_process\(&sys, pid\)\)", stmt, txt, count=1)
            if n != 1:
                raise RuntimeError(f"neohtop tauri edit failed in {p}")
            p.write_text(new_txt, encoding="utf-8")


def run_build(cmd: list[str], cwd: Path, env: dict[str, str], label: str) -> float:
    t0 = time.perf_counter_ns()
    proc = subprocess.run(cmd, cwd=cwd, env=env, capture_output=True, text=True, check=False)
    t1 = time.perf_counter_ns()
    if proc.returncode != 0:
        sys.stderr.write(f"FAIL [{label}] exit={proc.returncode}\n")
        sys.stderr.write(ANSI_RE.sub("", proc.stderr[-4000:]) + "\n")
        sys.stderr.write(ANSI_RE.sub("", proc.stdout[-2000:]) + "\n")
        raise RuntimeError(f"build failed: {label}")
    return round((t1 - t0) / 1e9, 3)


def add_worktree(repo_dir: Path, wt: Path) -> None:
    proc = subprocess.run(
        ["git", "-C", str(repo_dir), "worktree", "add", "--detach", str(wt), "HEAD"],
        capture_output=True,
        text=True,
        check=False,
    )
    if proc.returncode != 0:
        raise RuntimeError(f"git worktree add failed: {proc.stderr.strip()}")


def remove_worktrees(repo_dir: Path, worktrees: list[Path], setup_dir: Path) -> None:
    for wt in worktrees:
        subprocess.run(
            ["git", "-C", str(repo_dir), "worktree", "remove", "--force", str(wt)],
            capture_output=True,
            text=True,
            check=False,
        )
    subprocess.run(["git", "-C", str(repo_dir), "worktree", "prune"], capture_output=True, text=True, check=False)
    if setup_dir.exists():
        shutil.rmtree(setup_dir, ignore_errors=True)


def copy_generated_paths(repo_dir: Path, wt: Path, copy_paths: list[str]) -> None:
    """Copy pre-generated git-ignored/untracked files from repo_dir into wt."""
    for rel in copy_paths:
        src = repo_dir / rel
        if not src.exists():
            raise RuntimeError(f"--copy-path not found in repo: {src}")
        dst = wt / rel
        if src.is_dir():
            if dst.exists():
                shutil.rmtree(dst)
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copytree(src, dst)
        else:
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src, dst)


def prepare_worktree_inputs(app: str, repo_dir: Path, wt: Path, copy_paths: list[str]) -> None:
    copy_generated_paths(repo_dir, wt, copy_paths)
    prepare_frontend_stubs(app, wt)


def preflight_check(
    app: str,
    repo_dir: Path,
    work_dir: Path,
    env: dict[str, str],
    copy_paths: list[str],
) -> None:
    """Run one untimed build/check per side in scratch caches before measuring."""
    spec = APP_SPECS[app]
    pf_dir = work_dir / "preflight"
    if pf_dir.exists():
        shutil.rmtree(pf_dir, ignore_errors=True)
    pf_dir.mkdir(parents=True, exist_ok=True)
    g_wt = pf_dir / "gouri-wt"
    t_wt = pf_dir / "tauri-wt"
    print(f"==> [{app}] Preflight check (untimed, isolated scratch caches)...", flush=True)
    try:
        add_worktree(repo_dir, g_wt)
        prepare_worktree_inputs(app, repo_dir, g_wt, copy_paths)
        g_cache = pf_dir / "gocache"
        g_cache.mkdir(parents=True, exist_ok=True)
        g_bin = pf_dir / "gouri-preflight"
        s_g = run_build(
            ["go", "build", "-trimpath", "-o", str(g_bin), "."],
            g_wt / spec["gouri_dir"],
            dict(env, GOCACHE=str(g_cache), CGO_ENABLED="0"),
            f"{app} preflight gouri build",
        )
        print(f"    Gouri preflight OK ({s_g:.1f} s)", flush=True)

        add_worktree(repo_dir, t_wt)
        prepare_worktree_inputs(app, repo_dir, t_wt, copy_paths)
        t_dir = pf_dir / "target"
        t_dir.mkdir(parents=True, exist_ok=True)
        s_t = run_build(
            ["cargo", "check", "--locked", "--manifest-path", str(t_wt / spec["tauri_manifest"])],
            t_wt,
            dict(env, CARGO_TARGET_DIR=str(t_dir)),
            f"{app} preflight cargo check",
        )
        print(f"    Tauri preflight OK ({s_t:.1f} s)", flush=True)
    finally:
        remove_worktrees(repo_dir, [g_wt, t_wt], pf_dir)


def run_single(
    app: str,
    repo_dir: Path,
    work_dir: Path,
    jsonl_path: Path,
    env: dict[str, str],
    runs: int,
    copy_paths: list[str],
) -> dict[str, Any]:
    spec = APP_SPECS[app]
    single_dir = work_dir / "single"
    single_dir.mkdir(parents=True, exist_ok=True)
    results: dict[str, Any] = {"gouri": {}, "tauri": {}}

    # Gouri single builds (debug clean, debug incr, release clean)
    g_wt = single_dir / "gouri-wt"
    add_worktree(repo_dir, g_wt)
    try:
        prepare_worktree_inputs(app, repo_dir, g_wt, copy_paths)
        g_cwd = g_wt / spec["gouri_dir"]
        g_dbg_clean: list[float] = []
        g_rel_clean: list[float] = []
        g_dbg_incr: list[float] = []
        g_dbg_bin_b = None
        g_rel_bin_b = None
        last_cache = None
        for r in range(1, runs + 1):
            gc = single_dir / f"gocache-dbg-{r}"
            gc.mkdir()
            ob = single_dir / f"gouri-dbg-{r}"
            e = dict(env, GOCACHE=str(gc), CGO_ENABLED="0")
            s = run_build(["go", "build", "-trimpath", "-o", str(ob), "."], g_cwd, e, f"{app} gouri dbg clean {r}")
            g_dbg_clean.append(s)
            g_dbg_bin_b = ob.stat().st_size
            print(f"[{app}] Gouri clean debug {r}/{runs}: {s:.2f} s", flush=True)
            if last_cache:
                shutil.rmtree(last_cache, ignore_errors=True)
            last_cache = gc

        for r in range(1, runs + 1):
            apply_edit(app, g_wt, "a", f"SHOWCASE_SINGLE_G_INCR_{r}", r)
            ob = single_dir / "gouri-dbg-incr"
            e = dict(env, GOCACHE=str(last_cache), CGO_ENABLED="0")
            s = run_build(["go", "build", "-trimpath", "-o", str(ob), "."], g_cwd, e, f"{app} gouri dbg incr {r}")
            g_dbg_incr.append(s)
            print(f"[{app}] Gouri warm incr {r}/{runs}: {s:.2f} s", flush=True)
        g_cache_dbg_b = du_bytes(last_cache)
        shutil.rmtree(last_cache, ignore_errors=True)

        for r in range(1, runs + 1):
            gc = single_dir / f"gocache-rel-{r}"
            gc.mkdir()
            ob = single_dir / f"gouri-rel-{r}"
            e = dict(env, GOCACHE=str(gc), CGO_ENABLED="0")
            s = run_build(["go", "build", "-trimpath", "-ldflags=-s -w", "-o", str(ob), "."], g_cwd, e, f"{app} gouri rel clean {r}")
            g_rel_clean.append(s)
            g_rel_bin_b = ob.stat().st_size
            print(f"[{app}] Gouri clean release {r}/{runs}: {s:.2f} s", flush=True)
            shutil.rmtree(gc, ignore_errors=True)

        results["gouri"] = {
            "clean_debug_s": g_dbg_clean,
            "clean_debug_median_s": round(statistics.median(g_dbg_clean), 3),
            "incremental_s": g_dbg_incr,
            "incremental_median_s": round(statistics.median(g_dbg_incr), 3),
            "clean_release_s": g_rel_clean,
            "clean_release_median_s": round(statistics.median(g_rel_clean), 3),
            "debug_binary_bytes": g_dbg_bin_b,
            "release_binary_bytes": g_rel_bin_b,
            "gocache_debug_bytes": g_cache_dbg_b,
        }
    finally:
        remove_worktrees(repo_dir, [g_wt], single_dir)

    # Tauri single builds (clean debug, warm incr, clean release)
    single_dir.mkdir(parents=True, exist_ok=True)
    t_wt = single_dir / "tauri-wt"
    add_worktree(repo_dir, t_wt)
    try:
        prepare_worktree_inputs(app, repo_dir, t_wt, copy_paths)
        manifest = t_wt / spec["tauri_manifest"]
        t_dbg_clean: list[float] = []
        t_rel_clean: list[float] = []
        t_dbg_incr: list[float] = []
        t_dbg_bin_b = None
        t_rel_bin_b = None
        t_dbg_target_b = None
        t_both_target_b = None

        for r in range(1, runs + 1):
            td = single_dir / f"target-{r}"
            td.mkdir()
            e = dict(env, CARGO_TARGET_DIR=str(td))
            s = run_build(["cargo", "build", "--locked", "--manifest-path", str(manifest)], t_wt, e, f"{app} tauri dbg clean {r}")
            t_dbg_clean.append(s)
            t_dbg_bin_b = (td / "debug" / spec["tauri_bin"]).stat().st_size
            t_dbg_target_b = du_bytes(td)
            print(f"[{app}] Tauri clean debug {r}/{runs}: {s:.2f} s (target={t_dbg_target_b/1024**3:.2f} GiB)", flush=True)
            if r == runs:
                for ir in range(1, runs + 1):
                    apply_edit(app, t_wt, "b", f"SHOWCASE_SINGLE_T_INCR_{ir}", ir)
                    si = run_build(["cargo", "build", "--locked", "--manifest-path", str(manifest)], t_wt, e, f"{app} tauri dbg incr {ir}")
                    t_dbg_incr.append(si)
                    print(f"[{app}] Tauri warm incr {ir}/{runs}: {si:.2f} s", flush=True)
            sr = run_build(["cargo", "build", "--release", "--locked", "--manifest-path", str(manifest)], t_wt, e, f"{app} tauri rel clean {r}")
            t_rel_clean.append(sr)
            t_rel_bin_b = (td / "release" / spec["tauri_bin"]).stat().st_size
            t_both_target_b = du_bytes(td)
            print(f"[{app}] Tauri clean release {r}/{runs}: {sr:.2f} s (combined={t_both_target_b/1024**3:.2f} GiB)", flush=True)
            shutil.rmtree(td, ignore_errors=True)

        results["tauri"] = {
            "clean_debug_s": t_dbg_clean,
            "clean_debug_median_s": round(statistics.median(t_dbg_clean), 3),
            "incremental_s": t_dbg_incr,
            "incremental_median_s": round(statistics.median(t_dbg_incr), 3),
            "clean_release_s": t_rel_clean,
            "clean_release_median_s": round(statistics.median(t_rel_clean), 3),
            "debug_binary_bytes": t_dbg_bin_b,
            "release_binary_bytes": t_rel_bin_b,
            "target_debug_du_bytes": t_dbg_target_b,
            "target_debug_and_release_du_bytes": t_both_target_b,
        }
    finally:
        remove_worktrees(repo_dir, [t_wt], single_dir)

    append_jsonl(jsonl_path, {"kind": "showcase_single", "time_utc": utc_now(), "app": app, **results})
    return results


def run_disk_side(
    app: str,
    side: str,
    repo_dir: Path,
    work_dir: Path,
    jsonl_path: Path,
    env: dict[str, str],
    n_wt: int,
    min_free_gib: float,
    copy_paths: list[str],
) -> dict[str, Any]:
    spec = APP_SPECS[app]
    setup_label = {"a": "gouri_shared_gocache", "b": "tauri_per_worktree_target", "c": "tauri_shared_target"}[side]
    sdir = work_dir / f"disk-{side}"
    sdir.mkdir(parents=True, exist_ok=True)
    gocache = sdir / "gocache"
    shared_target = sdir / "shared-target"
    dbg_out = sdir / "out-debug"
    rel_out = sdir / "out-release"
    if side == "a":
        gocache.mkdir(parents=True, exist_ok=True)
        dbg_out.mkdir(parents=True, exist_ok=True)
        rel_out.mkdir(parents=True, exist_ok=True)

    worktrees: list[Path] = []
    running_total = 0
    built = 0
    stopped_reason = None
    checkpoints = {1, 5, 10, 15, 20}
    print(f"==> [{app} disk | side {side} ({setup_label})] N={n_wt}, debug + release, floor={min_free_gib:.1f} GiB", flush=True)
    try:
        for i in range(1, n_wt + 1):
            avail_gib = free_bytes(work_dir) / (1024 ** 3)
            if avail_gib < min_free_gib:
                stopped_reason = f"free_space_below_floor ({avail_gib:.2f} GiB < {min_free_gib:.2f} GiB)"
                print(f"    STOP before wt-{i}: {stopped_reason}", flush=True)
                break
            wt = sdir / f"wt-{i:02d}"
            add_worktree(repo_dir, wt)
            worktrees.append(wt)
            prepare_worktree_inputs(app, repo_dir, wt, copy_paths)
            marker = f"SHOWCASE_{app.upper().replace('-', '_')}_{side.upper()}_W{i:02d}"
            apply_edit(app, wt, side, marker, i)

            if side == "a":
                e = dict(env, GOCACHE=str(gocache), CGO_ENABLED="0")
                cwd = wt / spec["gouri_dir"]
                s_dbg = run_build(["go", "build", "-trimpath", "-o", str(dbg_out / f"bin-{i:02d}"), "."], cwd, e, f"{app} a dbg wt-{i}")
                s_rel = run_build(["go", "build", "-trimpath", "-ldflags=-s -w", "-o", str(rel_out / f"bin-{i:02d}"), "."], cwd, e, f"{app} a rel wt-{i}")
                cache_b = du_bytes(gocache)
                dbg_bins_b = du_bytes(dbg_out)
                rel_bins_b = du_bytes(rel_out)
                rec: dict[str, Any] = {
                    "kind": "showcase_disk",
                    "time_utc": utc_now(),
                    "app": app,
                    "side": side,
                    "setup": setup_label,
                    "worktree": i,
                    "bytes": cache_b,
                    "debug_binaries_du_bytes": dbg_bins_b,
                    "release_binaries_du_bytes": rel_bins_b,
                    "total_with_release_bins_bytes": cache_b + rel_bins_b,
                    "total_with_all_bins_bytes": cache_b + dbg_bins_b + rel_bins_b,
                    "debug_s": s_dbg,
                    "release_s": s_rel,
                    "free_gib": round(free_bytes(work_dir) / (1024 ** 3), 2),
                    "load_avg": load_avg(),
                }
            else:
                manifest = wt / spec["tauri_manifest"]
                tdir = shared_target if side == "c" else (manifest.parent / "target")
                e = dict(env, CARGO_TARGET_DIR=str(tdir))
                s_dbg = run_build(["cargo", "build", "--locked", "--manifest-path", str(manifest)], wt, e, f"{app} {side} dbg wt-{i}")
                s_rel = run_build(["cargo", "build", "--release", "--locked", "--manifest-path", str(manifest)], wt, e, f"{app} {side} rel wt-{i}")
                if side == "c":
                    total_b = du_bytes(shared_target)
                    wt_b = None
                else:
                    wt_b = du_bytes(tdir)
                    running_total += wt_b
                    total_b = running_total
                rec = {
                    "kind": "showcase_disk",
                    "time_utc": utc_now(),
                    "app": app,
                    "side": side,
                    "setup": setup_label,
                    "worktree": i,
                    "bytes": total_b,
                    "worktree_target_bytes": wt_b,
                    "debug_s": s_dbg,
                    "release_s": s_rel,
                    "free_gib": round(free_bytes(work_dir) / (1024 ** 3), 2),
                    "load_avg": load_avg(),
                }
                if side == "b" and (i in checkpoints or i == n_wt):
                    tdirs = [str(w / Path(spec["tauri_manifest"]).parent / "target") for w in worktrees]
                    proc_du = subprocess.run(["du", "-skc"] + tdirs, capture_output=True, text=True, timeout=600, check=False)
                    if proc_du.returncode == 0:
                        last = proc_du.stdout.strip().splitlines()[-1]
                        if last.split()[1:] == ["total"]:
                            rec["du_crosscheck_bytes"] = int(last.split()[0]) * 1024
            append_jsonl(jsonl_path, rec)
            built = i
            print(
                f"    wt-{i:02d}/{n_wt}: dbg={s_dbg:.1f}s rel={s_rel:.1f}s | total={rec['bytes']/1024**3:.2f} GiB | free={rec['free_gib']:.2f} GiB",
                flush=True,
            )
    finally:
        summary = {
            "kind": "showcase_disk_summary",
            "time_utc": utc_now(),
            "app": app,
            "side": side,
            "setup": setup_label,
            "target_n": n_wt,
            "largest_n_built": built,
            "stopped_reason": stopped_reason,
            "completed_all": built == n_wt,
        }
        append_jsonl(jsonl_path, summary)
        remove_worktrees(repo_dir, worktrees, sdir)
    return summary


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--app", required=True, choices=tuple(APP_SPECS))
    ap.add_argument("--repo-dir", required=True)
    ap.add_argument("--work-dir", required=True)
    ap.add_argument("--out-dir", required=True)
    ap.add_argument("--worktrees", type=int, default=20)
    ap.add_argument("--runs", type=int, default=3)
    ap.add_argument("--min-free-gib", type=float, default=5.0)
    ap.add_argument("--copy-path", action="append", default=[], help="Relative generated path in repo_dir to copy into every worktree")
    ap.add_argument("--skip-preflight", action="store_true")
    args = ap.parse_args()

    repo_dir = Path(args.repo_dir).resolve()
    work_dir = Path(args.work_dir).resolve()
    out_dir = Path(args.out_dir).resolve()
    work_dir.mkdir(parents=True, exist_ok=True)
    out_dir.mkdir(parents=True, exist_ok=True)

    jsonl_path = out_dir / f"showcase_{args.app}.jsonl"
    summary_path = out_dir / f"showcase_{args.app}_summary.json"
    jsonl_path.write_text("", encoding="utf-8")

    env, clean_cargo = prepare_clean_cargo_env(os.environ.copy(), work_dir)
    try:
        # Fetch deps before timing/measuring.
        spec = APP_SPECS[args.app]
        print(f"==> Fetching dependencies for {args.app}...", flush=True)
        run_build(["go", "mod", "download"], repo_dir / spec["gouri_dir"], env, f"{args.app} go mod download")
        run_build(["cargo", "fetch", "--locked", "--manifest-path", str(repo_dir / spec["tauri_manifest"])], repo_dir, env, f"{args.app} cargo fetch")

        meta = {
            "kind": "meta",
            "time_utc": utc_now(),
            "app": args.app,
            "app_commit": cmd_output(["git", "-C", str(repo_dir), "rev-parse", "--short", "HEAD"]),
            "host": {
                "os": platform.system(),
                "os_version": cmd_output(["sw_vers", "-productVersion"]) if platform.system() == "Darwin" else platform.release(),
                "os_build": cmd_output(["sw_vers", "-buildVersion"]) if platform.system() == "Darwin" else None,
                "arch": platform.machine(),
                "cpu": cmd_output(["sysctl", "-n", "machdep.cpu.brand_string"]) if platform.system() == "Darwin" else None,
                "cpu_cores": os.cpu_count() or 0,
                "memory_bytes": int(cmd_output(["sysctl", "-n", "hw.memsize"])) if platform.system() == "Darwin" else None,
                "github_run_id": os.environ.get("GITHUB_RUN_ID"),
            },
            "toolchain": {
                "go_version": cmd_output(["go", "version"], cwd=repo_dir / spec["gouri_dir"]),
                "cargo_version": cmd_output(["cargo", "--version"], cwd=repo_dir),
                "rustc_version": cmd_output(["rustc", "--version"], cwd=repo_dir),
            },
            "cargo_home_isolated": True,
            "cargo_term_color": env.get("CARGO_TERM_COLOR"),
            "cgo_enabled": env.get("CGO_ENABLED"),
        }
        append_jsonl(jsonl_path, meta)

        if not args.skip_preflight:
            preflight_check(args.app, repo_dir, work_dir, env, args.copy_path)

        single = run_single(args.app, repo_dir, work_dir, jsonl_path, env, args.runs, args.copy_path)
        side_summaries = {}
        for side in ("a", "c", "b"):
            side_summaries[side] = run_disk_side(args.app, side, repo_dir, work_dir, jsonl_path, env, args.worktrees, args.min_free_gib, args.copy_path)

        rows: dict[str, dict[int, dict[str, Any]]] = {"a": {}, "b": {}, "c": {}}
        for line in jsonl_path.read_text(encoding="utf-8").splitlines():
            r = json.loads(line)
            if r.get("kind") == "showcase_disk":
                rows[r["side"]][r["worktree"]] = r
        checkpoints = [n for n in (1, 5, 10, 15, 20) if any(n in rows[s] for s in ("a", "b", "c"))]
        disk_table = []
        for n in checkpoints:
            a, b, c = rows["a"].get(n), rows["b"].get(n), rows["c"].get(n)
            a1 = a["bytes"] if a else None
            a2_rel = a["total_with_release_bins_bytes"] if a else None
            a2_all = a["total_with_all_bins_bytes"] if a else None
            bb = b["bytes"] if b else None
            cb = c["bytes"] if c else None
            disk_table.append({
                "n": n,
                "a_cache_bytes": a1,
                "a_cache_plus_release_bins_bytes": a2_rel,
                "a_cache_plus_all_bins_bytes": a2_all,
                "b_per_wt_bytes": bb,
                "c_shared_bytes": cb,
                "ratio_b_over_a_cache": round(bb / a1, 2) if (a1 and bb) else None,
                "ratio_b_over_a_all_bins": round(bb / a2_all, 2) if (a2_all and bb) else None,
                "ratio_c_over_a_cache": round(cb / a1, 2) if (a1 and cb) else None,
            })

        summary = {
            "meta": meta,
            "single": single,
            "disk_summaries": side_summaries,
            "disk_table": disk_table,
        }
        summary_path.write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")
        print(f"==> Saved {summary_path}", flush=True)
        return 0
    finally:
        cleanup_clean_cargo_home(clean_cargo)


if __name__ == "__main__":
    raise SystemExit(main())
