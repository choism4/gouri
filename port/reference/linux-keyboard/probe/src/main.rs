// Wrapper probe that compiles unmodified tao 0.37.3
// src/keyboard.rs and src/platform_impl/linux/{keycode,keyboard,icon}.rs via #[path = ...].
//
// What the wrapper replaces (all outside the 4 unedited upstream files):
// - crate::error::OsError: minimal stub referenced by src/keyboard.rs.
// - crate::window::BadIcon: minimal stub referenced by icon.rs (never returned by from_rgba).
// - crate::event::{ElementState, KeyEvent}: minimal struct/enum definitions matching keyboard.rs.
// - crate::platform_impl::KeyEventExtra: struct definition matching linux/mod.rs.

#![allow(dead_code, unused_imports, unused_unsafe, non_snake_case, unexpected_cfgs)]

#[macro_use]
extern crate bitflags;
#[macro_use]
extern crate log;

use std::{
    env,
    fs::File,
    io::{BufWriter, Write},
    os::raw::c_uint,
    path::PathBuf,
    process::Command,
    ptr, slice,
};

use gtk::{
    gdk::{
        self,
        ffi as gdk_ffi,
        keys::constants as kc,
        EventKey, EventType, ModifierType,
    },
    gdk_pixbuf::Pixbuf,
    glib::translate::{FromGlib, IntoGlib, ToGlibPtrMut},
};

mod error {
    #[derive(Debug, Clone)]
    pub struct OsError;
}

mod window {
    #[derive(Debug, Clone)]
    pub enum BadIcon {}
}

mod event {
    use crate::{keyboard::*, platform_impl::KeyEventExtra};

    #[derive(Debug, Clone, Copy, PartialEq, Eq)]
    pub enum ElementState {
        Pressed,
        Released,
    }

    #[derive(Debug, Clone, PartialEq, Eq)]
    pub struct KeyEvent {
        pub physical_key: KeyCode,
        pub logical_key: Key<'static>,
        pub text: Option<&'static str>,
        pub location: KeyLocation,
        pub state: ElementState,
        pub repeat: bool,
        pub platform_specific: KeyEventExtra,
    }
}

#[path = ""]
pub mod generated_keyboard {
    include!(concat!(env!("OUT_DIR"), "/root_keyboard.rs"));
}
pub use generated_keyboard as keyboard;

mod platform_impl {
    #[derive(Debug, Clone, Eq, PartialEq, Hash)]
    pub struct KeyEventExtra {
        pub text_with_all_modifiers: Option<&'static str>,
        pub key_without_modifiers: crate::keyboard::Key<'static>,
    }

    pub mod platform {
        pub use super::KeyEventExtra;
        include!(concat!(env!("OUT_DIR"), "/platform_mods.rs"));
    }

    pub use self::platform::keycode::{keycode_from_scancode, keycode_to_scancode};
}

use crate::{
    event::ElementState,
    keyboard::{Key, KeyCode, KeyLocation, NativeKeyCode},
    platform_impl::platform::{
        icon::PlatformIcon,
        keyboard::{get_modifiers, make_key_event, raw_key_to_key, raw_key_to_location, RawKey},
        keycode::{keycode_from_scancode, keycode_to_scancode},
    },
};

const TARGET_LAYOUTS: &[(&str, &str, Option<&str>)] = &[
    ("us", "us", None),
    ("de", "de", None),
    ("fr", "fr", None),
    ("kr", "kr", None),
    ("es", "es", None),
    ("us_intl", "us", Some("intl")),
];

const MOD_MASKS: &[(&str, u32)] = &[
    ("none", 0),
    ("shift", 1 << 0),       // GDK_SHIFT_MASK
    ("lock", 1 << 1),        // GDK_LOCK_MASK
    ("ctrl", 1 << 2),        // GDK_CONTROL_MASK
    ("altgr", 1 << 7),       // GDK_MOD5_MASK
    ("shift_altgr", (1 << 0) | (1 << 7)),
];

fn fmt_keycode(k: &KeyCode) -> String {
    match k {
        KeyCode::Unidentified(NativeKeyCode::Gtk(c)) => format!("Unidentified:Gtk({c})"),
        KeyCode::Unidentified(NativeKeyCode::Windows(c)) => format!("Unidentified:Windows({c})"),
        KeyCode::Unidentified(NativeKeyCode::MacOS(c)) => format!("Unidentified:MacOS({c})"),
        KeyCode::Unidentified(NativeKeyCode::Android(c)) => format!("Unidentified:Android({c})"),
        KeyCode::Unidentified(NativeKeyCode::Unidentified) => "Unidentified:Unidentified".to_string(),
        other => format!("{other:?}"),
    }
}

fn esc(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for ch in s.chars() {
        match ch {
            '\\' => out.push_str("\\\\"),
            '\t' => out.push_str("\\t"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            c if (c as u32) < 0x20 || (c as u32) == 0x7F => {
                out.push_str(&format!("\\u{{{:x}}}", c as u32));
            }
            c => out.push(c),
        }
    }
    out
}

fn fmt_key(k: &Key<'_>) -> String {
    match k {
        Key::Character(s) => format!("Char({})", esc(s)),
        Key::Dead(Some(c)) => format!("Dead({})", esc(&c.to_string())),
        Key::Dead(None) => "Dead(NONE)".to_string(),
        Key::Unidentified(NativeKeyCode::Gtk(sc)) => format!("Unidentified:Gtk({sc})"),
        Key::Unidentified(NativeKeyCode::Unidentified) => "Unidentified:Unidentified".to_string(),
        Key::Unidentified(other) => format!("Unidentified:{other:?}"),
        other => format!("Named:{other:?}"),
    }
}

fn fmt_location(loc: KeyLocation) -> &'static str {
    match loc {
        KeyLocation::Standard => "Standard",
        KeyLocation::Left => "Left",
        KeyLocation::Right => "Right",
        KeyLocation::Numpad => "Numpad",
    }
}

fn make_event_key(hw: u16, keyval: u32, state: u32) -> EventKey {
    let ev = gdk::Event::new(EventType::KeyPress);
    let mut ek: EventKey = ev.downcast().expect("EventKey downcast");
    unsafe {
        let stash = ek.to_glib_none_mut();
        let raw = stash.0;
        (*raw).hardware_keycode = hw;
        (*raw).keyval = keyval;
        (*raw).state = state;
        (*raw).group = 0;
    }
    ek
}

fn lookup_g0l0(hw: u16) -> Option<u32> {
    unsafe {
        let keymap = gdk_ffi::gdk_keymap_get_default();
        if keymap.is_null() {
            return None;
        }
        let mut nkeys = 0;
        let mut keys: *mut gdk_ffi::GdkKeymapKey = ptr::null_mut();
        let mut keyvals: *mut c_uint = ptr::null_mut();
        gdk_ffi::gdk_keymap_get_entries_for_keycode(keymap, hw as u32, &mut keys, &mut keyvals, &mut nkeys);
        let res = if nkeys > 0 && !keys.is_null() && !keyvals.is_null() {
            let ks = slice::from_raw_parts(keys, nkeys as usize);
            let vs = slice::from_raw_parts(keyvals, nkeys as usize);
            ks.iter().enumerate().find_map(|(i, k)| {
                if k.group == 0 && k.level == 0 {
                    Some(vs[i])
                } else {
                    None
                }
            })
        } else {
            None
        };
        if !keyvals.is_null() {
            gtk::glib::ffi::g_free(keyvals as *mut _);
        }
        if !keys.is_null() {
            gtk::glib::ffi::g_free(keys as *mut _);
        }
        res
    }
}

fn all_test_keysyms() -> Vec<u32> {
    vec![
        kc::Escape.into_glib(), kc::BackSpace.into_glib(), kc::Tab.into_glib(), kc::ISO_Left_Tab.into_glib(),
        kc::Return.into_glib(), kc::Control_L.into_glib(), kc::Control_R.into_glib(),
        kc::Alt_L.into_glib(), kc::Alt_R.into_glib(), kc::Shift_L.into_glib(), kc::Shift_R.into_glib(),
        kc::Super_L.into_glib(), kc::Super_R.into_glib(), kc::Meta_L.into_glib(), kc::Meta_R.into_glib(),
        kc::Caps_Lock.into_glib(),
        kc::F1.into_glib(), kc::F2.into_glib(), kc::F3.into_glib(), kc::F4.into_glib(),
        kc::F5.into_glib(), kc::F6.into_glib(), kc::F7.into_glib(), kc::F8.into_glib(),
        kc::F9.into_glib(), kc::F10.into_glib(), kc::F11.into_glib(), kc::F12.into_glib(),
        kc::F13.into_glib(), kc::F14.into_glib(), kc::F15.into_glib(), kc::F16.into_glib(),
        kc::F17.into_glib(), kc::F18.into_glib(), kc::F19.into_glib(), kc::F20.into_glib(),
        kc::F21.into_glib(), kc::F22.into_glib(), kc::F23.into_glib(), kc::F24.into_glib(),
        kc::Print.into_glib(), kc::Scroll_Lock.into_glib(), kc::Pause.into_glib(),
        kc::Insert.into_glib(), kc::Delete.into_glib(), kc::Home.into_glib(), kc::End.into_glib(),
        kc::Page_Up.into_glib(), kc::Page_Down.into_glib(), kc::Num_Lock.into_glib(),
        kc::Up.into_glib(), kc::Down.into_glib(), kc::Left.into_glib(), kc::Right.into_glib(),
        kc::Clear.into_glib(), kc::Menu.into_glib(), kc::WakeUp.into_glib(),
        kc::Launch0.into_glib(), kc::Launch1.into_glib(), kc::ISO_Level3_Shift.into_glib(),
        kc::KP_0.into_glib(), kc::KP_1.into_glib(), kc::KP_2.into_glib(), kc::KP_3.into_glib(),
        kc::KP_4.into_glib(), kc::KP_5.into_glib(), kc::KP_6.into_glib(), kc::KP_7.into_glib(),
        kc::KP_8.into_glib(), kc::KP_9.into_glib(), kc::KP_Add.into_glib(), kc::KP_Begin.into_glib(),
        kc::KP_Decimal.into_glib(), kc::KP_Delete.into_glib(), kc::KP_Divide.into_glib(),
        kc::KP_Down.into_glib(), kc::KP_End.into_glib(), kc::KP_Enter.into_glib(), kc::KP_Equal.into_glib(),
        kc::KP_F1.into_glib(), kc::KP_F2.into_glib(), kc::KP_F3.into_glib(), kc::KP_F4.into_glib(),
        kc::KP_Home.into_glib(), kc::KP_Insert.into_glib(), kc::KP_Left.into_glib(),
        kc::KP_Multiply.into_glib(), kc::KP_Page_Down.into_glib(), kc::KP_Page_Up.into_glib(),
        kc::KP_Right.into_glib(), kc::KP_Separator.into_glib(), kc::KP_Space.into_glib(),
        kc::KP_Subtract.into_glib(), kc::KP_Tab.into_glib(), kc::KP_Up.into_glib(),
        kc::Zenkaku_Hankaku.into_glib(), kc::Hiragana_Katakana.into_glib(),
        kc::Henkan.into_glib(), kc::Muhenkan.into_glib(),
        // Dead, CJK, ASCII, control, and out-of-range values:
        0x0000, 0x0001, 0x001f, 0x0020, 0x0041, 0x0061, 0x007e, 0x007f,
        0x00e9, 0x00fc, 0x20ac, 0xfe52, 0xff31, 0x1100, 0xffff_ffff,
    ]
}

fn apply_layout(layout: &str, variant: Option<&str>) {
    let mut cmd = Command::new("setxkbmap");
    cmd.arg("-layout").arg(layout);
    if let Some(v) = variant {
        cmd.arg("-variant").arg(v);
    }
    let st = cmd.status().expect("run setxkbmap");
    assert!(st.success(), "setxkbmap -layout {layout} -variant {variant:?} failed: {st}");
    // Drain GTK/X11 pending events so GdkKeymap refreshes to the new layout.
    while gtk::events_pending() {
        gtk::main_iteration();
    }
    // Read back the applied XKB layout and variant from the server before recording.
    let q = Command::new("setxkbmap").arg("-query").output().expect("run setxkbmap -query");
    assert!(q.status.success(), "setxkbmap -query failed: {}", q.status);
    let text = String::from_utf8_lossy(&q.stdout);
    let mut got_layout = String::new();
    let mut got_variant = String::new();
    for line in text.lines() {
        if let Some(rest) = line.strip_prefix("layout:") {
            got_layout = rest.trim().to_string();
        } else if let Some(rest) = line.strip_prefix("variant:") {
            got_variant = rest.trim().to_string();
        }
    }
    let want_variant = variant.unwrap_or("");
    assert_eq!(got_layout, layout, "applied XKB layout mismatch for {layout}: query={text}");
    assert_eq!(got_variant, want_variant, "applied XKB variant mismatch for {layout}/{want_variant}: query={text}");
}

fn main() {
    let mut out_path = PathBuf::new();
    let mut args = env::args().skip(1);
    while let Some(a) = args.next() {
        match a.as_str() {
            "--out" => out_path = PathBuf::from(args.next().expect("missing --out")),
            other => panic!("unknown arg: {other}"),
        }
    }
    assert!(!out_path.as_os_str().is_empty(), "--out is required");
    gtk::init().expect("gtk::init failed (run under xvfb-run -a)");

    let file = File::create(&out_path).expect("create output");
    let mut w = BufWriter::new(file);

    // 1. Keycode FROM (0x00..=0xFF + out-of-range).
    for sc in 0u32..=0xFF {
        writeln!(w, "FROM\t{sc:#04x}\t{}", fmt_keycode(&keycode_from_scancode(sc))).unwrap();
    }
    for sc in [0x10026u32, 0xFFFF_FFFFu32] {
        writeln!(w, "FROM\t{sc:#x}\t{}", fmt_keycode(&keycode_from_scancode(sc))).unwrap();
    }

    // 2. Keycode TO (every mapped key + Gtk/Windows unidentified + unknown).
    for sc in 0u32..=0xFF {
        let kc_val = keycode_from_scancode(sc);
        if matches!(kc_val, KeyCode::Unidentified(_)) {
            continue;
        }
        match keycode_to_scancode(kc_val) {
            Some(back) => writeln!(w, "TO\t{}\t{back:#04x}", fmt_keycode(&kc_val)).unwrap(),
            None => writeln!(w, "TO\t{}\tNONE", fmt_keycode(&kc_val)).unwrap(),
        }
    }
    for unid in [
        KeyCode::Unidentified(NativeKeyCode::Gtk(0x26)),
        KeyCode::Unidentified(NativeKeyCode::Windows(0x1E)),
        KeyCode::Unidentified(NativeKeyCode::Unidentified),
    ] {
        match keycode_to_scancode(unid) {
            Some(back) => writeln!(w, "TO\t{}\t{back:#04x}", fmt_keycode(&unid)).unwrap(),
            None => writeln!(w, "TO\t{}\tNONE", fmt_keycode(&unid)).unwrap(),
        }
    }

    // 3. RAWKEY, LOC, MOD across all test keysyms.
    for kv in all_test_keysyms() {
        let rk = unsafe { RawKey::from_glib(kv) };
        match raw_key_to_key(rk) {
            Some(k) => writeln!(w, "RAWKEY\t{kv:#x}\t{}", fmt_key(&k)).unwrap(),
            None => writeln!(w, "RAWKEY\t{kv:#x}\tNONE").unwrap(),
        }
        writeln!(w, "LOC\t{kv:#x}\t{}", fmt_location(raw_key_to_location(rk))).unwrap();
        let ek = make_event_key(0x26, kv, 0);
        let mods = get_modifiers(ek);
        writeln!(w, "MOD\t38\t{kv:#x}\t{}", mods.bits()).unwrap();
    }

    // 4. ICON rows verified against real libgdk_pixbuf.
    for (iw, ih) in [(1u32, 1u32), (2, 1), (3, 3), (16, 16), (32, 32)] {
        let mut rgba = vec![0u8; (iw * ih * 4) as usize];
        for (i, b) in rgba.iter_mut().enumerate() {
            *b = (i as u8).wrapping_mul(37).wrapping_add(11);
        }
        let icon = PlatformIcon::from_rgba(rgba.clone(), iw, ih).expect("from_rgba");
        let pb: Pixbuf = icon.into();
        assert_eq!(pb.width(), iw as i32);
        assert_eq!(pb.height(), ih as i32);
        writeln!(w, "ICON\t{iw}\t{ih}\t{}", pb.rowstride()).unwrap();
    }

    // 5. Real XKB layouts via setxkbmap + gdk_keymap_translate_keyboard_state + make_key_event.
    for &(tag, layout, variant) in TARGET_LAYOUTS {
        apply_layout(layout, variant);
        writeln!(w, "LAYOUT\t{tag}\t{layout}\t{}", variant.unwrap_or("")).unwrap();
        let keymap = unsafe { gdk_ffi::gdk_keymap_get_default() };
        assert!(!keymap.is_null(), "gdk_keymap_get_default returned null for {tag}");
        for hw in 8u16..=255 {
            let g0l0 = lookup_g0l0(hw);
            let g0l0_str = g0l0.map(|v| format!("{v:#x}")).unwrap_or_else(|| "NONE".to_string());
            let g0l0_u = g0l0.and_then(|v| unsafe { RawKey::from_glib(v).to_unicode() }).map(|c| format!("{:x}", c as u32)).unwrap_or_default();
            for &(mtag, mask) in MOD_MASKS {
                let mut keyval: u32 = 0;
                let mut eff_group: i32 = 0;
                let mut level: i32 = 0;
                let mut consumed: gdk_ffi::GdkModifierType = 0;
                let ok = unsafe {
                    gdk_ffi::gdk_keymap_translate_keyboard_state(
                        keymap,
                        hw as u32,
                        mask,
                        0,
                        &mut keyval,
                        &mut eff_group,
                        &mut level,
                        &mut consumed,
                    )
                };
                if ok == 0 {
                    keyval = 0;
                }
                let ev_u = unsafe { RawKey::from_glib(keyval).to_unicode() }
                    .map(|c| format!("{:x}", c as u32))
                    .unwrap_or_default();
                let ek = make_event_key(hw, keyval, mask);
                match make_key_event(&ek, false, None, ElementState::Pressed) {
                    Some(ev) => {
                        let txt = ev.text.map(esc).unwrap_or_else(|| "NONE".to_string());
                        let all = ev.platform_specific.text_with_all_modifiers.map(esc).unwrap_or_else(|| "NONE".to_string());
                        writeln!(
                            w,
                            "EV\t{tag}\t{hw}\t{mtag}\t{keyval:#x}\t{g0l0_str}\t{ev_u}\t{g0l0_u}\tSOME\t{}\t{}\t{}\tPressed\tfalse\t{txt}\t{all}\t{}",
                            fmt_keycode(&ev.physical_key),
                            fmt_key(&ev.logical_key),
                            fmt_location(ev.location),
                            fmt_key(&ev.platform_specific.key_without_modifiers),
                        )
                        .unwrap();
                    }
                    None => {
                        writeln!(w, "EV\t{tag}\t{hw}\t{mtag}\t{keyval:#x}\t{g0l0_str}\t{ev_u}\t{g0l0_u}\tNONE\t-\t-\t-\t-\t-\t-\t-\t-").unwrap();
                    }
                }
            }
        }
    }

    // 6. Edge cases on US layout (repeat, release, override).
    apply_layout("us", None);
    let ek_a = make_event_key(0x26, kc::A.into_glib(), 1);
    for (ename, is_rep, ovr, st) in [
        ("repeat", true, None, ElementState::Pressed),
        ("release", false, None, ElementState::Released),
        ("override", false, Some(KeyCode::Enter), ElementState::Pressed),
    ] {
        let ev = make_key_event(&ek_a, is_rep, ovr, st).expect("edge event");
        let txt = ev.text.map(esc).unwrap_or_else(|| "NONE".to_string());
        let all = ev.platform_specific.text_with_all_modifiers.map(esc).unwrap_or_else(|| "NONE".to_string());
        let st_s = match ev.state {
            ElementState::Pressed => "Pressed",
            ElementState::Released => "Released",
        };
        writeln!(
            w,
            "EDGE\t{ename}\t38\t{}\t{}\t{}\t{st_s}\t{}\t{txt}\t{all}\t{}",
            fmt_keycode(&ev.physical_key),
            fmt_key(&ev.logical_key),
            fmt_location(ev.location),
            ev.repeat,
            fmt_key(&ev.platform_specific.key_without_modifiers),
        )
        .unwrap();
    }

    w.flush().unwrap();
}
