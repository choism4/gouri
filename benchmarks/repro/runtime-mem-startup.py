#!/usr/bin/env python3
"""macOS CI benchmark: start-up time and host + WebKit memory for Gouri vs Tauri.

IMPORTANT: Run ONLY on a GitHub Actions macOS runner (never on a developer
desktop). Opens real windows for both apps in the same job, alternating
Gouri and Tauri across --runs iterations.

How WebKit helper processes are attributed identically for both apps:
- Before launching each app, snapshot all PIDs matching `com.apple.WebKit.`.
- Launch the app binary directly and wait for its ready line on stderr.
  Start-up time = monotonic ms from Popen() to that ready line.
- Wait --settle-s seconds (default 3.0) with the window open.
- Record host RSS (`ps -o rss=`) and physical footprint (`footprint` if
  available) plus any NEW `com.apple.WebKit.*` PIDs spawned since the
  pre-launch snapshot (WebContent, GPU, Networking).
- Terminate the host process and wait up to 5 s for new WebKit helpers to exit.
"""

from __future__ import annotations

import argparse
import json
import os
import platform
import re
import shutil
import signal
import statistics
import subprocess
import sys
import tempfile
import threading
import time
from datetime import datetime, timezone
from pathlib import Path


def summarize(vals: list[float]) -> dict | None:
    if not vals:
        return None
    return {
        "values": [round(v, 2) for v in vals],
        "median": round(statistics.median(vals), 2),
        "min": round(min(vals), 2),
        "max": round(max(vals), 2),
        "count": len(vals),
    }


def list_processes() -> list[tuple[int, int, str]]:
    """Return list of (pid, rss_kib, command)."""
    out = subprocess.check_output(
        ["ps", "-ax", "-o", "pid=,rss=,comm="], text=True
    )
    rows: list[tuple[int, int, str]] = []
    for line in out.splitlines():
        parts = line.strip().split(None, 2)
        if len(parts) < 3:
            continue
        try:
            pid = int(parts[0])
            rss_kib = int(parts[1])
        except ValueError:
            continue
        rows.append((pid, rss_kib, parts[2]))
    return rows


def webkit_pids(procs: list[tuple[int, int, str]]) -> dict[int, tuple[int, str]]:
    found: dict[int, tuple[int, str]] = {}
    for pid, rss_kib, comm in procs:
        if "WebKit" in comm:
            found[pid] = (rss_kib, os.path.basename(comm))
    return found


def phys_footprint_bytes(pid: int) -> int | None:
    if not shutil.which("footprint"):
        return None
    try:
        proc = subprocess.run(
            ["footprint", "-p", str(pid)],
            capture_output=True,
            text=True,
            timeout=10,
        )
        m = re.search(r"phys_footprint:\s+([\d.]+)\s*([KMG]?B)", proc.stdout)
        if not m:
            return None
        val = float(m.group(1))
        unit = m.group(2)
        mult = {"B": 1, "KB": 1024, "MB": 1024**2, "GB": 1024**3}.get(unit, 1)
        return int(val * mult)
    except Exception:
        return None


def run_one(
    label: str,
    cmd: list[str],
    ready_marker: str,
    settle_s: float,
    timeout_s: float,
    env: dict[str, str],
) -> dict:
    before_wk = webkit_pids(list_processes())
    ready_event = threading.Event()
    ready_ms: list[float] = []
    stderr_lines: list[str] = []

    t0 = time.perf_counter_ns()
    proc = subprocess.Popen(
        cmd,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.PIPE,
        text=True,
        env=env,
    )

    def reader() -> None:
        assert proc.stderr is not None
        for line in proc.stderr:
            stderr_lines.append(line.rstrip())
            if not ready_event.is_set() and ready_marker in line:
                t1 = time.perf_counter_ns()
                ready_ms.append((t1 - t0) / 1e6)
                ready_event.set()

    th = threading.Thread(target=reader, daemon=True)
    th.start()

    try:
        if not ready_event.wait(timeout=timeout_s):
            raise RuntimeError(
                f"{label}: timed out waiting for '{ready_marker}' (exit={proc.poll()}); "
                f"stderr tail: {stderr_lines[-10:]}"
            )
        startup_ms = ready_ms[0]
        time.sleep(settle_s)

        procs = list_processes()
        host_rss_kib = 0
        for pid, rss_kib, _ in procs:
            if pid == proc.pid:
                host_rss_kib = rss_kib
                break
        host_fp = phys_footprint_bytes(proc.pid)

        after_wk = webkit_pids(procs)
        new_wk = {
            pid: info for pid, info in after_wk.items() if pid not in before_wk
        }
        wk_detail = []
        wk_rss_kib = 0
        wk_fp_total = 0
        wk_fp_ok = True
        for pid, (rss_kib, name) in sorted(new_wk.items()):
            wk_rss_kib += rss_kib
            fp = phys_footprint_bytes(pid)
            if fp is None:
                wk_fp_ok = False
            else:
                wk_fp_total += fp
            wk_detail.append(
                {
                    "pid": pid,
                    "name": name,
                    "rss_mib": round(rss_kib / 1024.0, 2),
                    "phys_footprint_mib": round(fp / (1024**2), 2) if fp is not None else None,
                }
            )

        return {
            "startup_ms": round(startup_ms, 2),
            "host_rss_mib": round(host_rss_kib / 1024.0, 2),
            "webkit_rss_mib": round(wk_rss_kib / 1024.0, 2),
            "total_rss_mib": round((host_rss_kib + wk_rss_kib) / 1024.0, 2),
            "host_phys_footprint_mib": round(host_fp / (1024**2), 2) if host_fp is not None else None,
            "webkit_phys_footprint_mib": round(wk_fp_total / (1024**2), 2) if (new_wk and wk_fp_ok) else (0.0 if not new_wk else None),
            "total_phys_footprint_mib": round((host_fp + wk_fp_total) / (1024**2), 2) if (host_fp is not None and wk_fp_ok) else None,
            "webkit_processes": wk_detail,
            "load_avg": [round(x, 2) for x in os.getloadavg()],
        }
    finally:
        if proc.poll() is None:
            proc.send_signal(signal.SIGTERM)
            try:
                proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait(timeout=5)
        th.join(timeout=2)
        # Brief pause for WebKit XPC helpers to wind down before next run.
        deadline = time.time() + 5.0
        while time.time() < deadline:
            now_wk = webkit_pids(list_processes())
            if not any(pid not in before_wk for pid in now_wk):
                break
            time.sleep(0.25)
        time.sleep(1.0)


def main() -> int:
    if platform.system() != "Darwin":
        print("FAIL: macOS only", file=sys.stderr)
        return 1
    ap = argparse.ArgumentParser()
    ap.add_argument("--gouri-bin", required=True)
    ap.add_argument("--tauri-bin", required=True)
    ap.add_argument("--runs", type=int, default=3)
    ap.add_argument("--settle-s", type=float, default=3.0)
    ap.add_argument("--timeout-s", type=float, default=20.0)
    ap.add_argument("--out-json", required=True)
    args = ap.parse_args()

    gouri_bin = str(Path(args.gouri_bin).resolve())
    tauri_bin = str(Path(args.tauri_bin).resolve())
    env = os.environ.copy()

    g_runs: list[dict] = []
    t_runs: list[dict] = []
    for r in range(1, args.runs + 1):
        print(f"=== Run {r}/{args.runs}: Gouri ===", flush=True)
        g = run_one(
            "gouri",
            [gouri_bin, "--hold", f"{int(args.settle_s + 5)}s"],
            '"event":"smoke.pass"',
            args.settle_s,
            args.timeout_s,
            env,
        )
        g["run"] = r
        g_runs.append(g)
        print(f"  Gouri: {g}", flush=True)

        print(f"=== Run {r}/{args.runs}: Tauri ===", flush=True)
        t_env = env.copy()
        t_env["BENCH_PRINT_READY"] = "1"
        t = run_one(
            "tauri",
            [tauri_bin],
            "bench.ready",
            args.settle_s,
            args.timeout_s,
            t_env,
        )
        t["run"] = r
        t_runs.append(t)
        print(f"  Tauri: {t}", flush=True)

    def sum_field(rows: list[dict], key: str) -> dict | None:
        vals = [row[key] for row in rows if row.get(key) is not None]
        return summarize(vals) if vals else None

    report = {
        "timestamp_utc": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "host": {
            "os": platform.system(),
            "os_version": subprocess.check_output(["sw_vers", "-productVersion"], text=True).strip(),
            "os_build": subprocess.check_output(["sw_vers", "-buildVersion"], text=True).strip(),
            "arch": platform.machine(),
            "cpu": subprocess.check_output(["sysctl", "-n", "machdep.cpu.brand_string"], text=True).strip(),
            "cpu_cores": os.cpu_count(),
            "memory_bytes": int(subprocess.check_output(["sysctl", "-n", "hw.memsize"], text=True).strip()),
            "ci_runner": os.environ.get("RUNNER_NAME", "local"),
        },
        "settle_seconds": args.settle_s,
        "runs_per_side": args.runs,
        "gouri": {
            "bin": os.path.basename(gouri_bin),
            "ready_marker": "smoke.pass (ping + 1 MiB binary + plugin:fs|exists)",
            "startup_ms": sum_field(g_runs, "startup_ms"),
            "host_rss_mib": sum_field(g_runs, "host_rss_mib"),
            "webkit_rss_mib": sum_field(g_runs, "webkit_rss_mib"),
            "total_rss_mib": sum_field(g_runs, "total_rss_mib"),
            "host_phys_footprint_mib": sum_field(g_runs, "host_phys_footprint_mib"),
            "webkit_phys_footprint_mib": sum_field(g_runs, "webkit_phys_footprint_mib"),
            "total_phys_footprint_mib": sum_field(g_runs, "total_phys_footprint_mib"),
            "runs": g_runs,
        },
        "tauri": {
            "bin": os.path.basename(tauri_bin),
            "ready_marker": "bench.ready (ping IPC)",
            "startup_ms": sum_field(t_runs, "startup_ms"),
            "host_rss_mib": sum_field(t_runs, "host_rss_mib"),
            "webkit_rss_mib": sum_field(t_runs, "webkit_rss_mib"),
            "total_rss_mib": sum_field(t_runs, "total_rss_mib"),
            "host_phys_footprint_mib": sum_field(t_runs, "host_phys_footprint_mib"),
            "webkit_phys_footprint_mib": sum_field(t_runs, "webkit_phys_footprint_mib"),
            "total_phys_footprint_mib": sum_field(t_runs, "total_phys_footprint_mib"),
            "runs": t_runs,
        },
    }
    out = Path(args.out_json)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
    print(f"Saved {out}", flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
