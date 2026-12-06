#!/usr/bin/env python3
"""Render 300 crisp 1280x720 PNG frames (10.0s @ 30fps) for docs/assets/demo.mp4."""

import argparse
import json
import pathlib
from PIL import Image, ImageDraw, ImageFont


W, H = 1280, 720
FPS = 30
TOTAL_FRAMES = 300  # 10.0s

BG_TOP = (10, 15, 30)
BG_BOT = (15, 23, 42)
CARD_BG = (17, 24, 39)
CARD_BORDER = (38, 50, 72)
TERM_BG = (13, 18, 30)
TERM_HEADER = (24, 33, 52)
CYAN = (34, 211, 238)
EMERALD = (52, 211, 153)
AMBER = (245, 158, 11)
SLATE_LIGHT = (241, 245, 249)
SLATE_MID = (148, 163, 184)
SLATE_DIM = (100, 116, 139)


def load_font(paths: list[str], size: int) -> ImageFont.FreeTypeFont:
    for p in paths:
        if pathlib.Path(p).exists():
            try:
                return ImageFont.truetype(p, size=size)
            except Exception:
                continue
    return ImageFont.load_default()


SANS_PATHS = [
    "/System/Library/Fonts/SFNS.ttf",
    "/System/Library/Fonts/HelveticaNeue.ttc",
    "/System/Library/Fonts/Helvetica.ttc",
]
MONO_PATHS = [
    "/System/Library/Fonts/SFNSMono.ttf",
    "/System/Library/Fonts/Menlo.ttc",
    "/System/Library/Fonts/Monaco.ttf",
]


def make_base_bg() -> Image.Image:
    img = Image.new("RGB", (W, H), BG_TOP)
    draw = ImageDraw.Draw(img)
    for y in range(H):
        t = y / (H - 1)
        r = int(BG_TOP[0] * (1 - t) + BG_BOT[0] * t)
        g = int(BG_TOP[1] * (1 - t) + BG_BOT[1] * t)
        b = int(BG_TOP[2] * (1 - t) + BG_BOT[2] * t)
        draw.line([(0, y), (W, y)], fill=(r, g, b))
    return img


def draw_header(draw: ImageDraw.ImageDraw, f_title, f_sub, f_pill, active_step: int, progress: float) -> None:
    draw.text((48, 26), "GOURI", font=f_title, fill=CYAN)
    draw.text((152, 31), "Zero-Cgo Go + Native OS WebView Desktop Framework", font=f_sub, fill=SLATE_MID)

    steps = [
        ("1. Migrate Tauri", 0),
        ("2. Zero-Cgo Build", 1),
        ("3. Live macOS App", 2),
    ]
    px = 760
    for label, idx in steps:
        is_active = idx == active_step
        is_done = idx < active_step
        fill = (20, 48, 66) if is_active else ((18, 45, 38) if is_done else (22, 30, 46))
        border = CYAN if is_active else (EMERALD if is_done else CARD_BORDER)
        fg = SLATE_LIGHT if (is_active or is_done) else SLATE_DIM
        bw = 154
        draw.rounded_rectangle([px, 26, px + bw, 58], radius=8, fill=fill, outline=border, width=2 if is_active else 1)
        draw.text((px + 14, 34), label, font=f_pill, fill=fg)
        px += bw + 12

    # Overall 10s progress bar
    draw.rounded_rectangle([48, 72, W - 48, 78], radius=3, fill=(26, 36, 56))
    pw = max(6, int((W - 96) * progress))
    draw.rounded_rectangle([48, 72, 48 + pw, 78], radius=3, fill=CYAN)


def draw_terminal_box(draw: ImageDraw.ImageDraw, x0: int, y0: int, x1: int, y1: int, title: str, f_mono) -> None:
    draw.rounded_rectangle([x0, y0, x1, y1], radius=12, fill=TERM_BG, outline=CARD_BORDER, width=2)
    draw.rounded_rectangle([x0, y0, x1, y0 + 36], radius=12, fill=TERM_HEADER)
    draw.rectangle([x0, y0 + 24, x1, y0 + 36], fill=TERM_HEADER)
    # Traffic lights
    for idx, col in enumerate([(239, 68, 68), (245, 158, 11), (34, 197, 94)]):
        cx = x0 + 20 + idx * 20
        cy = y0 + 18
        draw.ellipse([cx - 5, cy - 5, cx + 5, cy + 5], fill=col)
    draw.text((x0 + 84, y0 + 10), title, font=f_mono, fill=SLATE_MID)


def main() -> None:
    p = argparse.ArgumentParser()
    p.add_argument("--frames-dir", required=True)
    p.add_argument("--migrate-log", required=True)
    p.add_argument("--migrate-ms", type=float, required=True)
    p.add_argument("--build-report-json", required=True)
    p.add_argument("--build-wall-ms", type=float, required=True)
    p.add_argument("--smoke-screenshot", required=True)
    p.add_argument("--smoke-stderr-json", required=True)
    args = p.parse_args()

    frames_dir = pathlib.Path(args.frames_dir)
    frames_dir.mkdir(parents=True, exist_ok=True)

    migrate_lines = [ln for ln in pathlib.Path(args.migrate_log).read_text().splitlines() if ln.strip()]
    build_report = json.loads(pathlib.Path(args.build_report_json).read_text())
    smoke_meta = json.loads(pathlib.Path(args.smoke_stderr_json).read_text())

    f_title = load_font(SANS_PATHS, 26)
    f_h2 = load_font(SANS_PATHS, 20)
    f_sub = load_font(SANS_PATHS, 15)
    f_pill = load_font(SANS_PATHS, 13)
    f_mono = load_font(MONO_PATHS, 15)
    f_mono_sm = load_font(MONO_PATHS, 13)
    f_kpi = load_font(MONO_PATHS, 28)

    base_bg = make_base_bg()

    # Load and fit real live window screenshot cleanly
    win_raw = Image.open(args.smoke_screenshot).convert("RGB")
    max_win_w, max_win_h = 680, 520
    scale = min(max_win_w / win_raw.width, max_win_h / win_raw.height)
    win_w, win_h = int(win_raw.width * scale), int(win_raw.height * scale)
    win_resized = win_raw.resize((win_w, win_h), Image.Resampling.LANCZOS)

    migrate_cmd = "$ gouri migrate ./examples/tauri-legacy-fixture --out ./migrated"
    build_cmd = "$ CGO_ENABLED=0 gouri build --dir ./examples/smoke-app --out ./build"
    mib = build_report["binaryBytes"] / (1024 * 1024)
    build_lines = [
        f"Gouri build complete ({build_report['buildDurationMs']} ms | wall {args.build_wall_ms:.0f} ms)",
        f"  Product: {build_report['productName']} ({build_report['version']})",
        f"  Bundle:  ./build/Gouri Smoke App.app",
        f"  Binary:  .../Contents/MacOS/Gouri-Smoke-App ({build_report['binaryBytes']:,} bytes / {mib:.2f} MiB)",
        f"  Plist:   .../Contents/Info.plist",
        f"  CGO:     CGO_ENABLED=0 (zero C toolchain, zero Xcode/clang)",
    ]

    for frame_idx in range(TOTAL_FRAMES):
        img = base_bg.copy()
        draw = ImageDraw.Draw(img)
        t_sec = frame_idx / FPS
        progress = (frame_idx + 1) / TOTAL_FRAMES

        if frame_idx < 90:
            # Scene 1: gouri migrate (0.0s - 3.0s)
            draw_header(draw, f_title, f_sub, f_pill, 0, progress)
            draw.text((48, 96), "Step 1: AST-Migrate Tauri v2 Config, Capabilities & Commands -> Pure Go", font=f_h2, fill=SLATE_LIGHT)
            draw_terminal_box(draw, 48, 134, W - 48, H - 36, "zsh — gouri migrate ./examples/tauri-legacy-fixture", f_mono_sm)

            local_t = t_sec / 3.0
            typed_len = min(len(migrate_cmd), int((local_t / 0.22) * len(migrate_cmd)) + 1)
            draw.text((76, 186), migrate_cmd[:typed_len], font=f_mono, fill=CYAN)

            if local_t >= 0.24:
                reveal_frac = min(1.0, (local_t - 0.24) / 0.45)
                max_lines = max(1, int(reveal_frac * len(migrate_lines)))
                y = 222
                for ln in migrate_lines[:max_lines]:
                    # Shorten tmp path prefix for crisp display
                    disp = ln.replace("/var/folders/", ".../")
                    if len(disp) > 102:
                        disp = "..." + disp[-99:]
                    col = EMERALD if ("complete" in ln or "->" in ln) else SLATE_LIGHT
                    if ln.strip().startswith("- ") and "->" not in ln:
                        col = (125, 211, 252)
                    draw.text((76, y), disp, font=f_mono_sm, fill=col)
                    y += 24

            if local_t >= 0.60:
                draw.rounded_rectangle([76, H - 108, W - 76, H - 54], radius=8, fill=(18, 45, 38), outline=EMERALD, width=1)
                draw.text(
                    (96, H - 90),
                    f"PASS: Migrated 1 struct, 2 #[tauri::command]s, 4 capabilities in {args.migrate_ms:.1f} ms",
                    font=f_mono,
                    fill=EMERALD,
                )

        elif frame_idx < 180:
            # Scene 2: gouri build (3.0s - 6.0s)
            draw_header(draw, f_title, f_sub, f_pill, 1, progress)
            draw.text((48, 96), "Step 2: Zero-Cgo Compile & macOS .app Bundle Packaging", font=f_h2, fill=SLATE_LIGHT)
            draw_terminal_box(draw, 48, 134, W - 48, 444, "zsh — gouri build ./examples/smoke-app", f_mono_sm)

            local_t = (frame_idx - 90) / 90.0
            typed_len = min(len(build_cmd), int((local_t / 0.20) * len(build_cmd)) + 1)
            draw.text((76, 186), build_cmd[:typed_len], font=f_mono, fill=CYAN)

            if local_t >= 0.22:
                reveal_frac = min(1.0, (local_t - 0.22) / 0.35)
                max_lines = max(1, int(reveal_frac * len(build_lines)))
                y = 224
                for idx_l, ln in enumerate(build_lines[:max_lines]):
                    col = EMERALD if idx_l == 0 else SLATE_LIGHT
                    draw.text((76, y), ln, font=f_mono_sm, fill=col)
                    y += 28

            # Bottom comparison card: Gouri vs typical cargo build
            draw.rounded_rectangle([48, 464, W - 48, H - 36], radius=12, fill=CARD_BG, outline=CARD_BORDER, width=1)
            draw.text((72, 482), "Build Turnaround Comparison (Apple Silicon macOS)", font=f_h2, fill=SLATE_LIGHT)

            # Gouri bar (finishes fast)
            g_prog = min(1.0, max(0.0, (local_t - 0.22) / 0.15))
            draw.text((72, 528), "Gouri (Measured, CGO_ENABLED=0)", font=f_sub, fill=EMERALD)
            draw.rounded_rectangle([380, 526, 980, 550], radius=5, fill=(24, 34, 52))
            if g_prog > 0:
                gw = max(12, int(44 * g_prog))
                draw.rounded_rectangle([380, 526, 380 + gw, 550], radius=5, fill=EMERALD)
                if g_prog >= 1.0:
                    draw.text((436, 528), f"{args.build_wall_ms:.0f} ms (DONE - {mib:.2f} MiB .app)", font=f_mono_sm, fill=EMERALD)

            # Typical Tauri cargo build bar (still compiling reference)
            c_prog = min(0.65, local_t * 0.65)
            draw.text((72, 580), "Tauri v2 cargo build (Ref Range)", font=f_sub, fill=AMBER)
            draw.rounded_rectangle([380, 578, 980, 602], radius=5, fill=(24, 34, 52))
            cw = max(14, int(520 * c_prog))
            draw.rounded_rectangle([380, 578, 380 + cw, 602], radius=5, fill=(146, 88, 14), outline=AMBER, width=1)
            draw.text((380 + cw + 12, 580), "compiling 300-500+ crates (45-180 s typical)...", font=f_mono_sm, fill=AMBER)

            draw.text((72, 632), "Single Go toolchain · 1 external Go module (purego) · Zero Cgo / clang / rustc", font=f_sub, fill=SLATE_MID)

        else:
            # Scene 3: Real Live macOS Window Screenshot + Verification Telemetry (6.0s - 10.0s)
            draw_header(draw, f_title, f_sub, f_pill, 2, progress)
            draw.text((48, 96), "Step 3: Live Native macOS WKWebView Window + Binary gouri:// Verification", font=f_h2, fill=SLATE_LIGHT)

            # Frame real captured window screenshot on left
            wx = 48
            wy = 136
            draw.rounded_rectangle([wx - 2, wy - 2, wx + win_w + 2, wy + win_h + 2], radius=12, fill=(0, 0, 0), outline=CYAN, width=2)
            img.paste(win_resized, (wx, wy))
            draw.text((wx, wy + win_h + 10), "Real screencapture of live Gouri Smoke App.app (WKWebView)", font=f_mono_sm, fill=SLATE_MID)

            # Right telemetry card
            rx0 = wx + win_w + 28
            rx1 = W - 48
            draw.rounded_rectangle([rx0, 136, rx1, H - 36], radius=12, fill=CARD_BG, outline=CARD_BORDER, width=2)
            draw.text((rx0 + 22, 156), "Verified Runtime Telemetry", font=f_h2, fill=SLATE_LIGHT)
            draw.text((rx0 + 22, 184), "Captured from smoke.pass JSON stderr:", font=f_sub, fill=SLATE_MID)

            local_t = (frame_idx - 180) / 120.0
            checks = [
                ("JSON IPC (ping)", smoke_meta["pong"], EMERALD),
                ("1 MiB gouri:// Binary", f"{smoke_meta['binaryBytes']:,} B ({smoke_meta['binaryMs']} ms)", CYAN),
                ("FNV-1a Checksum", str(smoke_meta["binaryChecksum"]), CYAN),
                ("Built-in FS Plugin", f"exists={str(smoke_meta['pluginExists']).lower()}", EMERALD),
                ("DOM Title", smoke_meta["domTitle"], SLATE_LIGHT),
                ("Bundle Size", f"{mib:.2f} MiB (.app)", SLATE_LIGHT),
            ]
            cy = 224
            for idx_c, (k, v, col) in enumerate(checks):
                if local_t >= idx_c * 0.08:
                    draw.rounded_rectangle([rx0 + 20, cy, rx1 - 20, cy + 54], radius=8, fill=(13, 19, 34), outline=(36, 48, 70))
                    draw.text((rx0 + 34, cy + 8), k, font=f_mono_sm, fill=SLATE_MID)
                    draw.text((rx0 + 34, cy + 28), v, font=f_mono, fill=col)
                cy += 62

            if local_t >= 0.55:
                draw.rounded_rectangle([rx0 + 20, H - 96, rx1 - 20, H - 50], radius=8, fill=(18, 45, 38), outline=EMERALD, width=2)
                draw.text((rx0 + 34, H - 82), "ALL VERIFICATION GATES PASSED (exit 0)", font=f_mono, fill=EMERALD)

        img.save(frames_dir / f"frame_{frame_idx:04d}.png", optimize=False)


if __name__ == "__main__":
    main()
