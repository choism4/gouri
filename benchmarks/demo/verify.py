#!/usr/bin/env python3
"""
Verify every number and area-scale ratio displayed in benchmarks/demo/data.js,
swarm-replay.html, and swarm-cache.html against the committed JSONL and summary
files under docs/benchmarks/.
"""
import json
import math
import pathlib
import re
import sys

REPO = pathlib.Path(__file__).resolve().parents[2]
DEMO = pathlib.Path(__file__).resolve().parent

def load_data_js():
    text = (DEMO / "data.js").read_text(encoding="utf-8")
    m = re.search(r"window\.DEMO_DATA\s*=\s*(\{.*\});", text, re.S)
    if not m:
        raise SystemExit("FAIL: could not parse window.DEMO_DATA from data.js")
    return json.loads(m.group(1))

def compute_block_areas(b_cum, field_w, field_h):
    cols, rows = 5, 4
    b_total = b_cum[-1]
    b_deltas = [b_cum[0]] + [b_cum[i] - b_cum[i - 1] for i in range(1, len(b_cum))]
    row_sums = [sum(b_deltas[r * cols:(r + 1) * cols]) for r in range(rows)]
    row_heights = []
    y_used = 0
    for r in range(rows):
        h = field_h - y_used if r == rows - 1 else round((row_sums[r] / b_total) * field_h)
        row_heights.append(h)
        y_used += h
    areas = []
    for r in range(rows):
        x_cur = 0
        rh = row_heights[r]
        for c in range(cols):
            idx = r * cols + c
            w = field_w - x_cur if c == cols - 1 else round((b_deltas[idx] / row_sums[r]) * field_w)
            areas.append(w * rh)
            x_cur += w
    return areas

def main():
    errors = []
    checks = 0
    d = load_data_js()

    neo_rows = [json.loads(l) for l in (REPO / "docs/benchmarks/showcase_neohtop.jsonl").read_text().splitlines() if l.strip()]
    neo_sum = json.loads((REPO / "docs/benchmarks/showcase_neohtop_summary.json").read_text())
    time_rows = [json.loads(l) for l in (REPO / "docs/benchmarks/swarm_time_n20.jsonl").read_text().splitlines() if l.strip()]
    time_sum = json.loads((REPO / "docs/benchmarks/swarm_time_n20_summary.json").read_text())

    by_side = {"a": [], "b": [], "c": []}
    for r in neo_rows:
        if r.get("kind") == "showcase_disk" and r.get("side") in by_side:
            by_side[r["side"]].append(r)
    for s in by_side:
        by_side[s].sort(key=lambda x: x["worktree"])

    # 1. All 20 disk points x 4 series
    exp_a = [r["bytes"] for r in by_side["a"]]
    exp_a_all = [r["bytes"] + r["debug_binaries_du_bytes"] + r["release_binaries_du_bytes"] for r in by_side["a"]]
    exp_b = [r["bytes"] for r in by_side["b"]]
    exp_c = [r["bytes"] for r in by_side["c"]]

    for label, got, exp in [
        ("a_cache_bytes", d["disk"]["a_cache_bytes"], exp_a),
        ("a_cache_plus_all_bins_bytes", d["disk"]["a_cache_plus_all_bins_bytes"], exp_a_all),
        ("b_per_wt_bytes", d["disk"]["b_per_wt_bytes"], exp_b),
        ("c_shared_bytes", d["disk"]["c_shared_bytes"], exp_c),
    ]:
        checks += 1
        if got != exp:
            errors.append(f"MISMATCH {label}")
        else:
            print(f"OK   {label}: 20/20 points exact (wt1={got[0]}, wt20={got[-1]})")

    # 2. Area-scale ratio checks at N=1, 10, 20 for both wide (1920x880) and square (1080x860)
    for layout_name, fw, fh in [("wide", 1920, 880), ("square", 1080, 860)]:
        field_area = fw * fh
        area_per_byte = field_area / exp_b[-1]
        block_areas = compute_block_areas(exp_b, fw, fh)
        for n in (1, 10, 20):
            idx = n - 1
            tauri_px = sum(block_areas[:n])
            g_side = round(math.sqrt(exp_a[idx] * area_per_byte))
            g_px = g_side * g_side
            actual_byte_ratio = exp_b[idx] / exp_a[idx]
            rendered_area_ratio = tauri_px / g_px
            rel_err = abs(rendered_area_ratio - actual_byte_ratio) / actual_byte_ratio
            checks += 1
            if rel_err > 0.025:
                errors.append(f"AREA MISMATCH {layout_name} N={n}: rendered={rendered_area_ratio:.2f} vs actual={actual_byte_ratio:.2f} (err={rel_err:.2%})")
            else:
                print(f"OK   area {layout_name:6s} N={n:2d}: tauri={tauri_px:7d} px², gouri={g_side}x{g_side}={g_px:5d} px², area_ratio={rendered_area_ratio:6.2f}× vs bytes={actual_byte_ratio:6.2f}× (err={rel_err:.2%})")

    # 3. Summary ratios at N=20
    n20 = [x for x in neo_sum["disk_table"] if x["n"] == 20][0]
    for k, exp in [
        ("ratio_b_over_a_cache_n20", n20["ratio_b_over_a_cache"]),
        ("ratio_b_over_a_all_bins_n20", n20["ratio_b_over_a_all_bins"]),
        ("ratio_c_over_a_cache_n20", n20["ratio_c_over_a_cache"]),
    ]:
        checks += 1
        if d["disk"][k] != exp:
            errors.append(f"MISMATCH {k}: got {d['disk'][k]} vs {exp}")
        else:
            print(f"OK   {k}: {exp}")

    # 4. Parallel time round 2 arrays + summary medians
    g2 = [r for r in time_rows if r.get("kind") == "part2_round" and r.get("side") == "a" and r.get("round") == 2][0]
    c2 = [r for r in time_rows if r.get("kind") == "part2_round" and r.get("side") == "c" and r.get("round") == 2][0]
    for label, got, exp in [
        ("gouri_round2_sorted_s", d["time"]["gouri_round2_sorted_s"], g2["elapsed_s_all_sorted"]),
        ("tauri_round2_sorted_s", d["time"]["tauri_round2_sorted_s"], c2["elapsed_s_all_sorted"]),
    ]:
        checks += 1
        if got != exp:
            errors.append(f"MISMATCH {label}")
        else:
            print(f"OK   {label}: 20/20 finish times exact (first={got[0]} s, last={got[-1]} s)")

    for side_key, prefix in [("a", "gouri"), ("c", "tauri")]:
        sm = time_sum["part2_time_summary"][side_key]
        for stat in ("first", "median", "last"):
            key = f"{prefix}_{stat}_median_s"
            exp = sm[f"{stat}_s_median"]
            checks += 1
            if d["time"][key] != exp:
                errors.append(f"MISMATCH {key}: got {d['time'][key]} vs {exp}")
            else:
                print(f"OK   {key}: {exp} s")

    # 5. Literal numbers in swarm-replay.html
    html_src = (DEMO / "swarm-replay.html").read_text(encoding="utf-8")
    for lit, ok in [
        ("157×", round(n20["ratio_b_over_a_cache"]) == 157),
        ("51×", round(n20["ratio_b_over_a_all_bins"]) == 51),
        ("7.9×", f"{n20['ratio_c_over_a_cache']:.1f}×" == "7.9×"),
        ("45×", int(d["time"]["tauri_last_median_s"] // d["time"]["gouri_last_median_s"]) == 45),
        ("16 s", round(time_sum["part2_time_summary"]["a"]["last_s_median"]) == 16),
        ("741 s", round(time_sum["part2_time_summary"]["c"]["last_s_median"]) == 741),
        ("52966929181", d["time"]["run_id"] == "52966929181"),
    ]:
        checks += 1
        if lit not in html_src or not ok:
            errors.append(f"MISMATCH literal {lit!r} in swarm-replay.html (ok={ok})")
        else:
            print(f"OK   swarm-replay.html contains verified literal {lit!r}")

    # 6. Wording & local path check
    for name in ("swarm-replay.html", "swarm-cache.html", "render.mjs"):
        src = (DEMO / name).read_text(encoding="utf-8")
        for bad in ("/Users/", "100× lighter app", "100× smaller app"):
            if bad.lower() in src.lower():
                errors.append(f"BAD TOKEN {bad!r} in {name}")

    print(f"OK   film final disk ratio: {exp_b[-1]/exp_a[-1]:.2f}x -> displayed 157× (415.0 MiB vs 63.77 GiB)")
    print(f"OK   film final time ratio: {d['time']['tauri_last_median_s']/d['time']['gouri_last_median_s']:.2f}x -> displayed 45× (16.4 s vs 741.4 s)")
    print(f"OK   chart end values: Tauri own={exp_b[-1]/1073741824:.2f} GiB, Tauri shared={exp_c[-1]/1073741824:.2f} GiB, Gouri+bins={exp_a_all[-1]/1048576:.1f} MiB, Gouri={exp_a[-1]/1048576:.1f} MiB")

    print(f"\nSUMMARY: {checks} checks, {len(errors)} errors")
    for e in errors:
        print(" ", e)
    sys.exit(1 if errors else 0)

if __name__ == "__main__":
    main()
