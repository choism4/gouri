#!/usr/bin/env python3
"""macOS CI benchmark: start-up time and host + WebKit memory for Gouri vs Tauri.

IMPORTANT: Run ONLY on a GitHub Actions macOS runner (never on a developer
desktop). Opens real windows for both apps in the same job using identical
ready markers (`bench.ready` printed to stderr inside `ping` when
`BENCH_PRINT_READY=1`), identical environment, and identical termination.

Protocol:
- One uncounted warm-up launch of each app before measurement (recorded in JSON).
- Alternate which side goes first in each round (round 1: Gouri, Tauri;
  round 2: Tauri, Gouri; ...).
- Before each launch, wait (up to --load-wait-s) until 1-minute load average
  is below the CPU core count; record load and wait time.
- Record host and newly spawned `com.apple.WebKit.*` helper processes via
  `ps -o rss=` and `footprint` after --settle-s seconds.
- Validate WebKit attribution: require exactly 1 WebContent, at most 1
  Networking, at most 1 GPU, and 0 other WebKit helper processes. Invalid runs
  are NEVER silently dropped; they are stored in `invalid_runs` with their
  reason and repeated up to --max-retries per side.
- Exit non-zero if either side finishes with fewer valid runs than --runs.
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


def parse_ps_output(out: str) -> list[tuple[int, int, str]]:
    """Parse `ps -ax -o pid=,rss=,comm=` into (pid, rss_kib, comm) tuples."""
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


def list_processes() -> list[tuple[int, int, str]]:
    out = subprocess.check_output(
        ["ps", "-ax", "-o", "pid=,rss=,comm="], text=True
    )
    return parse_ps_output(out)


def webkit_pids(procs: list[tuple[int, int, str]]) -> dict[int, tuple[int, str]]:
    found: dict[int, tuple[int, str]] = {}
    for pid, rss_kib, comm in procs:
        if "WebKit" in comm:
            found[pid] = (rss_kib, os.path.basename(comm))
    return found


def classify_webkit_name(name: str) -> str:
    low = name.lower()
    if "webcontent" in low:
        return "webcontent"
    if "networking" in low:
        return "networking"
    if "gpu" in low:
        return "gpu"
    return "other"


def validate_webkit_processes(wk_detail: list[dict]) -> tuple[bool, str | None, dict[str, int]]:
    """Require exactly 1 WebContent, <=1 Networking, <=1 GPU, and 0 other."""
    counts = {"webcontent": 0, "networking": 0, "gpu": 0, "other": 0}
    for proc in wk_detail:
        kind = classify_webkit_name(proc.get("name", ""))
        counts[kind] += 1

    reasons: list[str] = []
    if counts["webcontent"] != 1:
        reasons.append(f"expected 1 WebContent process, got {counts['webcontent']}")
    if counts["networking"] > 1:
        reasons.append(f"expected at most 1 Networking process, got {counts['networking']}")
    if counts["gpu"] > 1:
        reasons.append(f"expected at most 1 GPU process, got {counts['gpu']}")
    if counts["other"] > 0:
        reasons.append(f"unexpected other WebKit processes: {counts['other']}")
    if reasons:
        return False, "; ".join(reasons), counts
    return True, None, counts


def parse_footprint_bytes(stdout: str) -> int | None:
    """Parse `footprint -p <pid>` output for phys_footprint bytes."""
    m = re.search(r"phys_footprint:\s+([\d.]+)\s*([KMG]?B)", stdout)
    if not m:
        return None
    val = float(m.group(1))
    unit = m.group(2)
    mult = {"B": 1, "KB": 1024, "MB": 1024**2, "GB": 1024**3}.get(unit)
    if mult is None:
        return None
    return int(round(val * mult))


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
        return parse_footprint_bytes(proc.stdout)
    except Exception:
        return None


def round_order(round_idx: int) -> tuple[str, str]:
    """Return alternating side order for 1-indexed round_idx."""
    return ("gouri", "tauri") if (round_idx % 2 == 1) else ("tauri", "gouri")


def wait_for_low_load(cores: int, max_wait_s: float, poll_s: float = 1.0) -> tuple[list[float], float, bool]:
    """Wait until 1-minute load average is below `cores`, up to max_wait_s."""
    t0 = time.monotonic()
    timed_out = False
    while True:
        load = [round(x, 2) for x in os.getloadavg()]
        if cores <= 0 or load[0] < float(cores):
            break
        if (time.monotonic() - t0) >= max_wait_s:
            timed_out = True
            break
        time.sleep(poll_s)
    return load, round(time.monotonic() - t0, 2), timed_out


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
            return {
                "valid": False,
                "invalid_reason": (
                    f"{label}: timed out waiting for '{ready_marker}' "
                    f"(exit={proc.poll()}); stderr tail: {stderr_lines[-5:]}"
                ),
                "startup_ms": None,
                "host_rss_mib": None,
                "webkit_rss_mib": None,
                "total_rss_mib": None,
                "host_phys_footprint_mib": None,
                "webkit_phys_footprint_mib": None,
                "total_phys_footprint_mib": None,
                "webkit_processes": [],
                "webkit_counts": {"webcontent": 0, "networking": 0, "gpu": 0, "other": 0},
                "load_after": [round(x, 2) for x in os.getloadavg()],
            }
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
                    "kind": classify_webkit_name(name),
                    "rss_mib": round(rss_kib / 1024.0, 2),
                    "phys_footprint_mib": round(fp / (1024**2), 2) if fp is not None else None,
                }
            )

        is_valid, invalid_reason, wk_counts = validate_webkit_processes(wk_detail)
        return {
            "valid": is_valid,
            "invalid_reason": invalid_reason,
            "startup_ms": round(startup_ms, 2),
            "host_rss_mib": round(host_rss_kib / 1024.0, 2),
            "webkit_rss_mib": round(wk_rss_kib / 1024.0, 2),
            "total_rss_mib": round((host_rss_kib + wk_rss_kib) / 1024.0, 2),
            "host_phys_footprint_mib": round(host_fp / (1024**2), 2) if host_fp is not None else None,
            "webkit_phys_footprint_mib": (
                round(wk_fp_total / (1024**2), 2) if (new_wk and wk_fp_ok) else None
            ),
            "total_phys_footprint_mib": (
                round((host_fp + wk_fp_total) / (1024**2), 2)
                if (host_fp is not None and new_wk and wk_fp_ok)
                else None
            ),
            "webkit_processes": wk_detail,
            "webkit_counts": wk_counts,
            "load_after": [round(x, 2) for x in os.getloadavg()],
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
        deadline = time.time() + 8.0
        while time.time() < deadline:
            now_wk = webkit_pids(list_processes())
            if not any(pid not in before_wk for pid in now_wk):
                break
            time.sleep(0.25)
        time.sleep(1.0)


def summarize_side(rows: list[dict]) -> dict:
    def field(key: str) -> dict | None:
        vals = [row[key] for row in rows if row.get(key) is not None]
        return summarize(vals) if vals else None

    return {
        "startup_ms": field("startup_ms"),
        "host_phys_footprint_mib": field("host_phys_footprint_mib"),
        "webkit_phys_footprint_mib": field("webkit_phys_footprint_mib"),
        "total_phys_footprint_mib": field("total_phys_footprint_mib"),
        "host_rss_mib": field("host_rss_mib"),
        "webkit_rss_mib": field("webkit_rss_mib"),
        "total_rss_mib": field("total_rss_mib"),
    }


def main() -> int:
    if platform.system() != "Darwin":
        print("FAIL: macOS only", file=sys.stderr)
        return 1
    ap = argparse.ArgumentParser()
    ap.add_argument("--gouri-bin", required=True)
    ap.add_argument("--tauri-bin", required=True)
    ap.add_argument("--runs", type=int, default=10)
    ap.add_argument("--max-retries", type=int, default=10)
    ap.add_argument("--settle-s", type=float, default=3.0)
    ap.add_argument("--timeout-s", type=float, default=20.0)
    ap.add_argument("--load-wait-s", type=float, default=60.0)
    ap.add_argument("--out-json", required=True)
    args = ap.parse_args()

    gouri_bin = str(Path(args.gouri_bin).resolve())
    tauri_bin = str(Path(args.tauri_bin).resolve())
    cores = os.cpu_count() or 1

    # Identical environment and marker for both sides.
    shared_env = os.environ.copy()
    shared_env["BENCH_PRINT_READY"] = "1"
    ready_marker = "bench.ready"
    bins = {"gouri": gouri_bin, "tauri": tauri_bin}

    # Uncounted warm-up: one launch of each app.
    warmup: dict[str, dict] = {}
    for side in ("gouri", "tauri"):
        load_b, waited_s, timed_out = wait_for_low_load(cores, args.load_wait_s)
        print(f"=== Warmup: {side} (load={load_b}, waited={waited_s}s) ===", flush=True)
        res = run_one(side, [bins[side]], ready_marker, args.settle_s, args.timeout_s, shared_env)
        res["load_before"] = load_b
        res["load_waited_s"] = waited_s
        res["load_timed_out"] = timed_out
        res["counted"] = False
        warmup[side] = res
        print(f"  Warmup {side}: valid={res['valid']} startup_ms={res['startup_ms']} wk={res['webkit_counts']}", flush=True)

    valid_runs: dict[str, list[dict]] = {"gouri": [], "tauri": []}
    invalid_runs: dict[str, list[dict]] = {"gouri": [], "tauri": []}
    round_idx = 0

    def measure_one(side: str, rnd: int, pos: int) -> None:
        load_b, waited_s, timed_out = wait_for_low_load(cores, args.load_wait_s)
        print(
            f"=== Round {rnd} [{pos}/2]: {side} "
            f"(valid={len(valid_runs[side])}/{args.runs}, load={load_b}, waited={waited_s}s) ===",
            flush=True,
        )
        res = run_one(side, [bins[side]], ready_marker, args.settle_s, args.timeout_s, shared_env)
        res["round"] = rnd
        res["order_in_round"] = pos
        res["load_before"] = load_b
        res["load_waited_s"] = waited_s
        res["load_timed_out"] = timed_out
        if res["valid"]:
            res["run"] = len(valid_runs[side]) + 1
            valid_runs[side].append(res)
            print(
                f"  VALID {side} #{res['run']}: startup={res['startup_ms']}ms "
                f"host_fp={res['host_phys_footprint_mib']}MiB "
                f"wk_fp={res['webkit_phys_footprint_mib']}MiB "
                f"total_fp={res['total_phys_footprint_mib']}MiB",
                flush=True,
            )
        else:
            invalid_runs[side].append(res)
            print(f"  INVALID {side}: {res['invalid_reason']}", flush=True)

    # Alternate starting side each round until both sides hit --runs or retry limit.
    while (
        len(valid_runs["gouri"]) < args.runs
        or len(valid_runs["tauri"]) < args.runs
    ):
        round_idx += 1
        order = round_order(round_idx)
        progressed = False
        for pos, side in enumerate(order, 1):
            if len(valid_runs[side]) >= args.runs:
                continue
            if len(invalid_runs[side]) >= args.max_retries:
                continue
            progressed = True
            measure_one(side, round_idx, pos)
        if not progressed:
            break

    enough = (
        len(valid_runs["gouri"]) >= args.runs
        and len(valid_runs["tauri"]) >= args.runs
    )

    report = {
        "timestamp_utc": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "host": {
            "os": platform.system(),
            "os_version": subprocess.check_output(["sw_vers", "-productVersion"], text=True).strip(),
            "os_build": subprocess.check_output(["sw_vers", "-buildVersion"], text=True).strip(),
            "arch": platform.machine(),
            "cpu": subprocess.check_output(["sysctl", "-n", "machdep.cpu.brand_string"], text=True).strip(),
            "cpu_cores": cores,
            "memory_bytes": int(subprocess.check_output(["sysctl", "-n", "hw.memsize"], text=True).strip()),
            "ci_runner": os.environ.get("RUNNER_NAME", "local"),
        },
        "protocol": {
            "requested_runs_per_side": args.runs,
            "max_retries_per_side": args.max_retries,
            "settle_seconds": args.settle_s,
            "timeout_seconds": args.timeout_s,
            "load_wait_seconds": args.load_wait_s,
            "ready_marker": ready_marker,
            "shared_env": {"BENCH_PRINT_READY": "1"},
            "termination": "SIGTERM (5s grace), then SIGKILL",
            "webkit_validity_rule": "exactly 1 WebContent, <=1 Networking, <=1 GPU, 0 other",
            "alternating_order": "round 1: gouri, tauri; round 2: tauri, gouri; ...",
        },
        "warmup": warmup,
        "status": "ok" if enough else "insufficient_valid_runs",
        "gouri": {
            "bin": os.path.basename(gouri_bin),
            "valid_count": len(valid_runs["gouri"]),
            "invalid_count": len(invalid_runs["gouri"]),
            **summarize_side(valid_runs["gouri"]),
            "runs": valid_runs["gouri"],
            "invalid_runs": invalid_runs["gouri"],
        },
        "tauri": {
            "bin": os.path.basename(tauri_bin),
            "valid_count": len(valid_runs["tauri"]),
            "invalid_count": len(invalid_runs["tauri"]),
            **summarize_side(valid_runs["tauri"]),
            "runs": valid_runs["tauri"],
            "invalid_runs": invalid_runs["tauri"],
        },
    }

    out = Path(args.out_json)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
    print(f"Saved {out}", flush=True)

    # Print summary table to stdout for CI logs.
    def fmt(s: dict | None, unit: str) -> str:
        if not s:
            return "n/a"
        return f"{s['median']} {unit} (min {s['min']}, max {s['max']}, n={s['count']})"

    print("\n| Metric | Gouri | Tauri |")
    print("| --- | --- | --- |")
    for key, label, unit in [
        ("startup_ms", "Start-up (ms)", "ms"),
        ("host_phys_footprint_mib", "Host footprint (MiB)", "MiB"),
        ("webkit_phys_footprint_mib", "WebKit footprint (MiB)", "MiB"),
        ("total_phys_footprint_mib", "Total footprint (MiB)", "MiB"),
        ("host_rss_mib", "Host RSS (MiB)", "MiB"),
        ("webkit_rss_mib", "WebKit RSS (MiB)", "MiB"),
        ("total_rss_mib", "Total RSS (MiB)", "MiB"),
    ]:
        print(f"| {label} | {fmt(report['gouri'][key], unit)} | {fmt(report['tauri'][key], unit)} |")
    print(
        f"\nInvalid runs: gouri={len(invalid_runs['gouri'])}, tauri={len(invalid_runs['tauri'])}"
    )

    if not enough:
        print(
            f"FAIL: insufficient valid runs (requested {args.runs}; "
            f"got gouri={len(valid_runs['gouri'])}, tauri={len(valid_runs['tauri'])})",
            file=sys.stderr,
        )
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
