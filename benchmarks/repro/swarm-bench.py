#!/usr/bin/env python3
"""Reproducible multi-worktree (swarm) disk and build-time benchmark.

Compares three setups using the parity starter pair in this repository
(benchmarks/repro/gouri-starter and benchmarks/repro/tauri-starter):

  a. Gouri, one shared GOCACHE (CGO_ENABLED=0, fresh and empty at start).
  b. Tauri, per-worktree target/ directory (default Cargo layout).
  c. Tauri, one shared CARGO_TARGET_DIR (the common Rust workaround).

Part 1 (disk): really creates N git worktrees per side, applies a unique
one-line edit to ping() in every worktree, builds release sequentially,
and appends one JSONL record per worktree with allocated disk usage (du).

Part 2 (time): creates M git worktrees per side, warm-builds all M once,
then for R rounds edits one line in all M and starts all M builds at the
same moment. Records wall time to first, median, and last completion,
load averages, Cargo file-lock waits, and binary marker verification
(proving whether any worktree can end up with another worktree's binary).

No GUI window is ever opened. Only builds are run.

Quick run (default N=5, finishes in a few minutes, cleans up after itself):
  python3 benchmarks/repro/swarm-bench.py
  python3 benchmarks/repro/swarm-bench.py 5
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
import threading
import time
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[2]
SETUP_LABELS = {
    "a": "gouri_shared_gocache",
    "b": "tauri_per_worktree_target",
    "c": "tauri_shared_target",
}
DEFAULT_CHECKPOINTS = (1, 5, 10, 20, 30, 40)
ANSI_RE = re.compile(r"\x1b\[[0-9;]*[A-Za-z]")
LOCK_RE = re.compile(r"Blocking waiting for file lock(?:\s+on\s+([^\n\r]+))?")
GOURI_PONG_RE = re.compile(r'return\s+"pong(?:-[^"]*)?:\s*"\s*\+\s*args\.Msg')
TAURI_PONG_RE = re.compile(r'format!\("pong(?:-[^"]*)?:\s*\{msg\}"\)')


def utc_now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def load_avg() -> list[float]:
    try:
        return [round(x, 2) for x in os.getloadavg()]
    except OSError:
        return []


def free_bytes(path: Path) -> int:
    target = path if path.exists() else path.parent
    return shutil.disk_usage(target).free


def du_bytes(path: Path, follow_symlinks: bool = False, timeout: int = 300) -> int:
    """Return allocated disk bytes via `du -sk` (or `du -skL` for symlinks)."""
    if not path.exists():
        return 0
    flag = "-skL" if follow_symlinks else "-sk"
    proc = subprocess.run(
        ["du", flag, str(path)],
        capture_output=True,
        text=True,
        timeout=timeout,
        check=False,
    )
    if proc.returncode != 0:
        # Handle transient/partial dirs cleanly.
        line = proc.stdout.strip().splitlines()
        if not line:
            return 0
        kib = line[0].split()[0]
    else:
        kib = proc.stdout.strip().split()[0]
    return int(kib) * 1024


def fmt_bytes(b: int | None) -> str:
    if b is None:
        return "n/a"
    mib = b / (1024 ** 2)
    gib = b / (1024 ** 3)
    if gib >= 1.0:
        return f"{gib:.2f} GiB"
    return f"{mib:.1f} MiB"


def fmt_s(v: float | None) -> str:
    if v is None:
        return "n/a"
    return f"{v:.2f} s"


def redact(text: str, work_dir: Path | None = None) -> str:
    out = text
    home = str(Path.home())
    if home:
        out = out.replace(home, "<HOME>")
    if work_dir is not None:
        out = out.replace(str(work_dir), "<WORK_DIR>")
    out = out.replace(str(REPO_ROOT), "<REPO>")
    return out


def cmd_output(cmd: list[str], timeout: int = 15) -> str:
    try:
        proc = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout, check=False)
        return proc.stdout.strip() if proc.returncode == 0 else ""
    except (OSError, subprocess.TimeoutExpired):
        return ""


def detect_cargo_config(env: dict[str, str]) -> dict[str, Any]:
    """Summarize effective Cargo settings without recording private paths."""
    cfg_info: dict[str, Any] = {
        "rustc_wrapper_configured": False,
        "rustc_wrapper_is_sccache": False,
        "rustc_wrapper_env_set": bool(env.get("RUSTC_WRAPPER", "").strip()),
        "rustc_workspace_wrapper_env_set": bool(env.get("RUSTC_WORKSPACE_WRAPPER", "").strip()),
        "cargo_build_jobs": None,
        "cargo_build_jobs_env": env.get("CARGO_BUILD_JOBS"),
        "cargo_incremental_env": env.get("CARGO_INCREMENTAL"),
        "cargo_target_dir_config_set": False,
        "cargo_target_dir_env_set": bool(env.get("CARGO_TARGET_DIR")),
        "cargo_config_files_in_cargo_home": [],
        "cargo_config_files_in_repo": [],
    }
    env_wrapper = env.get("RUSTC_WRAPPER", "").strip()
    if env_wrapper:
        cfg_info["rustc_wrapper_configured"] = True
        cfg_info["rustc_wrapper_is_sccache"] = "sccache" in Path(env_wrapper).name.lower()

    cargo_home = Path(env.get("CARGO_HOME", str(Path.home() / ".cargo")))
    for candidate in (cargo_home / "config.toml", cargo_home / "config"):
        if not candidate.is_file():
            continue
        cfg_info["cargo_config_files_in_cargo_home"].append(candidate.name)
        section = ""
        for raw_line in candidate.read_text(encoding="utf-8", errors="replace").splitlines():
            line = raw_line.split("#", 1)[0].strip()
            if not line:
                continue
            if line.startswith("[") and line.endswith("]"):
                section = line[1:-1].strip()
                continue
            if "=" not in line:
                continue
            key, val = [x.strip() for x in line.split("=", 1)]
            val_unquoted = val.strip('"').strip("'")
            if section == "build":
                if key == "rustc-wrapper" and val_unquoted:
                    cfg_info["rustc_wrapper_configured"] = True
                    cfg_info["rustc_wrapper_is_sccache"] = "sccache" in Path(val_unquoted).name.lower()
                elif key == "jobs":
                    try:
                        cfg_info["cargo_build_jobs"] = int(val_unquoted)
                    except ValueError:
                        pass
                elif key == "target-dir" and val_unquoted:
                    cfg_info["cargo_target_dir_config_set"] = True
            elif section == "env" and key == "CARGO_INCREMENTAL":
                if cfg_info["cargo_incremental_env"] is None:
                    cfg_info["cargo_incremental_env"] = val_unquoted
        break

    for rel in (".cargo/config.toml", ".cargo/config"):
        if (REPO_ROOT / rel).is_file():
            cfg_info["cargo_config_files_in_repo"].append(rel)
    return cfg_info


def prepare_clean_cargo_env(base_env: dict[str, str], work_dir: Path) -> tuple[dict[str, str], Path]:
    """Create an isolated CARGO_HOME reusing only registry and git caches.

    Strips wrapper, jobs, target-dir, and incremental overrides so both Go and
    Cargo use all CPU cores with Cargo defaults.
    """
    env = dict(base_env)
    orig_cargo_home = Path(env.get("CARGO_HOME") or (Path.home() / ".cargo"))
    clean_home = work_dir / "cargo-home-clean"
    if clean_home.exists():
        for entry in list(clean_home.iterdir()):
            if entry.is_symlink() or entry.is_file():
                entry.unlink()
            else:
                shutil.rmtree(entry, ignore_errors=True)
    clean_home.mkdir(parents=True, exist_ok=True)

    for sub in ("registry", "git"):
        src = orig_cargo_home / sub
        dst = clean_home / sub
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
    env["CARGO_HOME"] = str(clean_home)
    env["CARGO_TERM_COLOR"] = "never"
    env["CGO_ENABLED"] = "0"
    return env, clean_home


def cleanup_clean_cargo_home(clean_home: Path) -> None:
    if not clean_home.exists():
        return
    for entry in list(clean_home.iterdir()):
        if entry.is_symlink() or entry.is_file():
            entry.unlink()
        else:
            shutil.rmtree(entry, ignore_errors=True)
    shutil.rmtree(clean_home, ignore_errors=True)


def collect_host_meta(
    cargo_profile: str,
    gouri_profile: str,
    gouri_pkg: str,
    tauri_manifest: str,
    effective_env: dict[str, str],
    cargo_home_isolated: bool,
) -> dict[str, Any]:
    os_name = platform.system()
    go_flags = (
        "CGO_ENABLED=0 -trimpath -ldflags=-s -w"
        if gouri_profile == "release"
        else "CGO_ENABLED=0 -trimpath"
    )
    meta: dict[str, Any] = {
        "timestamp_utc": utc_now(),
        "git_sha": cmd_output(["git", "-C", str(REPO_ROOT), "rev-parse", "--short", "HEAD"]) or "unknown",
        "git_describe": cmd_output(["git", "-C", str(REPO_ROOT), "describe", "--tags", "--always"]) or "unknown",
        "host": {
            "os": os_name,
            "arch": platform.machine(),
            "cpu_cores": os.cpu_count() or 0,
            "runner_os": os.environ.get("RUNNER_OS"),
            "runner_arch": os.environ.get("RUNNER_ARCH"),
            "runner_environment": os.environ.get("RUNNER_ENVIRONMENT"),
            "github_run_id": os.environ.get("GITHUB_RUN_ID"),
        },
        "toolchain": {
            "go_version": cmd_output(["go", "version"]) or "unknown",
            "go_profile": gouri_profile,
            "go_flags": go_flags,
            "cargo_version": cmd_output(["cargo", "--version"]) or "unknown",
            "rustc_version": cmd_output(["rustc", "--version"]) or "unknown",
            "cargo_profile": cargo_profile,
        },
        "apps": {
            "gouri_pkg": gouri_pkg,
            "tauri_manifest": tauri_manifest,
        },
        "sccache": {
            "installed": shutil.which("sccache") is not None,
            "version": cmd_output(["sccache", "--version"]) if shutil.which("sccache") else None,
            "measured": False,
        },
        "cargo_home_isolated": cargo_home_isolated,
        "gomaxprocs_effective": effective_env.get("GOMAXPROCS"),
        "cgo_enabled_effective": effective_env.get("CGO_ENABLED"),
        "cargo_config": detect_cargo_config(effective_env),
    }
    if os_name == "Darwin":
        meta["host"]["os_version"] = cmd_output(["sw_vers", "-productVersion"])
        meta["host"]["os_build"] = cmd_output(["sw_vers", "-buildVersion"])
        meta["host"]["cpu"] = cmd_output(["sysctl", "-n", "machdep.cpu.brand_string"])
        mem = cmd_output(["sysctl", "-n", "hw.memsize"])
        if mem.isdigit():
            meta["host"]["memory_bytes"] = int(mem)
    else:
        meta["host"]["os_version"] = platform.release()
        try:
            for line in Path("/proc/cpuinfo").read_text(encoding="utf-8", errors="replace").splitlines():
                if line.startswith("model name"):
                    meta["host"]["cpu"] = line.split(":", 1)[1].strip()
                    break
        except OSError:
            pass
    return meta


def ensure_modcache_env(base_env: dict[str, str]) -> dict[str, str]:
    env = dict(base_env)
    env["CGO_ENABLED"] = "0"
    default_mod = cmd_output(["go", "env", "GOMODCACHE"])
    if default_mod:
        mod_path = Path(default_mod)
        if mod_path.is_symlink() and not mod_path.exists():
            env["GOMODCACHE"] = str(Path.home() / "Library" / "Caches" / "go-mod")
    return env


def measure_modcaches(env: dict[str, str], skip_du: bool) -> dict[str, Any]:
    gomod = Path(env.get("GOMODCACHE") or cmd_output(["go", "env", "GOMODCACHE"]))
    cargo_home = Path(env.get("CARGO_HOME") or (Path.home() / ".cargo"))
    reg = cargo_home / "registry"
    git = cargo_home / "git"
    result: dict[str, Any] = {
        "counted_in_disk_totals": False,
        "gomodcache_du_bytes": None,
        "cargo_registry_du_bytes": None,
        "cargo_git_du_bytes": None,
        "cargo_modcache_total_du_bytes": None,
    }
    if skip_du:
        return result
    try:
        result["gomodcache_du_bytes"] = du_bytes(gomod, follow_symlinks=True, timeout=600)
    except (subprocess.TimeoutExpired, OSError, ValueError):
        result["gomodcache_du_error"] = "timeout_or_error"
    try:
        reg_b = du_bytes(reg, follow_symlinks=True, timeout=300)
        git_b = du_bytes(git, follow_symlinks=True, timeout=300)
        result["cargo_registry_du_bytes"] = reg_b
        result["cargo_git_du_bytes"] = git_b
        result["cargo_modcache_total_du_bytes"] = reg_b + git_b
    except (subprocess.TimeoutExpired, OSError, ValueError):
        result["cargo_modcache_du_error"] = "timeout_or_error"
    return result


def apply_marker_edit(wt: Path, side: str, gouri_edit: str, tauri_edit: str, marker: str) -> None:
    if side == "a":
        path = wt / gouri_edit
        text = path.read_text(encoding="utf-8")
        new_text, count = GOURI_PONG_RE.subn(f'return "pong-{marker}: " + args.Msg', text)
        if count != 1:
            raise RuntimeError(f"Expected 1 ping return match in {path}, got {count}")
        path.write_text(new_text, encoding="utf-8")
    else:
        path = wt / tauri_edit
        text = path.read_text(encoding="utf-8")
        new_text, count = TAURI_PONG_RE.subn(f'format!("pong-{marker}: {{msg}}")', text)
        if count != 1:
            raise RuntimeError(f"Expected 1 ping format! match in {path}, got {count}")
        path.write_text(new_text, encoding="utf-8")


def scan_markers(bin_path: Path, markers: list[str]) -> tuple[list[str], int | None, str | None]:
    try:
        data = bin_path.read_bytes()
    except OSError as exc:
        return [], None, f"{type(exc).__name__}"
    found = [m for m in markers if m.encode("ascii") in data]
    return found, len(data), None


def append_jsonl(jsonl_path: Path, record: dict[str, Any], lock: threading.Lock | None = None) -> None:
    line = json.dumps(record, separators=(",", ":")) + "\n"
    if lock is not None:
        with lock:
            with jsonl_path.open("a", encoding="utf-8") as f:
                f.write(line)
                f.flush()
    else:
        with jsonl_path.open("a", encoding="utf-8") as f:
            f.write(line)
            f.flush()


def add_worktree(wt: Path) -> None:
    proc = subprocess.run(
        ["git", "-C", str(REPO_ROOT), "worktree", "add", "--detach", str(wt), "HEAD"],
        capture_output=True,
        text=True,
        check=False,
    )
    if proc.returncode != 0:
        raise RuntimeError(f"git worktree add failed for {wt}: {proc.stderr.strip()}")


def remove_worktrees(worktrees: list[Path], setup_dir: Path, work_dir: Path) -> None:
    for wt in worktrees:
        subprocess.run(
            ["git", "-C", str(REPO_ROOT), "worktree", "remove", "--force", str(wt)],
            capture_output=True,
            text=True,
            check=False,
        )
    subprocess.run(
        ["git", "-C", str(REPO_ROOT), "worktree", "prune"],
        capture_output=True,
        text=True,
        check=False,
    )
    # Guard: only remove directories strictly inside work_dir.
    try:
        setup_dir.resolve().relative_to(work_dir.resolve())
    except ValueError:
        return
    if setup_dir.exists():
        shutil.rmtree(setup_dir, ignore_errors=True)


def nice_prefix(nice_level: int) -> list[str]:
    if nice_level > 0 and shutil.which("nice") is not None and platform.system() != "Windows":
        return ["nice", "-n", str(nice_level)]
    return []


def build_cmd_and_env(
    side: str,
    wt: Path,
    out_bin: Path,
    target_dir: Path,
    gocache_dir: Path,
    base_env: dict[str, str],
    gouri_pkg: str,
    gouri_profile: str,
    tauri_manifest: str,
    cargo_profile: str,
    nice_level: int,
) -> tuple[list[str], dict[str, str]]:
    env = dict(base_env)
    prefix = nice_prefix(nice_level)
    if side == "a":
        env["GOCACHE"] = str(gocache_dir)
        env["CGO_ENABLED"] = "0"
        # Match cmd/gouri/build.go: gouri dev uses -trimpath (no -ldflags=-s -w).
        go_args = ["go", "build", "-trimpath"]
        if gouri_profile == "release":
            go_args.append("-ldflags=-s -w")
        go_args.extend(["-o", str(out_bin), gouri_pkg])
        cmd = prefix + go_args
    else:
        env["CARGO_TARGET_DIR"] = str(target_dir)
        cmd = prefix + ["cargo", "build", "--locked", "--manifest-path", str(wt / tauri_manifest)]
        if cargo_profile == "release":
            cmd.append("--release")
    return cmd, env


def target_dir_for(side: str, wt: Path, shared_target: Path, manifest_dir_rel: Path) -> Path:
    if side == "c":
        return shared_target
    return wt / manifest_dir_rel / "target"


def binary_path_for(
    side: str,
    out_bin: Path,
    target_dir: Path,
    cargo_profile: str,
    tauri_bin: str,
) -> Path:
    if side == "a":
        return out_bin
    exe = tauri_bin + (".exe" if platform.system() == "Windows" else "")
    return target_dir / cargo_profile / exe


def run_part1_side(
    side: str,
    target_n: int,
    args: argparse.Namespace,
    work_dir: Path,
    jsonl_path: Path,
    base_env: dict[str, str],
) -> None:
    setup = SETUP_LABELS[side]
    setup_dir = work_dir / f"part1-{side}"
    if setup_dir.exists():
        shutil.rmtree(setup_dir, ignore_errors=True)
    setup_dir.mkdir(parents=True, exist_ok=True)
    gocache_dir = setup_dir / "gocache"
    shared_target = setup_dir / "shared-target"
    out_dir = setup_dir / "out"
    if side == "a":
        gocache_dir.mkdir(parents=True, exist_ok=True)
        out_dir.mkdir(parents=True, exist_ok=True)

    manifest_dir_rel = Path(args.tauri_manifest).parent
    checkpoints = {int(c) for c in args.checkpoints.split(",") if c.strip().isdigit()}
    worktrees: list[Path] = []
    running_total_target_bytes = 0
    stopped_reason: str | None = None
    built_count = 0

    print(f"==> [Part 1 | side {side} ({setup})] target N={target_n}, nice={args.nice_part1}, floor={args.min_free_gib:.1f} GiB")
    try:
        for i in range(1, target_n + 1):
            avail = free_bytes(work_dir)
            avail_gib = avail / (1024 ** 3)
            if avail_gib < args.min_free_gib:
                stopped_reason = f"free_space_below_floor ({avail_gib:.2f} GiB < {args.min_free_gib:.2f} GiB)"
                print(f"    STOP before wt-{i}: {stopped_reason}")
                break

            wt = setup_dir / f"wt-{i:02d}"
            add_worktree(wt)
            worktrees.append(wt)

            marker = f"SWARM_P1_{side.upper()}_W{i:02d}"
            apply_marker_edit(wt, side, args.gouri_edit, args.tauri_edit, marker)

            tdir = target_dir_for(side, wt, shared_target, manifest_dir_rel)
            out_bin = out_dir / f"gouri-starter-{i:02d}"
            cmd, env = build_cmd_and_env(
                side=side,
                wt=wt,
                out_bin=out_bin,
                target_dir=tdir,
                gocache_dir=gocache_dir,
                base_env=base_env,
                gouri_pkg=args.gouri_pkg,
                gouri_profile=args.gouri_profile,
                tauri_manifest=args.tauri_manifest,
                cargo_profile=args.cargo_profile,
                nice_level=args.nice_part1,
            )

            t0 = time.perf_counter_ns()
            proc = subprocess.run(cmd, cwd=wt, env=env, capture_output=True, text=True, check=False)
            t1 = time.perf_counter_ns()
            elapsed_s = round((t1 - t0) / 1e9, 3)

            if proc.returncode != 0:
                sys.stderr.write(f"FAIL: Part 1 side {side} wt-{i} exit={proc.returncode}\n")
                sys.stderr.write(redact(proc.stderr[-3000:], work_dir) + "\n")
                sys.stderr.write(redact(proc.stdout[-1500:], work_dir) + "\n")
                stopped_reason = f"build_failed_exit_{proc.returncode}_at_wt_{i}"
                break

            bin_path = binary_path_for(side, out_bin, tdir, args.cargo_profile, args.tauri_bin)
            found_markers, bin_bytes, scan_err = scan_markers(bin_path, [marker])
            marker_ok = marker in found_markers

            wt_target_bytes: int | None = None
            binaries_du_bytes: int | None = None
            total_with_binaries_bytes: int | None = None
            if side == "a":
                total_bytes = du_bytes(gocache_dir)
                binaries_du_bytes = du_bytes(out_dir)
                total_with_binaries_bytes = total_bytes + binaries_du_bytes
            elif side == "b":
                wt_target_bytes = du_bytes(tdir)
                running_total_target_bytes += wt_target_bytes
                total_bytes = running_total_target_bytes
            else:
                total_bytes = du_bytes(shared_target)

            avail_after = free_bytes(work_dir)
            rec: dict[str, Any] = {
                "kind": "part1_disk",
                "time_utc": utc_now(),
                "side": side,
                "setup": setup,
                "worktree": i,
                "target_n": target_n,
                "bytes": total_bytes,
                "binaries_du_bytes": binaries_du_bytes,
                "total_with_binaries_bytes": total_with_binaries_bytes,
                "worktree_target_bytes": wt_target_bytes,
                "binary_bytes": bin_bytes,
                "seconds": elapsed_s,
                "free_bytes": avail_after,
                "free_gib": round(avail_after / (1024 ** 3), 2),
                "load_avg": load_avg(),
                "nice": args.nice_part1,
                "marker": marker,
                "marker_verified": marker_ok,
                "scan_error": scan_err,
            }
            if side == "b" and (i in checkpoints or i == target_n):
                # Cross-check incremental sum against a real multi-dir du pass.
                all_tdirs = [str(target_dir_for("b", w, shared_target, manifest_dir_rel)) for w in worktrees]
                proc_du = subprocess.run(
                    ["du", "-skc"] + all_tdirs,
                    capture_output=True,
                    text=True,
                    timeout=600,
                    check=False,
                )
                if proc_du.returncode == 0:
                    last_line = proc_du.stdout.strip().splitlines()[-1]
                    if last_line.split()[1:] == ["total"]:
                        rec["du_crosscheck_bytes"] = int(last_line.split()[0]) * 1024

            append_jsonl(jsonl_path, rec)
            built_count = i
            print(
                f"    wt-{i:02d}/{target_n}: {elapsed_s:6.2f} s | total={fmt_bytes(total_bytes)} "
                f"| free={rec['free_gib']:.2f} GiB | marker={'ok' if marker_ok else 'MISS'}"
            )

        append_jsonl(
            jsonl_path,
            {
                "kind": "part1_side_summary",
                "time_utc": utc_now(),
                "side": side,
                "setup": setup,
                "target_n": target_n,
                "largest_n_built": built_count,
                "stopped_reason": stopped_reason,
                "completed_all": built_count == target_n,
            },
        )
    finally:
        if args.keep:
            print(f"    KEEP=1: leaving {setup_dir}")
        else:
            print(f"    Cleaning up Part 1 side {side} worktrees and target dirs...")
            remove_worktrees(worktrees, setup_dir, work_dir)
            print(f"    Cleanup done; free={free_bytes(work_dir) / (1024 ** 3):.2f} GiB")


def run_part2_side(
    side: str,
    n_wt: int,
    rounds: int,
    args: argparse.Namespace,
    work_dir: Path,
    jsonl_path: Path,
    base_env: dict[str, str],
) -> None:
    setup = SETUP_LABELS[side]
    setup_dir = work_dir / f"part2-{side}"
    if setup_dir.exists():
        shutil.rmtree(setup_dir, ignore_errors=True)
    setup_dir.mkdir(parents=True, exist_ok=True)
    gocache_dir = setup_dir / "gocache"
    shared_target = setup_dir / "shared-target"
    out_dir = setup_dir / "out"
    if side == "a":
        gocache_dir.mkdir(parents=True, exist_ok=True)
        out_dir.mkdir(parents=True, exist_ok=True)

    manifest_dir_rel = Path(args.tauri_manifest).parent
    worktrees: list[Path] = []
    print(f"==> [Part 2 | side {side} ({setup})] {n_wt} warm worktrees x {rounds} rounds, nice={args.nice_part2}")
    try:
        # Step 1: create all N worktrees and build each once (warm-up).
        for i in range(1, n_wt + 1):
            avail_gib = free_bytes(work_dir) / (1024 ** 3)
            if avail_gib < args.min_free_gib:
                reason = f"free_space_below_floor_warmup ({avail_gib:.2f} GiB < {args.min_free_gib:.2f} GiB)"
                print(f"    STOP warmup before wt-{i}: {reason}")
                append_jsonl(
                    jsonl_path,
                    {
                        "kind": "part2_side_stopped",
                        "time_utc": utc_now(),
                        "side": side,
                        "setup": setup,
                        "stage": "warmup",
                        "worktrees_built": i - 1,
                        "target_n": n_wt,
                        "stopped_reason": reason,
                    },
                )
                return

            wt = setup_dir / f"wt-{i:02d}"
            add_worktree(wt)
            worktrees.append(wt)
            marker = f"SWARM_P2_{side.upper()}_WARM_W{i:02d}"
            apply_marker_edit(wt, side, args.gouri_edit, args.tauri_edit, marker)
            tdir = target_dir_for(side, wt, shared_target, manifest_dir_rel)
            out_bin = out_dir / f"gouri-starter-{i:02d}"
            cmd, env = build_cmd_and_env(
                side=side,
                wt=wt,
                out_bin=out_bin,
                target_dir=tdir,
                gocache_dir=gocache_dir,
                base_env=base_env,
                gouri_pkg=args.gouri_pkg,
                gouri_profile=args.gouri_profile,
                tauri_manifest=args.tauri_manifest,
                cargo_profile=args.cargo_profile,
                nice_level=args.nice_part2,
            )
            t0 = time.perf_counter_ns()
            proc = subprocess.run(cmd, cwd=wt, env=env, capture_output=True, text=True, check=False)
            t1 = time.perf_counter_ns()
            if proc.returncode != 0:
                sys.stderr.write(f"FAIL: Part 2 warmup side {side} wt-{i} exit={proc.returncode}\n")
                sys.stderr.write(redact(proc.stderr[-3000:], work_dir) + "\n")
                raise RuntimeError(f"warmup failed side {side} wt-{i}")
            print(f"    warmup wt-{i:02d}/{n_wt}: {(t1 - t0) / 1e9:6.2f} s | free={free_bytes(work_dir) / (1024 ** 3):.2f} GiB")

        # Step 2: R concurrent warm-rebuild rounds.
        for r in range(1, rounds + 1):
            avail_gib = free_bytes(work_dir) / (1024 ** 3)
            if avail_gib < args.min_free_gib:
                reason = f"free_space_below_floor_round_{r} ({avail_gib:.2f} GiB < {args.min_free_gib:.2f} GiB)"
                print(f"    STOP before round {r}: {reason}")
                append_jsonl(
                    jsonl_path,
                    {
                        "kind": "part2_side_stopped",
                        "time_utc": utc_now(),
                        "side": side,
                        "setup": setup,
                        "stage": f"round_{r}",
                        "worktrees_built": n_wt,
                        "target_n": n_wt,
                        "stopped_reason": reason,
                    },
                )
                break

            round_markers = [f"SWARM_P2_{side.upper()}_R{r}_W{i:02d}" for i in range(1, n_wt + 1)]
            for i, wt in enumerate(worktrees, start=1):
                apply_marker_edit(wt, side, args.gouri_edit, args.tauri_edit, round_markers[i - 1])

            load_before = load_avg()
            free_before = free_bytes(work_dir)
            barrier = threading.Barrier(n_wt + 1)
            results: list[dict[str, Any] | None] = [None] * n_wt
            t_start_holder: list[int] = [0]

            def worker(idx: int) -> None:
                i = idx + 1
                wt = worktrees[idx]
                own_marker = round_markers[idx]
                tdir = target_dir_for(side, wt, shared_target, manifest_dir_rel)
                out_bin = out_dir / f"gouri-starter-{i:02d}"
                cmd, env = build_cmd_and_env(
                    side=side,
                    wt=wt,
                    out_bin=out_bin,
                    target_dir=tdir,
                    gocache_dir=gocache_dir,
                    base_env=base_env,
                    gouri_pkg=args.gouri_pkg,
                    gouri_profile=args.gouri_profile,
                    tauri_manifest=args.tauri_manifest,
                    cargo_profile=args.cargo_profile,
                    nice_level=args.nice_part2,
                )
                barrier.wait()
                proc = subprocess.run(cmd, cwd=wt, env=env, capture_output=True, text=True, check=False)
                t_done = time.perf_counter_ns()
                elapsed_s = round((t_done - t_start_holder[0]) / 1e9, 3)

                combined = ANSI_RE.sub("", (proc.stderr or "") + "\n" + (proc.stdout or ""))
                lock_matches = LOCK_RE.findall(combined)
                lock_types = sorted({(m.strip() if m.strip() else "unspecified") for m in lock_matches})
                lock_sample = None
                if lock_matches:
                    for ln in combined.splitlines():
                        if "Blocking waiting for file lock" in ln:
                            lock_sample = redact(ln.strip(), work_dir)
                            break

                bin_path = binary_path_for(side, out_bin, tdir, args.cargo_profile, args.tauri_bin)
                found_at_finish, bin_bytes_at_finish, scan_err = scan_markers(bin_path, round_markers)

                results[idx] = {
                    "worktree": i,
                    "exit_code": proc.returncode,
                    "elapsed_s": elapsed_s,
                    "own_marker": own_marker,
                    "lock_waited": bool(lock_matches),
                    "lock_wait_count": len(lock_matches),
                    "lock_types": lock_types,
                    "lock_sample": lock_sample,
                    "bin_path_key": redact(str(bin_path), work_dir),
                    "binary_bytes_at_finish": bin_bytes_at_finish,
                    "markers_at_finish": found_at_finish,
                    "own_marker_at_finish": own_marker in found_at_finish,
                    "other_markers_at_finish": [m for m in found_at_finish if m != own_marker],
                    "scan_error_at_finish": scan_err,
                    "stderr_tail": redact(proc.stderr[-1500:], work_dir) if proc.returncode != 0 else None,
                }

            threads = [threading.Thread(target=worker, args=(idx,)) for idx in range(n_wt)]
            for t in threads:
                t.start()
            t_start_holder[0] = time.perf_counter_ns()
            barrier.wait()
            for t in threads:
                t.join()

            load_after = load_avg()
            free_after = free_bytes(work_dir)

            # Inspect every worktree's output binary after all builds have settled.
            unique_paths: set[str] = set()
            own_after_all = 0
            other_after_all = 0
            missing_own_after_all = 0
            winning_markers: set[str] = set()
            after_all_details: list[dict[str, Any]] = []
            for idx, wt in enumerate(worktrees):
                i = idx + 1
                own_marker = round_markers[idx]
                tdir = target_dir_for(side, wt, shared_target, manifest_dir_rel)
                out_bin = out_dir / f"gouri-starter-{i:02d}"
                bin_path = binary_path_for(side, out_bin, tdir, args.cargo_profile, args.tauri_bin)
                unique_paths.add(str(bin_path.resolve()))
                found_after, bin_bytes_after, scan_err_after = scan_markers(bin_path, round_markers)
                others = [m for m in found_after if m != own_marker]
                has_own = own_marker in found_after
                if has_own:
                    own_after_all += 1
                else:
                    missing_own_after_all += 1
                if others:
                    other_after_all += 1
                for m in found_after:
                    winning_markers.add(m)
                after_all_details.append(
                    {
                        "worktree": i,
                        "own_marker_after_all": has_own,
                        "other_markers_after_all": others,
                        "markers_after_all": found_after,
                        "binary_bytes_after_all": bin_bytes_after,
                        "scan_error_after_all": scan_err_after,
                    }
                )

            non_null = [x for x in results if x is not None]
            failures = [x for x in non_null if x["exit_code"] != 0]
            times_sorted = sorted(x["elapsed_s"] for x in non_null if x["exit_code"] == 0)
            first_s = times_sorted[0] if times_sorted else None
            median_s = round(statistics.median(times_sorted), 3) if times_sorted else None
            last_s = times_sorted[-1] if times_sorted else None

            lock_type_counts: dict[str, int] = {}
            lock_wait_worktrees = 0
            lock_wait_total = 0
            lock_sample_any = None
            own_at_finish = 0
            other_at_finish = 0
            for item in non_null:
                if item["lock_waited"]:
                    lock_wait_worktrees += 1
                    lock_wait_total += item["lock_wait_count"]
                    for lt in item["lock_types"]:
                        lock_type_counts[lt] = lock_type_counts.get(lt, 0) + 1
                    if lock_sample_any is None:
                        lock_sample_any = item["lock_sample"]
                if item["own_marker_at_finish"]:
                    own_at_finish += 1
                if item["other_markers_at_finish"]:
                    other_at_finish += 1

            disk_bytes = 0
            binaries_du_bytes: int | None = None
            if side == "a":
                disk_bytes = du_bytes(gocache_dir)
                binaries_du_bytes = du_bytes(out_dir)
            elif side == "c":
                disk_bytes = du_bytes(shared_target)
            else:
                all_tdirs = [str(target_dir_for("b", w, shared_target, manifest_dir_rel)) for w in worktrees]
                proc_du = subprocess.run(
                    ["du", "-skc"] + all_tdirs,
                    capture_output=True,
                    text=True,
                    timeout=600,
                    check=False,
                )
                if proc_du.returncode == 0:
                    last_line = proc_du.stdout.strip().splitlines()[-1]
                    if last_line.split()[1:] == ["total"]:
                        disk_bytes = int(last_line.split()[0]) * 1024

            rec = {
                "kind": "part2_round",
                "time_utc": utc_now(),
                "side": side,
                "setup": setup,
                "round": r,
                "rounds_total": rounds,
                "worktrees": n_wt,
                "nice": args.nice_part2,
                "failures": len(failures),
                "first_s": first_s,
                "median_s": median_s,
                "last_s": last_s,
                "elapsed_s_all_sorted": times_sorted,
                "load_avg_before": load_before,
                "load_avg_after": load_after,
                "free_bytes_before": free_before,
                "free_bytes_after": free_after,
                "free_gib_after": round(free_after / (1024 ** 3), 2),
                "disk_bytes_after_round": disk_bytes,
                "binaries_du_bytes_after_round": binaries_du_bytes,
                "lock_wait_worktrees": lock_wait_worktrees,
                "lock_wait_total_events": lock_wait_total,
                "lock_wait_type_counts": lock_type_counts,
                "lock_wait_sample": lock_sample_any,
                "unique_output_paths_after_all": len(unique_paths),
                "own_marker_at_finish_count": own_at_finish,
                "other_marker_at_finish_count": other_at_finish,
                "own_marker_after_all_count": own_after_all,
                "other_marker_after_all_count": other_after_all,
                "missing_own_marker_after_all_count": missing_own_after_all,
                "winning_markers_after_all": sorted(winning_markers),
                "per_worktree": non_null,
                "after_all_details": after_all_details,
            }
            append_jsonl(jsonl_path, rec)
            print(
                f"    round {r}/{rounds}: first={fmt_s(first_s)} median={fmt_s(median_s)} last={fmt_s(last_s)} "
                f"| fail={len(failures)} | lock_wt={lock_wait_worktrees}/{n_wt} "
                f"| own_finish={own_at_finish}/{n_wt} own_after={own_after_all}/{n_wt} other_after={other_after_all}/{n_wt} "
                f"| load={load_before}->{load_after}"
            )
    finally:
        if args.keep:
            print(f"    KEEP=1: leaving {setup_dir}")
        else:
            print(f"    Cleaning up Part 2 side {side} worktrees and target dirs...")
            remove_worktrees(worktrees, setup_dir, work_dir)
            print(f"    Cleanup done; free={free_bytes(work_dir) / (1024 ** 3):.2f} GiB")


def build_summary(jsonl_path: Path, checkpoints: tuple[int, ...] = DEFAULT_CHECKPOINTS) -> dict[str, Any]:
    meta: dict[str, Any] | None = None
    modcaches: dict[str, Any] | None = None
    p1_rows: dict[str, dict[int, dict[str, Any]]] = {"a": {}, "b": {}, "c": {}}
    p1_summaries: dict[str, dict[str, Any]] = {}
    p2_rounds: dict[str, list[dict[str, Any]]] = {"a": [], "b": [], "c": []}
    p2_stopped: dict[str, dict[str, Any]] = {}

    for raw in jsonl_path.read_text(encoding="utf-8").splitlines():
        line = raw.strip()
        if not line:
            continue
        rec = json.loads(line)
        kind = rec.get("kind")
        if kind == "meta":
            meta = rec
        elif kind == "module_caches":
            modcaches = rec
        elif kind == "part1_disk":
            p1_rows[rec["side"]][int(rec["worktree"])] = rec
        elif kind == "part1_side_summary":
            p1_summaries[rec["side"]] = rec
        elif kind == "part2_round":
            p2_rounds[rec["side"]].append(rec)
        elif kind == "part2_side_stopped":
            p2_stopped[rec["side"]] = rec

    all_ns: set[int] = set(checkpoints)
    for side in ("a", "b", "c"):
        if p1_rows[side]:
            all_ns.add(max(p1_rows[side].keys()))
    table_ns = []
    for n in sorted(all_ns):
        if any(n in p1_rows[s] for s in ("a", "b", "c")):
            table_ns.append(n)

    disk_table: list[dict[str, Any]] = []
    for n in table_ns:
        a = p1_rows["a"].get(n)
        b = p1_rows["b"].get(n)
        c = p1_rows["c"].get(n)
        a_cache = a["bytes"] if a else None
        a_bins = a.get("binaries_du_bytes") if a else None
        a_with_bins = a.get("total_with_binaries_bytes") if a else None
        if a_with_bins is None and a_cache is not None and a_bins is not None:
            a_with_bins = a_cache + a_bins
        b_bytes = b["bytes"] if b else None
        c_bytes = c["bytes"] if c else None
        row: dict[str, Any] = {
            "n": n,
            "a_gouri_cache_bytes": a_cache,
            "a_gouri_binaries_du_bytes": a_bins,
            "a_gouri_cache_plus_bins_bytes": a_with_bins,
            "b_tauri_per_wt_bytes": b_bytes,
            "c_tauri_shared_bytes": c_bytes,
            "ratio_b_over_a_cache": round(b_bytes / a_cache, 2) if (a_cache and b_bytes) else None,
            "ratio_b_over_a_with_bins": round(b_bytes / a_with_bins, 2) if (a_with_bins and b_bytes) else None,
            "ratio_c_over_a_cache": round(c_bytes / a_cache, 2) if (a_cache and c_bytes) else None,
            "ratio_c_over_a_with_bins": round(c_bytes / a_with_bins, 2) if (a_with_bins and c_bytes) else None,
        }
        disk_table.append(row)

    time_summary: dict[str, Any] = {}
    for side in ("a", "b", "c"):
        rounds = p2_rounds[side]
        if not rounds:
            continue
        firsts = [r["first_s"] for r in rounds if r.get("first_s") is not None]
        medians = [r["median_s"] for r in rounds if r.get("median_s") is not None]
        lasts = [r["last_s"] for r in rounds if r.get("last_s") is not None]
        time_summary[side] = {
            "setup": SETUP_LABELS[side],
            "rounds": len(rounds),
            "worktrees": rounds[0]["worktrees"],
            "first_s_values": firsts,
            "first_s_median": round(statistics.median(firsts), 3) if firsts else None,
            "median_s_values": medians,
            "median_s_median": round(statistics.median(medians), 3) if medians else None,
            "last_s_values": lasts,
            "last_s_median": round(statistics.median(lasts), 3) if lasts else None,
            "lock_wait_worktrees_per_round": [r["lock_wait_worktrees"] for r in rounds],
            "lock_wait_type_counts_total": _merge_counts([r.get("lock_wait_type_counts", {}) for r in rounds]),
            "lock_wait_sample": next((r.get("lock_wait_sample") for r in rounds if r.get("lock_wait_sample")), None),
            "unique_output_paths_after_all": [r["unique_output_paths_after_all"] for r in rounds],
            "own_marker_at_finish_per_round": [r["own_marker_at_finish_count"] for r in rounds],
            "other_marker_at_finish_per_round": [r["other_marker_at_finish_count"] for r in rounds],
            "own_marker_after_all_per_round": [r["own_marker_after_all_count"] for r in rounds],
            "other_marker_after_all_per_round": [r["other_marker_after_all_count"] for r in rounds],
            "missing_own_marker_after_all_per_round": [r["missing_own_marker_after_all_count"] for r in rounds],
            "failures_per_round": [r["failures"] for r in rounds],
            "load_avg_before_per_round": [r["load_avg_before"] for r in rounds],
            "load_avg_after_per_round": [r["load_avg_after"] for r in rounds],
        }

    return {
        "generated_utc": utc_now(),
        "meta": meta,
        "module_caches": modcaches,
        "part1_side_summaries": p1_summaries,
        "part1_disk_table": disk_table,
        "part2_time_summary": time_summary,
        "part2_stopped": p2_stopped,
    }


def _merge_counts(dicts: list[dict[str, int]]) -> dict[str, int]:
    out: dict[str, int] = {}
    for d in dicts:
        for k, v in d.items():
            out[k] = out.get(k, 0) + v
    return out


def print_tables(summary: dict[str, Any]) -> None:
    mod = summary.get("module_caches") or {}
    meta = summary.get("meta") or {}
    scc = meta.get("sccache") or {}
    ccfg = meta.get("cargo_config") or {}

    print()
    print("### Swarm Worktree Benchmark Results (measured, no extrapolation)")
    print()
    if meta:
        host = meta.get("host", {})
        tc = meta.get("toolchain", {})
        print(
            f"- **Host:** {host.get('os')} {host.get('os_version', '')} (`{host.get('arch')}`, "
            f"{host.get('cpu', 'unknown')}, {host.get('cpu_cores')} cores)"
        )
        print(
            f"- **Toolchain:** `{tc.get('go_version')}` (`{tc.get('go_flags')}`) · "
            f"`{tc.get('cargo_version')}` · `{tc.get('rustc_version')}` · profile `{tc.get('cargo_profile')}`"
        )
        if scc.get("installed"):
            print(f"- **sccache:** installed (`{scc.get('version')}`), **not measured**")
        if ccfg.get("rustc_wrapper_configured") or ccfg.get("cargo_build_jobs") is not None:
            print(
                f"- **Host Cargo config:** rustc wrapper configured={ccfg.get('rustc_wrapper_configured')}, "
                f"jobs={ccfg.get('cargo_build_jobs')}, CARGO_INCREMENTAL={ccfg.get('cargo_incremental_env')}"
            )
    if mod:
        print(
            f"- **Module caches (filled before, not counted in table):** "
            f"Go `GOMODCACHE` {fmt_bytes(mod.get('gomodcache_du_bytes'))} · "
            f"Cargo `registry+git` {fmt_bytes(mod.get('cargo_modcache_total_du_bytes'))}"
        )
    print()

    disk = summary.get("part1_disk_table") or []
    if disk:
        print("#### Part 1: Disk usage (`du`, real measured worktrees)")
        print()
        print(
            "| N | a1. Gouri `GOCACHE` | a2. Gouri `GOCACHE` + bins | b. Tauri per-wt `target/` "
            "| b/a1 | b/a2 | c. Tauri shared `target/` | c/a1 | c/a2 |"
        )
        print("| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
        for r in disk:
            a1 = r.get("a_gouri_cache_bytes")
            a2 = r.get("a_gouri_cache_plus_bins_bytes")
            bb = r.get("b_tauri_per_wt_bytes")
            cb = r.get("c_tauri_shared_bytes")
            b_a1 = f"{r['ratio_b_over_a_cache']:.1f}×" if r.get("ratio_b_over_a_cache") is not None else "—"
            b_a2 = f"{r['ratio_b_over_a_with_bins']:.1f}×" if r.get("ratio_b_over_a_with_bins") is not None else "—"
            c_a1 = f"{r['ratio_c_over_a_cache']:.1f}×" if r.get("ratio_c_over_a_cache") is not None else "—"
            c_a2 = f"{r['ratio_c_over_a_with_bins']:.1f}×" if r.get("ratio_c_over_a_with_bins") is not None else "—"
            print(
                f"| {r['n']} | {fmt_bytes(a1) if a1 is not None else '—'} "
                f"| {fmt_bytes(a2) if a2 is not None else '—'} "
                f"| {fmt_bytes(bb) if bb is not None else '—'} "
                f"| {b_a1} | {b_a2} "
                f"| {fmt_bytes(cb) if cb is not None else '—'} "
                f"| {c_a1} | {c_a2} |"
            )
        print()

    ts = summary.get("part2_time_summary") or {}
    if ts:
        print("#### Part 2: Concurrent warm 1-line rebuild wall time (all worktrees launched together)")
        print()
        print("| Setup | N | Rounds | First (median) | Median (median) | Last (median) | Lock waits / round | Own binary after all |")
        print("| --- | ---: | ---: | ---: | ---: | ---: | --- | --- |")
        for side in ("a", "b", "c"):
            if side not in ts:
                continue
            s = ts[side]
            lw = "/".join(str(x) for x in s["lock_wait_worktrees_per_round"])
            own = ", ".join(f"{x}/{s['worktrees']}" for x in s["own_marker_after_all_per_round"])
            print(
                f"| {side}. `{s['setup']}` | {s['worktrees']} | {s['rounds']} "
                f"| {fmt_s(s['first_s_median'])} | {fmt_s(s['median_s_median'])} | {fmt_s(s['last_s_median'])} "
                f"| {lw} | {own} |"
            )
        print()


def parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(description="Multi-worktree disk and concurrent rebuild benchmark (Gouri vs Tauri).")
    p.add_argument("n", nargs="?", type=int, default=5, help="Default worktree count for Part 1 (default: 5)")
    p.add_argument("--part", choices=("both", "disk", "time"), default="both")
    p.add_argument("--sides", default="a,b,c", help="Comma-separated setups to run: a,b,c")
    p.add_argument("--part1-n", type=int, default=None, help="Override worktree count for Part 1")
    p.add_argument("--part2-n", type=int, default=None, help="Override worktree count for Part 2 (default: min(n, 20))")
    p.add_argument("--part2-rounds", type=int, default=None, help="Concurrent rounds in Part 2 (default: 1 if n<20 else 3)")
    p.add_argument("--checkpoints", default=",".join(str(x) for x in DEFAULT_CHECKPOINTS))
    p.add_argument("--work-dir", default=None, help="Scratch root for worktrees and target/GOCACHE dirs")
    p.add_argument("--min-free-gib", type=float, default=5.0, help="Stop before a worktree if free space drops below this")
    p.add_argument("--nice-part1", type=int, default=0)
    p.add_argument("--nice-part2", type=int, default=0)
    p.add_argument("--jsonl", default=None, help="Output JSONL log path")
    p.add_argument("--summary-json", default=None, help="Output summary JSON path")
    p.add_argument("--append", action="store_true", help="Append to existing JSONL instead of overwriting")
    p.add_argument("--gouri-pkg", default="./benchmarks/repro/gouri-starter")
    p.add_argument("--gouri-edit", default="benchmarks/repro/gouri-starter/main.go")
    p.add_argument("--tauri-manifest", default="benchmarks/repro/tauri-starter/Cargo.toml")
    p.add_argument("--tauri-edit", default="benchmarks/repro/tauri-starter/src/main.rs")
    p.add_argument("--tauri-bin", default="tauri-starter")
    p.add_argument("--gouri-profile", choices=("release", "dev"), default=None, help="Gouri build profile (defaults to match --cargo-profile)")
    p.add_argument("--cargo-profile", choices=("release", "debug"), default="release")
    p.add_argument("--skip-mod-download", action="store_true")
    p.add_argument("--skip-modcache-du", action="store_true")
    p.add_argument("--keep", action="store_true", help="Keep temp worktrees and target dirs after run")
    p.add_argument("--no-table", action="store_true")
    p.add_argument("--summarize-only", action="store_true", help="Only build summary JSON and print tables from --jsonl")
    return p.parse_args()


def main() -> int:
    args = parse_args()
    if args.n < 1:
        sys.stderr.write("FAIL: N must be >= 1\n")
        return 1
    sides = [s.strip() for s in args.sides.split(",") if s.strip()]
    for s in sides:
        if s not in SETUP_LABELS:
            sys.stderr.write(f"FAIL: unknown side {s!r}; expected a, b, or c\n")
            return 1

    if args.summarize_only:
        if not args.jsonl:
            sys.stderr.write("FAIL: --summarize-only requires --jsonl\n")
            return 1
        jsonl_path = Path(args.jsonl).resolve()
        checkpoints = tuple(int(c) for c in args.checkpoints.split(",") if c.strip().isdigit())
        summary = build_summary(jsonl_path, checkpoints)
        if args.summary_json:
            Path(args.summary_json).parent.mkdir(parents=True, exist_ok=True)
            Path(args.summary_json).write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")
        if not args.no_table:
            print_tables(summary)
        return 0

    for tool in ("go", "cargo", "git", "du"):
        if shutil.which(tool) is None:
            sys.stderr.write(f"FAIL: required tool not found in PATH: {tool}\n")
            return 1

    part1_n = args.part1_n if args.part1_n is not None else args.n
    part2_n = args.part2_n if args.part2_n is not None else min(args.n, 20)
    part2_rounds = args.part2_rounds if args.part2_rounds is not None else (3 if part2_n >= 20 else 1)

    created_temp_root = False
    if args.work_dir:
        work_dir = Path(args.work_dir).resolve()
        work_dir.mkdir(parents=True, exist_ok=True)
    else:
        work_dir = Path(tempfile.mkdtemp(prefix="gouri-swarm-bench-")).resolve()
        created_temp_root = True

    jsonl_path = (
        Path(args.jsonl).resolve()
        if args.jsonl
        else (REPO_ROOT / "benchmarks" / "repro" / "swarm_last_run.jsonl")
    )
    summary_path = (
        Path(args.summary_json).resolve()
        if args.summary_json
        else (REPO_ROOT / "benchmarks" / "repro" / "swarm_last_run.json")
    )
    jsonl_path.parent.mkdir(parents=True, exist_ok=True)
    summary_path.parent.mkdir(parents=True, exist_ok=True)

    if args.gouri_profile is None:
        args.gouri_profile = "release" if args.cargo_profile == "release" else "dev"

    base_env = ensure_modcache_env(os.environ.copy())
    base_env, clean_cargo_home = prepare_clean_cargo_env(base_env, work_dir)

    try:
        if not args.append or not jsonl_path.exists():
            jsonl_path.write_text("", encoding="utf-8")
            meta = collect_host_meta(
                args.cargo_profile,
                args.gouri_profile,
                args.gouri_pkg,
                args.tauri_manifest,
                effective_env=base_env,
                cargo_home_isolated=True,
            )
            append_jsonl(jsonl_path, {"kind": "meta", **meta})

            if not args.skip_mod_download:
                print("==> Filling module caches before measurement (excluded from disk totals)...")
                r_go = subprocess.run(["go", "mod", "download"], cwd=REPO_ROOT, env=base_env, capture_output=True, text=True, check=False)
                if r_go.returncode != 0:
                    sys.stderr.write(f"FAIL: go mod download failed:\n{redact(r_go.stderr[-2000:], work_dir)}\n")
                    return 1
                r_cargo = subprocess.run(
                    ["cargo", "fetch", "--locked", "--manifest-path", str(REPO_ROOT / args.tauri_manifest)],
                    cwd=REPO_ROOT,
                    env=base_env,
                    capture_output=True,
                    text=True,
                    check=False,
                )
                if r_cargo.returncode != 0:
                    sys.stderr.write(f"FAIL: cargo fetch failed:\n{redact(r_cargo.stderr[-2000:], work_dir)}\n")
                    return 1

            modcaches = measure_modcaches(base_env, skip_du=args.skip_modcache_du)
            append_jsonl(jsonl_path, {"kind": "module_caches", "time_utc": utc_now(), **modcaches})
            print(
                f"    GOMODCACHE={fmt_bytes(modcaches.get('gomodcache_du_bytes'))} | "
                f"CARGO registry+git={fmt_bytes(modcaches.get('cargo_modcache_total_du_bytes'))}"
            )

        if args.part in ("both", "disk"):
            for side in sides:
                run_part1_side(side, part1_n, args, work_dir, jsonl_path, base_env)

        if args.part in ("both", "time"):
            for side in sides:
                run_part2_side(side, part2_n, part2_rounds, args, work_dir, jsonl_path, base_env)

        checkpoints = tuple(int(c) for c in args.checkpoints.split(",") if c.strip().isdigit())
        summary = build_summary(jsonl_path, checkpoints)
        summary_path.write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")
        if not args.no_table:
            print_tables(summary)
        print(f"Raw JSONL: {redact(str(jsonl_path), work_dir)}")
        print(f"Summary JSON: {redact(str(summary_path), work_dir)}")
        return 0
    finally:
        cleanup_clean_cargo_home(clean_cargo_home)
        if created_temp_root and not args.keep and work_dir.exists():
            shutil.rmtree(work_dir, ignore_errors=True)


if __name__ == "__main__":
    raise SystemExit(main())
