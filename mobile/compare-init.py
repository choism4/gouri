#!/usr/bin/env python3
"""Compare file names, permissions, and normalized contents of tauri init vs gouri init.

Exits non-zero when any file is missing from Gouri, any shared file has a
different permission mode, any binary file differs, or any text diff is not
covered by normalize() or EXPECTED_DIFFS.
"""
import argparse
import difflib
import pathlib
import stat
import sys


SKIP_DIRS = {".gradle", "build", "DerivedData"}

EXPECTED_DIFFS: dict[str, dict[str, str]] = {
    "android": {
        "buildSrc/src/main/java/org/example/baseline/kotlin/BuildTask.kt": (
            "Go ABI build hook passes GOURI_ANDROID_TARGET/GOURI_ANDROID_ABI/"
            "GOURI_ANDROID_RELEASE env vars and omits trailing semicolons"
        ),
        "buildSrc/src/main/java/org/example/baseline/kotlin/RustPlugin.kt": (
            "Go targets default to arm64-v8a/x86_64 instead of 4 Rust ABIs"
        ),
    },
    "ios": {
        "Sources/baseline/main.mm": "Go C-archive entry header and start_app() call",
        "project.yml": "Go C-archive Xcode build phase and xcfilelist inputs",
    },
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


def normalize(text: str, platform: str) -> str:
    """Replace only names that must differ between tauri/Rust and gouri/Go."""
    if platform == "android":
        text = text.replace("runGoBuild", "runTauriCli")
        text = text.replace('val executable = """gouri"""', 'val executable = """node"""')
        text = text.replace('val executable = "gouri"', 'val executable = """node"""')
        text = text.replace(
            'listOf("android", "android-studio-script")',
            'listOf("tauri", "android", "android-studio-script")',
        )
        text = text.replace("Go native library", "dynamic library")
    elif platform == "ios":
        text = text.replace('#include "libapp.h"', '#include "bindings/bindings.h"')
        text = text.replace("\tstart_app();", "\tffi::start_app();")
        text = text.replace("Build Go Code", "Build Rust Code")
    return text


def compare_trees(ref: pathlib.Path, got: pathlib.Path, platform: str) -> tuple[str, int]:
    rf = walk(ref)
    gf = walk(got)
    expected = EXPECTED_DIFFS.get(platform, {})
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
    for k in only_got:
        lines.append(f"  + {k} (mode={oct(gf[k][1])})")

    perm_diffs = []
    for k in sorted(set(rf) & set(gf)):
        if rf[k][1] != gf[k][1]:
            perm_diffs.append(f"  UNEXPECTED MODE {k}: tauri={oct(rf[k][1])} gouri={oct(gf[k][1])}")
            failed = True
    lines.append(f"\nPermission differences ({len(perm_diffs)}):")
    lines.extend(perm_diffs)

    raw_same = 0
    norm_same = 0
    unexpected_diffs = 0
    diffs: list[str] = []
    for k in sorted(set(rf) & set(gf)):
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
        nrt = normalize(rt, platform)
        ngt = normalize(gt, platform)
        if nrt == ngt:
            norm_same += 1
            diffs.append(f"\nEXPECTED NAME DIFF ONLY: {k}")
            continue
        reason = expected.get(k)
        if reason is not None:
            diffs.append(f"\nEXPECTED DIFF {k} ({reason}):")
        else:
            diffs.append(f"\nUNEXPECTED DIFF {k}:")
            unexpected_diffs += 1
            failed = True
        diffs.extend(
            d.rstrip("\n")
            for d in difflib.unified_diff(
                nrt.splitlines(keepends=True),
                ngt.splitlines(keepends=True),
                fromfile=f"tauri/{k}",
                tofile=f"gouri/{k}",
                n=2,
            )
        )

    shared = len(set(rf) & set(gf))
    lines.append(f"\nByte-identical shared files: {raw_same}/{shared}")
    lines.append(f"Normalized-identical shared files: {norm_same}/{shared}")
    lines.append(f"Unexpected content diffs: {unexpected_diffs}")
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
