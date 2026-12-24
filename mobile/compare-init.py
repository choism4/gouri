#!/usr/bin/env python3
"""Compare file names, permissions, and exact normalized contents of tauri init vs gouri init.

Exits non-zero when:
- either init directory is missing or empty,
- any file is missing from Gouri (only in Tauri),
- any unexpected extra file appears only in Gouri,
- any listed expected extra file no longer occurs,
- any shared file has a different permission mode or binary diff,
- any text line differs unless explicitly listed by (path, line, reason),
- any listed expected line diff or normalize rule no longer occurs.
"""
from __future__ import annotations

import argparse
from dataclasses import dataclass
import difflib
import pathlib
import stat
import sys


SKIP_DIRS = {".gradle", "build", "DerivedData"}


@dataclass(frozen=True)
class NormalizeRule:
    """One-way replacement applied only to Gouri's text on the named file and line."""

    path: str
    line: int  # 1-indexed line number in Gouri's file
    old: str
    new: str
    reason: str


@dataclass(frozen=True)
class ExpectedDiff:
    """Exact line difference allowed between normalized Tauri and Gouri files."""

    path: str
    line: int  # 1-indexed line number on the side named by `side`
    side: str  # "tauri" or "gouri"
    reason: str


# Extra files allowed only in Gouri ({path: reason}). Every entry must exist.
EXPECTED_EXTRA_FILES: dict[str, dict[str, str]] = {
    "android": {},
    "ios": {},
}

# One-way Gouri -> Tauri name normalizations, restricted to exact (path, line, old, new, reason).
# Every listed rule must fire on Gouri's file; Tauri's file is never mutated.
NORMALIZE_RULES: dict[str, list[NormalizeRule]] = {
    "android": [
        NormalizeRule(
            path="buildSrc/src/main/java/org/example/baseline/kotlin/RustPlugin.kt",
            line=57,
            old="Go native library",
            new="dynamic library",
            reason="universal task description names the Go native library",
        ),
        NormalizeRule(
            path="buildSrc/src/main/java/org/example/baseline/kotlin/RustPlugin.kt",
            line=71,
            old="Go native library",
            new="dynamic library",
            reason="per-target task description names the Go native library",
        ),
        NormalizeRule(
            path="buildSrc/src/main/java/org/example/baseline/kotlin/BuildTask.kt",
            line=28,
            old="runGoBuild",
            new="runTauriCli",
            reason="assemble() calls runGoBuild instead of runTauriCli",
        ),
        NormalizeRule(
            path="buildSrc/src/main/java/org/example/baseline/kotlin/BuildTask.kt",
            line=40,
            old="runGoBuild",
            new="runTauriCli",
            reason="Windows fallback calls runGoBuild instead of runTauriCli",
        ),
        NormalizeRule(
            path="buildSrc/src/main/java/org/example/baseline/kotlin/BuildTask.kt",
            line=53,
            old="runGoBuild",
            new="runTauriCli",
            reason="method definition is named runGoBuild instead of runTauriCli",
        ),
        NormalizeRule(
            path="buildSrc/src/main/java/org/example/baseline/kotlin/BuildTask.kt",
            line=26,
            old='val executable = "gouri"',
            new='val executable = """node"""',
            reason="BuildTask invokes the gouri CLI instead of node",
        ),
        NormalizeRule(
            path="buildSrc/src/main/java/org/example/baseline/kotlin/BuildTask.kt",
            line=62,
            old='listOf("android", "android-studio-script")',
            new='listOf("tauri", "android", "android-studio-script")',
            reason="gouri CLI subcommand omits the leading tauri argument",
        ),
    ],
    "ios": [
        NormalizeRule(
            path="Sources/baseline/main.mm",
            line=1,
            old='#include "libapp.h"',
            new='#include "bindings/bindings.h"',
            reason="Go c-archive entry includes libapp.h instead of bindings/bindings.h",
        ),
        NormalizeRule(
            path="Sources/baseline/main.mm",
            line=4,
            old="\tstart_app();",
            new="\tffi::start_app();",
            reason="Go c-archive entry calls C start_app() instead of ffi::start_app()",
        ),
    ],
}

# Exact (path, line, side, reason) list for remaining differences after normalize().
# Any unlisted difference fails, and any entry that no longer occurs fails.
EXPECTED_DIFFS: dict[str, list[ExpectedDiff]] = {
    "android": [],
    "ios": [],
}


def walk(root: pathlib.Path) -> dict[str, tuple[pathlib.Path, int]]:
    out: dict[str, tuple[pathlib.Path, int]] = {}
    if not root.exists():
        return out
    for p in sorted(root.rglob("*")):
        if not p.is_file():
            continue
        rel_parts = p.relative_to(root).parts
        if any(part in SKIP_DIRS for part in rel_parts) or p.name == ".DS_Store":
            continue
        rel = str(p.relative_to(root))
        out[rel] = (p, stat.S_IMODE(p.stat().st_mode))
    return out


def normalize(
    text: str,
    rel_path: str,
    rules: list[NormalizeRule],
) -> tuple[str, list[NormalizeRule], list[str]]:
    """Apply only the listed one-way rules for rel_path (never mutating Tauri)."""
    matching = [r for r in rules if r.path == rel_path]
    if not matching:
        return text, [], []
    lines = text.splitlines(keepends=True)
    fired: list[NormalizeRule] = []
    stale: list[str] = []
    for r in matching:
        idx = r.line - 1
        if 0 <= idx < len(lines) and r.old in lines[idx]:
            lines[idx] = lines[idx].replace(r.old, r.new, 1)
            fired.append(r)
        else:
            stale.append(
                f"STALE NORMALIZE RULE {r.path}:{r.line} ({r.old!r} -> {r.new!r}; {r.reason})"
            )
    return "".join(lines), fired, stale


def check_line_diffs(
    rel_path: str,
    norm_ref: str,
    norm_got: str,
    expected_for_path: list[ExpectedDiff],
) -> tuple[set[ExpectedDiff], list[str]]:
    """Return matched ExpectedDiff entries and any unexpected diff messages."""
    ref_lines = norm_ref.splitlines()
    got_lines = norm_got.splitlines()
    allowed_map: dict[tuple[str, int], ExpectedDiff] = {
        (e.side, e.line): e for e in expected_for_path
    }
    used: set[ExpectedDiff] = set()
    unexpected: list[str] = []
    matcher = difflib.SequenceMatcher(a=ref_lines, b=got_lines, autojunk=False)
    for tag, i1, i2, j1, j2 in matcher.get_opcodes():
        if tag == "equal":
            continue
        for i in range(i1, i2):
            line_no = i + 1
            entry = allowed_map.get(("tauri", line_no))
            if entry is not None:
                used.add(entry)
            else:
                unexpected.append(
                    f"UNEXPECTED DIFF {rel_path}: tauri:{line_no}: -{ref_lines[i]}"
                )
        for j in range(j1, j2):
            line_no = j + 1
            entry = allowed_map.get(("gouri", line_no))
            if entry is not None:
                used.add(entry)
            else:
                unexpected.append(
                    f"UNEXPECTED DIFF {rel_path}: gouri:{line_no}: +{got_lines[j]}"
                )
    return used, unexpected


def compare_trees(
    ref: pathlib.Path,
    got: pathlib.Path,
    platform: str,
    *,
    extra_files: dict[str, str] | None = None,
    normalize_rules: list[NormalizeRule] | None = None,
    expected_diffs: list[ExpectedDiff] | None = None,
) -> tuple[str, int]:
    rf = walk(ref)
    gf = walk(got)
    allowed_extras = EXPECTED_EXTRA_FILES.get(platform, {}) if extra_files is None else extra_files
    rules = NORMALIZE_RULES.get(platform, []) if normalize_rules is None else normalize_rules
    allow_diffs = EXPECTED_DIFFS.get(platform, []) if expected_diffs is None else expected_diffs

    lines: list[str] = []
    failed = False
    lines.append(f"Platform: {platform}")
    lines.append(f"Tauri files: {len(rf)}, Gouri files: {len(gf)}")

    if not rf:
        lines.append("\nUNEXPECTED: reference init directory is empty or missing")
        return "\n".join(lines) + "\n", 1
    if not gf:
        lines.append("\nUNEXPECTED: gouri init directory is empty or missing")
        return "\n".join(lines) + "\n", 1

    only_ref = sorted(set(rf) - set(gf))
    only_got = sorted(set(gf) - set(rf))
    lines.append(f"\nOnly in Tauri ({len(only_ref)}):")
    for k in only_ref:
        lines.append(f"  - UNEXPECTED {k} (mode={oct(rf[k][1])})")
        failed = True

    lines.append(f"\nOnly in Gouri ({len(only_got)}):")
    seen_extras: set[str] = set()
    for k in only_got:
        if k in allowed_extras:
            seen_extras.add(k)
            lines.append(f"  + EXPECTED {k} (mode={oct(gf[k][1])}; {allowed_extras[k]})")
        else:
            lines.append(f"  + UNEXPECTED {k} (mode={oct(gf[k][1])})")
            failed = True
    for k, reason in sorted(allowed_extras.items()):
        if k not in seen_extras:
            lines.append(f"  ! STALE EXTRA FILE {k} ({reason})")
            failed = True

    perm_diffs = []
    for k in sorted(set(rf) & set(gf)):
        if rf[k][1] != gf[k][1]:
            perm_diffs.append(f"  UNEXPECTED MODE {k}: tauri={oct(rf[k][1])} gouri={oct(gf[k][1])}")
            failed = True
    lines.append(f"\nPermission differences ({len(perm_diffs)}):")
    lines.extend(perm_diffs)

    shared = sorted(set(rf) & set(gf))
    rules_by_path: dict[str, list[NormalizeRule]] = {}
    for r in rules:
        rules_by_path.setdefault(r.path, []).append(r)
    diffs_by_path: dict[str, list[ExpectedDiff]] = {}
    for e in allow_diffs:
        diffs_by_path.setdefault(e.path, []).append(e)

    raw_same = 0
    norm_same = 0
    unexpected_diffs = 0
    stale_entries: list[str] = []
    diffs: list[str] = []
    used_rules: set[NormalizeRule] = set()
    used_diffs: set[ExpectedDiff] = set()

    for k in shared:
        rb = rf[k][0].read_bytes()
        gb = gf[k][0].read_bytes()
        if rb == gb:
            raw_same += 1
            norm_same += 1
            continue
        try:
            rt = rb.decode("utf-8")
            gt = gb.decode("utf-8")
        except UnicodeDecodeError:
            diffs.append(f"\nUNEXPECTED BINARY DIFF {k}: tauri={len(rb)}B gouri={len(gb)}B")
            unexpected_diffs += 1
            failed = True
            continue

        # One-way: only Gouri's text is normalized by the listed rules for k.
        ngt, fired, stale_norm = normalize(gt, k, rules_by_path.get(k, []))
        used_rules.update(fired)
        if stale_norm:
            stale_entries.extend(stale_norm)
            failed = True

        if rt == ngt:
            norm_same += 1
            diffs.append(f"\nEXPECTED NAME DIFF ONLY: {k}")
            continue

        matched, unexpected = check_line_diffs(k, rt, ngt, diffs_by_path.get(k, []))
        used_diffs.update(matched)
        if unexpected:
            unexpected_diffs += len(unexpected)
            failed = True
            diffs.append(f"\nUNEXPECTED DIFF {k}:")
            diffs.extend("  " + u for u in unexpected)
        else:
            diffs.append(f"\nEXPECTED DIFF {k}:")
        diffs.extend(
            d.rstrip("\n")
            for d in difflib.unified_diff(
                rt.splitlines(keepends=True),
                ngt.splitlines(keepends=True),
                fromfile=f"tauri/{k}",
                tofile=f"gouri/{k}",
                n=2,
            )
        )

    for r in rules:
        if r not in used_rules:
            msg = f"STALE NORMALIZE RULE {r.path}:{r.line} ({r.old!r} -> {r.new!r}; {r.reason})"
            if msg not in stale_entries:
                stale_entries.append(msg)
            failed = True
    for e in allow_diffs:
        if e not in used_diffs:
            stale_entries.append(f"STALE EXPECTED DIFF {e.path}:{e.side}:{e.line} ({e.reason})")
            failed = True

    lines.append(f"\nByte-identical shared files: {raw_same}/{len(shared)}")
    lines.append(f"Normalized-identical shared files: {norm_same}/{len(shared)}")
    lines.append(f"Unexpected content diffs: {unexpected_diffs}")
    lines.append(f"Stale list entries: {len(stale_entries)}")
    if stale_entries:
        lines.append("\nStale entries:")
        lines.extend("  ! " + s for s in stale_entries)
    lines.append("\nContent differences:")
    lines.extend(diffs)
    return "\n".join(lines) + "\n", (1 if failed else 0)


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("platform", choices=["android", "ios"])
    ap.add_argument("tauri_dir", type=pathlib.Path)
    ap.add_argument("gouri_dir", type=pathlib.Path)
    ap.add_argument("--out", type=pathlib.Path, default=None)
    args = ap.parse_args()
    report, code = compare_trees(args.tauri_dir, args.gouri_dir, args.platform)
    if args.out:
        args.out.parent.mkdir(parents=True, exist_ok=True)
        args.out.write_text(report, encoding="utf-8")
    sys.stdout.write(report)
    return code


if __name__ == "__main__":
    raise SystemExit(main())
