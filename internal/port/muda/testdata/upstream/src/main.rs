// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//! Records the behaviour of the published, unmodified muda 0.20.0 (with the keyboard-types 0.8.3
//! named in Cargo.lock) for the Go tests one directory up.
//!
//! ```text
//! cargo run --locked -- record > ../upstream_macos.json
//! cargo run --locked -- tables > ../../unicode_tables.go
//! ```
//!
//! `record` was run on macOS. It creates menu items but no menu and no submenu, because those
//! create an NSMenu and ask for the shared application.

use muda::accelerator::{Accelerator, AcceleratorParseError, Key, KeyAccelerator};
use muda::{
    BadIcon, CheckMenuItem, Icon, IconMenuItem, IsMenuItem, MenuChangeEvent, MenuEvent, MenuItem,
    MenuItemKindSnapshot, NativeIcon, PredefinedMenuItem, SnapshotIcon, TextStyle,
};
use serde_json::{json, Value};

fn parse_error(e: AcceleratorParseError) -> Value {
    let text = e.to_string();
    let (kind, arg) = match e {
        AcceleratorParseError::UnsupportedKey(s) => ("UnsupportedKey", s),
        AcceleratorParseError::EmptyToken(s) => ("EmptyToken", s),
        AcceleratorParseError::InvalidFormat(s) => ("InvalidFormat", s),
    };
    json!({ "kind": kind, "arg": arg, "text": text })
}

fn accelerators() -> Value {
    let inputs: Vec<String> =
        serde_json::from_str(include_str!("../../accelerator_inputs.json")).unwrap();
    let mut out = Vec::new();
    for input in inputs {
        let physical = match input.parse::<Accelerator>() {
            Ok(a) => json!({ "mods": a.modifiers().bits(), "key": a.key().to_string(), "id": a.id() }),
            Err(e) => json!({ "error": parse_error(e) }),
        };
        let logical = match input.parse::<KeyAccelerator>() {
            Ok(a) => {
                let kind = match a.key() {
                    Key::Character(_) => "Character",
                    Key::Named(_) => "Named",
                };
                json!({ "mods": a.modifiers().bits(), "kind": kind, "key": a.key().to_string(), "id": a.id() })
            }
            Err(e) => json!({ "error": parse_error(e) }),
        };
        out.push(json!({ "input": input, "physical": physical, "logical": logical }));
    }
    json!(out)
}

fn bad_icons() -> Value {
    let mut out = Vec::new();
    for (len, w, h) in [(0, 0, 0), (3, 0, 0), (3, 1, 1), (4, 1, 1), (8, 2, 2), (4, 0, 1), (16, 1, 1)] {
        let error = Icon::from_rgba(vec![0; len], w, h).err().map(|e| e.to_string());
        out.push(json!({ "len": len, "width": w, "height": h, "error": error }));
    }
    json!(out)
}

fn os_errors() -> Value {
    let mut out = Vec::new();
    for code in [1, 2, 12, 13, 17, 22, 28, 35, 9999] {
        let io = std::io::Error::from_raw_os_error(code);
        let kind = format!("{:?}", io.kind());
        let display = io.to_string();
        let message = display.strip_suffix(&format!(" (os error {code})")).unwrap().to_string();
        let text = BadIcon::OsError(io).to_string();
        out.push(json!({ "code": code, "kind": kind, "message": message, "display": display, "text": text }));
    }
    json!(out)
}

fn changed() -> bool {
    MenuChangeEvent::receiver().try_recv().is_ok()
}

/// Which operations send a change event. The channel holds one, so each is looked at alone.
fn changes() -> Value {
    let mut out = Vec::new();
    let mut step = |name: &str, f: &mut dyn FnMut()| {
        let _ = changed();
        f();
        out.push(json!({ "step": name, "changed": changed() }));
    };
    let icon = Icon::from_rgba(vec![1, 2, 3, 4], 1, 1).unwrap();

    let mut item = None;
    step("normal new", &mut || item = Some(MenuItem::with_id("n", "a", true, None)));
    let item = item.unwrap();
    step("normal clone", &mut || drop(item.clone()));
    step("normal set_text", &mut || item.set_text("b"));
    step("normal set_styled_text", &mut || item.set_styled_text([("c", TextStyle::Default)]));
    step("normal set_enabled", &mut || item.set_enabled(false));
    step("normal set_accelerator", &mut || item.set_accelerator(None).unwrap());
    step("normal read", &mut || { item.text(); item.is_enabled(); });
    let mut item = Some(item);
    step("normal drop", &mut || drop(item.take()));

    let mut check = Some(CheckMenuItem::with_id("c", "a", true, false, None));
    step("check set_checked", &mut || check.as_ref().unwrap().set_checked(true));
    let MenuItemKindSnapshot::Check(snapshot) = check.as_ref().unwrap().kind().snapshot() else { unreachable!() };
    step("check activate", &mut || (snapshot.activate)());
    step("check drop", &mut || drop(check.take()));
    let after = snapshot.is_checked();
    step("check activate after drop", &mut || (snapshot.activate)());
    let toggled = snapshot.is_checked();

    let mut with_icon = Some(IconMenuItem::with_id("i", "a", true, Some(icon.clone()), None));
    step("icon set_icon", &mut || with_icon.as_ref().unwrap().set_icon(Some(icon.clone())));
    step("icon set_native_icon", &mut || with_icon.as_ref().unwrap().set_native_icon(Some(NativeIcon::Add)));
    step("icon set_icon again", &mut || with_icon.as_ref().unwrap().set_icon(Some(icon.clone())));
    let MenuItemKindSnapshot::Icon(snapshot) = with_icon.as_ref().unwrap().kind().snapshot() else { unreachable!() };
    step("icon drop", &mut || drop(with_icon.take()));
    let kept = matches!(snapshot.icon(), Some(SnapshotIcon::Rgba { rgba, width: 1, height: 1 }) if rgba == [1, 2, 3, 4]);

    let mut copy = Some(PredefinedMenuItem::copy(Some("Copy")));
    step("predefined set_text", &mut || copy.as_ref().unwrap().set_text("x"));
    step("predefined drop", &mut || drop(copy.take()));

    json!({
        "steps": out,
        "checked_after_drop": after,
        "checked_after_activate": toggled,
        "icon_after_drop": kept,
        "text_after_drop": snapshot.text(),
    })
}

/// Sends without a reader. Activating a snapshot is the public way to send.
fn events() -> Value {
    while MenuEvent::receiver().try_recv().is_ok() {}
    for n in 0..1000 {
        let item = MenuItem::with_id(n, "", true, None);
        let MenuItemKindSnapshot::MenuItem(snapshot) = item.kind().snapshot() else { unreachable!() };
        (snapshot.activate)();
    }
    let ids: Vec<String> = MenuEvent::receiver().try_iter().map(|e| e.id.0).collect();
    let ordered = ids.iter().enumerate().all(|(n, id)| *id == n.to_string());
    json!({ "sent": 1000, "received": ids.len(), "ordered": ordered })
}

/// The default labels and whether the items are enabled. macOS has no name for this program, so About,
/// Hide and Quit stand alone.
fn predefined() -> Value {
    let row = |name: &str, item: PredefinedMenuItem| {
        let MenuItemKindSnapshot::Predefined(snapshot) = item.kind().snapshot() else { unreachable!() };
        json!({ "name": name, "text": snapshot.text(), "enabled": snapshot.is_enabled(), "separator": snapshot.is_separator() })
    };
    macro_rules! rows {
        ($($name:ident),*) => { vec![$(row(stringify!($name), PredefinedMenuItem::$name(None))),*] };
    }
    let mut out = vec![
        row("separator", PredefinedMenuItem::separator()),
        row("section_header", PredefinedMenuItem::section_header("Header")),
    ];
    out.extend(rows!(copy, cut, paste, paste_and_match_style, delete, select_all, undo, redo, minimize,
        maximize, actual_size, zoom_in, zoom_out, fullscreen, hide, hide_others, show_all, close_window, quit));
    out.push(row("about", PredefinedMenuItem::about(None, None)));
    out.extend(rows!(services, bring_all_to_front, start_speaking, stop_speaking, start_dictation,
        emoji_and_symbols));
    json!(out)
}

fn first_ids() -> Value {
    let ids: Vec<String> = (0..3).map(|_| MenuItem::new("", true, None).id().0.clone()).collect();
    json!(ids)
}

/// Go source with what the standard library of Go does not offer: which characters `{:?}` of a str
/// escapes as `\u{…}`, and the characters whose uppercase has more than one character.
fn tables() {
    println!("// Code generated by testdata/upstream ({}); DO NOT EDIT.", env!("RUSTC_VERSION"));
    println!("// Copyright The Rust Project Developers");
    println!("// SPDX-License-Identifier: Apache-2.0\n// SPDX-License-Identifier: MIT");
    println!("//\n// Not in muda: Unicode data of the Rust standard library, which src/accelerator/mod.rs relies on.");
    println!("\npackage muda\n");
    println!("// rustUpperMulti maps the characters whose char::to_uppercase is longer than one character.");
    println!("var rustUpperMulti = map[rune]string{{");
    for c in '\0'..=char::MAX {
        if c.to_uppercase().count() > 1 {
            let up: String = c.to_uppercase().map(|u| format!("\\U{:08x}", u as u32)).collect();
            println!("\t0x{:04x}: \"{}\",", c as u32, up);
        }
    }
    println!("}}\n");
    println!("// rustUpperRanges lists the other characters char::to_uppercase changes: every stride-th from");
    println!("// first to last becomes itself plus delta.");
    println!("var rustUpperRanges = []struct{{ first, last, stride, delta rune }}{{");
    let mut run: Option<(u32, u32, u32, i64)> = None;
    let print = |r: (u32, u32, u32, i64)| println!("\t{{0x{:04x}, 0x{:04x}, {}, {}}},", r.0, r.1, r.2.max(1), r.3);
    for (c, up) in single_uppercase() {
        let delta = up as i64 - c as i64;
        run = match run {
            Some((first, last, stride, d))
                if d == delta && (stride == c - last || (stride == 0 && c - last <= 2)) =>
            {
                Some((first, c, c - last, d))
            }
            other => {
                other.map(print);
                Some((c, c, 0, delta))
            }
        };
    }
    run.map(print);
    println!("}}\n");
    println!("// rustDebugEscaped lists the ranges (first, last) that {{:?}} of a str writes as \\u{{…}}.");
    println!("var rustDebugEscaped = [][2]rune{{");
    let mut start: Option<(u32, u32)> = None;
    for c in '\0'..=char::MAX {
        let escaped = format!("{:?}", c.to_string()).starts_with("\"\\u{");
        let n = c as u32;
        match (&mut start, escaped) {
            (Some(range), true) if range.1 + 1 == n => range.1 = n,
            (_, true) => {
                if let Some((a, b)) = start { println!("\t{{0x{a:04x}, 0x{b:04x}}},"); }
                start = Some((n, n));
            }
            _ => {}
        }
    }
    if let Some((a, b)) = start { println!("\t{{0x{a:04x}, 0x{b:04x}}},"); }
    println!("}}");
}

/// Every character that char::to_uppercase turns into one other character.
fn single_uppercase() -> Vec<(u32, u32)> {
    ('\0'..=char::MAX)
        .filter(|c| c.to_uppercase().count() == 1)
        .map(|c| (c as u32, c.to_uppercase().next().unwrap() as u32))
        .filter(|(c, up)| c != up)
        .collect()
}

fn main() {
    match std::env::args().nth(1).as_deref() {
        Some("tables") => tables(),
        Some("record") => {
            // First, while the id counter is untouched.
            let first_ids = first_ids();
            let out = json!({
                "source": "muda 0.20.0 and keyboard-types 0.8.3 from crates.io, unmodified, feature snapshot",
                "host": std::env::consts::OS,
                "rustc": env!("RUSTC_VERSION"),
                "first_ids": first_ids,
                "bad_icons": bad_icons(),
                "os_errors": os_errors(),
                "changes": changes(),
                "events": events(),
                "predefined": predefined(),
                "accelerators": accelerators(),
                "uppercase": single_uppercase(),
            });
            println!("{out}");
        }
        _ => panic!("usage: muda-reference record|tables"),
    }
}
