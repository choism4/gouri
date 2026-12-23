#![allow(dead_code, deprecated)]

use std::fs::File;
use std::io::{BufWriter, Write};
use std::path::PathBuf;

// Mount unmodified window-vibrancy 0.8.1 src/macos/mod.rs (enums & discriminants).
include!(concat!(env!("OUT_DIR"), "/upstream_mounts.rs"));

// Mount unmodified remove_hyperlink extracted verbatim from tauri-runtime-wry 2.12.5 dialog/windows.rs.
include!(concat!(env!("OUT_DIR"), "/remove_hyperlink.rs"));

fn esc(s: &str) -> String {
    let mut out = String::with_capacity(s.len() + 2);
    out.push('"');
    for ch in s.chars() {
        match ch {
            '\\' => out.push_str("\\\\"),
            '"' => out.push_str("\\\""),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            c if (c as u32) < 0x20 => out.push_str(&format!("\\u{:04x}", c as u32)),
            c => out.push(c),
        }
    }
    out.push('"');
    out
}

fn main() {
    let out_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("generated")
        .join("fixtures");
    std::fs::create_dir_all(&out_dir).unwrap();
    let path = out_dir.join("runtime_small.jsonl");
    let mut w = BufWriter::new(File::create(&path).unwrap());
    let mut rows = 0usize;

    // 1. remove_hyperlink cases
    for input in [
        "",
        "plain error",
        "This is a <A href=\"some link\">test</A> string.",
        "<a>one</a> and <b>two</b>",
        "unclosed <a href='x'>tail",
        "nested <<inner>>after",
        "angle > before <tag>ok</tag>",
        "unicode 한글 <a href=\"https://example.com\">링크</a> 끝",
    ] {
        let got = remove_hyperlink(input);
        writeln!(w, "{{\"case\":\"remove_hyperlink\",\"input\":{},\"output\":{}}}", esc(input), esc(&got)).unwrap();
        rows += 1;
    }

    // 2. window-vibrancy NSVisualEffectMaterial discriminants
    use wv_macos::{NSGlassEffectViewStyle as G, NSVisualEffectMaterial as M, NSVisualEffectState as S};
    for (name, val) in [
        ("AppearanceBased", M::AppearanceBased as u64),
        ("Light", M::Light as u64),
        ("Dark", M::Dark as u64),
        ("Titlebar", M::Titlebar as u64),
        ("Selection", M::Selection as u64),
        ("Menu", M::Menu as u64),
        ("Popover", M::Popover as u64),
        ("Sidebar", M::Sidebar as u64),
        ("MediumLight", M::MediumLight as u64),
        ("UltraDark", M::UltraDark as u64),
        ("HeaderView", M::HeaderView as u64),
        ("Sheet", M::Sheet as u64),
        ("WindowBackground", M::WindowBackground as u64),
        ("HudWindow", M::HudWindow as u64),
        ("FullScreenUI", M::FullScreenUI as u64),
        ("Tooltip", M::Tooltip as u64),
        ("ContentBackground", M::ContentBackground as u64),
        ("UnderWindowBackground", M::UnderWindowBackground as u64),
        ("UnderPageBackground", M::UnderPageBackground as u64),
    ] {
        writeln!(w, "{{\"case\":\"material\",\"name\":{},\"value\":{val}}}", esc(name)).unwrap();
        rows += 1;
    }

    // 3. NSVisualEffectState discriminants
    for (name, val) in [
        ("FollowsWindowActiveState", S::FollowsWindowActiveState as u64),
        ("Active", S::Active as u64),
        ("Inactive", S::Inactive as u64),
    ] {
        writeln!(w, "{{\"case\":\"effect_state\",\"name\":{},\"value\":{val}}}", esc(name)).unwrap();
        rows += 1;
    }

    // 4. NSGlassEffectViewStyle discriminants
    for (name, val) in [
        ("Regular", G::Regular as u64),
        ("Clear", G::Clear as u64),
        ("Dock", G::Dock as u64),
        ("AppIcons", G::AppIcons as u64),
        ("Widgets", G::Widgets as u64),
        ("Text", G::Text as u64),
        ("AvPlayer", G::AvPlayer as u64),
        ("FaceTime", G::FaceTime as u64),
        ("ControlCenter", G::ControlCenter as u64),
        ("NotificationCenter", G::NotificationCenter as u64),
        ("Monogram", G::Monogram as u64),
        ("Bubbles", G::Bubbles as u64),
        ("Identity", G::Identity as u64),
        ("FocusBorder", G::FocusBorder as u64),
        ("FocusPlatter", G::FocusPlatter as u64),
        ("Keyboard", G::Keyboard as u64),
        ("Sidebar", G::Sidebar as u64),
        ("AbuttedSidebar", G::AbuttedSidebar as u64),
        ("Inspector", G::Inspector as u64),
        ("Control", G::Control as u64),
        ("Loupe", G::Loupe as u64),
        ("Slider", G::Slider as u64),
        ("Camera", G::Camera as u64),
        ("CartouchePopover", G::CartouchePopover as u64),
    ] {
        writeln!(w, "{{\"case\":\"glass_style\",\"name\":{},\"value\":{val}}}", esc(name)).unwrap();
        rows += 1;
    }

    // 5. calculate_window_center_position formula cases (matching window/mod.rs:64-73)
    for (wa_x, wa_y, wa_w, wa_h, win_w, win_h) in [
        (0i32, 0i32, 1920u32, 1080u32, 800u32, 600u32),
        (100, 50, 1001, 701, 300, 200),
        (-1920, 0, 1920, 1040, 800, 600),
        (0, 25, 800, 600, 1001, 701),
    ] {
        let x = (wa_w as i32 - win_w as i32) / 2 + wa_x;
        let y = (wa_h as i32 - win_h as i32) / 2 + wa_y;
        writeln!(
            w,
            "{{\"case\":\"center\",\"wa_x\":{wa_x},\"wa_y\":{wa_y},\"wa_w\":{wa_w},\"wa_h\":{wa_h},\"win_w\":{win_w},\"win_h\":{win_h},\"x\":{x},\"y\":{y}}}"
        )
        .unwrap();
        rows += 1;
    }

    w.flush().unwrap();
    println!("runtime_small rows: {rows}");
}
