// Wrapper probe that compiles unmodified tao 0.37.3
// src/keyboard.rs and src/platform_impl/macos/{keycode,event}.rs via #[path = ...].
//
// What the wrapper replaces (all outside the three unmodified files):
// - crate::dpi::LogicalSize: minimal stub used only by unused EventProxy::DpiChangedProxy.
// - crate::error::OsError: minimal stub type referenced by src/keyboard.rs.
// - crate::event::{ElementState, Event, KeyEvent}: minimal struct/enum definitions.
// - crate::platform_impl::platform::util::Never: uninhabited enum for unused EventWrapper.
// - crate::platform_impl::platform::ffi: real Carbon/CoreFoundation extern "C" bindings
//   matching tao's ffi.rs, plus a thread-local override inside
//   TISCopyCurrentKeyboardLayoutInputSource that calls CFRetain on a real TISInputSourceRef
//   from TISCreateInputSourceList so event.rs's CFRelease executes against a real CF object
//   without mutating the runner's selected input source. When no override is set, it calls
//   Carbon's TISCopyCurrentKeyboardLayoutInputSource directly.

#![allow(dead_code, unused_imports, unused_unsafe, non_snake_case, non_upper_case_globals, unexpected_cfgs)]

#[macro_use]
extern crate bitflags;
#[macro_use]
extern crate log;

use std::{
    cell::Cell,
    env,
    ffi::c_void,
    fs::File,
    io::{BufWriter, Write},
    path::PathBuf,
    ptr,
};

use core_foundation::{
    array::{CFArrayGetCount, CFArrayGetValueAtIndex, CFArrayRef},
    base::{CFGetRetainCount, CFRelease, CFRetain, TCFType},
    data::CFDataGetBytePtr,
    dictionary::CFDictionaryRef,
    string::{CFString, CFStringRef},
};
use objc2_app_kit::{NSEvent, NSEventModifierFlags, NSEventType};
use objc2_foundation::{MainThreadMarker, NSPoint, NSString};

#[path = "../../../../../internal/port/tao/platform_impl/macos/testdata/view/script.rs"]
mod script;

mod dpi {
    #[derive(Debug, Clone, Copy, PartialEq)]
    pub struct LogicalSize<T> {
        pub width: T,
        pub height: T,
    }
}

mod error {
    #[derive(Debug, Clone)]
    pub struct OsError;
}

mod event {
    use crate::{keyboard::*, platform_impl::KeyEventExtra};

    #[derive(Debug, Clone, Copy, PartialEq, Eq)]
    pub enum ElementState {
        Pressed,
        Released,
    }

    #[derive(Debug)]
    pub enum Event<'a, T: 'static> {
        WindowEvent { window_id: crate::script::WindowId, event: crate::script::WindowEvent },
        _Marker(std::marker::PhantomData<(&'a (), T)>),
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
    pub mod platform {
        pub mod util {
            #[derive(Debug, Clone, Copy, PartialEq, Eq)]
            pub enum Never {}
        }

        pub mod ffi {
            use std::{cell::Cell, ffi::c_void, os::raw::c_ulong, ptr};
            use core_foundation::{
                array::CFArrayRef,
                base::CFRetain,
                data::CFDataRef,
                dictionary::CFDictionaryRef,
                string::CFStringRef,
            };

            #[repr(transparent)]
            pub struct TISInputSource(c_void);
            pub type TISInputSourceRef = *mut TISInputSource;

            #[repr(transparent)]
            pub struct UCKeyboardLayout(c_void);

            pub type OptionBits = u32;
            pub type UniCharCount = c_ulong;
            pub type UniChar = u16;
            pub type OSStatus = i32;

            pub const kUCKeyActionDown: u16 = 0;
            pub const kUCKeyActionDisplay: u16 = 3;
            pub const kUCKeyTranslateNoDeadKeysMask: OptionBits = 1;

            thread_local! {
                pub static OVERRIDE_SOURCE: Cell<TISInputSourceRef> = const { Cell::new(ptr::null_mut()) };
                pub static COPY_CALLS: Cell<usize> = const { Cell::new(0) };
                pub static LAST_REAL_SOURCE: Cell<TISInputSourceRef> = const { Cell::new(ptr::null_mut()) };
            }

            #[link(name = "Carbon", kind = "framework")]
            extern "C" {
                pub static kTISPropertyUnicodeKeyLayoutData: CFStringRef;
                pub static kTISPropertyInputSourceID: CFStringRef;
                pub static kTISPropertyLocalizedName: CFStringRef;
                pub static kTISPropertyInputSourceType: CFStringRef;
                pub static kTISTypeKeyboardLayout: CFStringRef;

                pub fn TISCreateInputSourceList(
                    properties: CFDictionaryRef,
                    includeAllInstalled: u8,
                ) -> CFArrayRef;

                pub fn TISGetInputSourceProperty(
                    inputSource: TISInputSourceRef,
                    propertyKey: CFStringRef,
                ) -> CFDataRef;

                #[link_name = "TISCopyCurrentKeyboardLayoutInputSource"]
                pub fn real_TISCopyCurrentKeyboardLayoutInputSource() -> TISInputSourceRef;

                pub fn LMGetKbdType() -> u8;

                pub fn UCKeyTranslate(
                    keyLayoutPtr: *const UCKeyboardLayout,
                    virtualKeyCode: u16,
                    keyAction: u16,
                    modifierKeyState: u32,
                    keyboardType: u32,
                    keyTranslateOptions: OptionBits,
                    deadKeyState: *mut u32,
                    maxStringLength: UniCharCount,
                    actualStringLength: *mut UniCharCount,
                    unicodeString: *mut UniChar,
                ) -> OSStatus;
            }

            pub unsafe fn TISCopyCurrentKeyboardLayoutInputSource() -> TISInputSourceRef {
                COPY_CALLS.with(|c| c.set(c.get() + 1));
                let ovr = OVERRIDE_SOURCE.with(|o| o.get());
                if !ovr.is_null() {
                    let _ = CFRetain(ovr as *const c_void);
                    return ovr;
                }
                let src = real_TISCopyCurrentKeyboardLayoutInputSource();
                LAST_REAL_SOURCE.with(|s| s.set(src));
                src
            }
        }

        include!(concat!(env!("OUT_DIR"), "/platform_mods.rs"));
    }

    pub use self::platform::event::KeyEventExtra;
    pub use self::platform::keycode::{keycode_from_scancode, keycode_to_scancode};
}

use crate::{
    event::ElementState,
    keyboard::{Key, KeyCode, KeyLocation, NativeKeyCode},
    platform_impl::platform::{
        event::{code_to_key, create_key_event, event_mods, extra_function_key_to_code, get_modifierless_char},
        ffi,
        keycode::{keycode_from_scancode, keycode_to_scancode},
    },
};

struct TargetLayout {
    tag: &'static str,
    ids: &'static [&'static str],
}

const TARGET_LAYOUTS: &[TargetLayout] = &[
    TargetLayout { tag: "abc", ids: &["com.apple.keylayout.ABC", "com.apple.keylayout.US"] },
    TargetLayout { tag: "uk", ids: &["com.apple.keylayout.British"] },
    TargetLayout { tag: "de", ids: &["com.apple.keylayout.German"] },
    TargetLayout { tag: "fr", ids: &["com.apple.keylayout.French", "com.apple.keylayout.French-PC"] },
    TargetLayout { tag: "es", ids: &["com.apple.keylayout.Spanish", "com.apple.keylayout.Spanish-ISO"] },
    TargetLayout { tag: "pl", ids: &["com.apple.keylayout.PolishPro"] },
    TargetLayout { tag: "trq", ids: &["com.apple.keylayout.Turkish-QWERTY-PC", "com.apple.keylayout.Turkish-Standard"] },
    TargetLayout { tag: "ru", ids: &["com.apple.keylayout.Russian", "com.apple.keylayout.RussianWin"] },
    TargetLayout { tag: "el", ids: &["com.apple.keylayout.Greek"] },
    TargetLayout { tag: "ar", ids: &["com.apple.keylayout.Arabic", "com.apple.keylayout.Arabic-QWERTY", "com.apple.keylayout.ArabicPC"] },
    TargetLayout { tag: "he", ids: &["com.apple.keylayout.Hebrew", "com.apple.keylayout.Hebrew-PC"] },
    TargetLayout { tag: "ko", ids: &["com.apple.keylayout.2SetHangul", "com.apple.inputmethod.Korean.2SetHangul"] },
    TargetLayout { tag: "ja", ids: &["com.apple.keylayout.Kotoeri.Japanese", "com.apple.inputmethod.Kotoeri.RomajiTyping.Japanese", "com.apple.keylayout.JIS"] },
    TargetLayout { tag: "de_ch", ids: &["com.apple.keylayout.SwissGerman"] },
    TargetLayout { tag: "abc_ext", ids: &["com.apple.keylayout.ABC-Extended", "com.apple.keylayout.USExtended"] },
    TargetLayout { tag: "ca_csa", ids: &["com.apple.keylayout.Canadian-CSA", "com.apple.keylayout.CanadianFrench-CSA"] },
    TargetLayout { tag: "dvorak", ids: &["com.apple.keylayout.Dvorak", "com.apple.keylayout.DVORAK-QWERTYCMD"] },
];

struct InstalledLayout {
    src: ffi::TISInputSourceRef,
    id: String,
    name: String,
    layout_data: *const ffi::UCKeyboardLayout,
}

unsafe fn cf_string_to_rust(ptr: *const c_void) -> String {
    if ptr.is_null() {
        return String::new();
    }
    CFString::wrap_under_get_rule(ptr as CFStringRef).to_string()
}

unsafe fn list_installed_layouts() -> (CFArrayRef, Vec<InstalledLayout>) {
    let arr = ffi::TISCreateInputSourceList(ptr::null(), 1);
    assert!(!arr.is_null(), "TISCreateInputSourceList returned null");
    let count = CFArrayGetCount(arr);
    let mut out = Vec::new();
    for i in 0..count {
        let src = CFArrayGetValueAtIndex(arr, i) as ffi::TISInputSourceRef;
        if src.is_null() {
            continue;
        }
        let id = cf_string_to_rust(ffi::TISGetInputSourceProperty(src, ffi::kTISPropertyInputSourceID) as *const c_void);
        let name = cf_string_to_rust(ffi::TISGetInputSourceProperty(src, ffi::kTISPropertyLocalizedName) as *const c_void);
        let data_ref = ffi::TISGetInputSourceProperty(src, ffi::kTISPropertyUnicodeKeyLayoutData);
        if data_ref.is_null() {
            continue;
        }
        let ptr = CFDataGetBytePtr(data_ref) as *const ffi::UCKeyboardLayout;
        if ptr.is_null() {
            continue;
        }
        out.push(InstalledLayout {
            src,
            id,
            name,
            layout_data: ptr,
        });
    }
    (arr, out)
}

fn fmt_keycode(k: &KeyCode) -> String {
    match k {
        KeyCode::Unidentified(NativeKeyCode::MacOS(c)) => format!("Unidentified:MacOS({c})"),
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

fn fmt_key(k: &Key<'_>) -> (String, String) {
    let text = k.to_text().map(esc).unwrap_or_else(|| "NONE".to_string());
    let lk = match k {
        Key::Character(s) => format!("Char({})", esc(s)),
        Key::Dead(Some(c)) => format!("Dead({})", esc(&c.to_string())),
        Key::Dead(None) => "Dead(NONE)".to_string(),
        Key::Unidentified(NativeKeyCode::MacOS(sc)) => format!("Unidentified:MacOS({sc})"),
        Key::Unidentified(NativeKeyCode::Unidentified) => "Unidentified:Unidentified".to_string(),
        Key::Unidentified(other) => format!("Unidentified:{other:?}"),
        other => format!("Named:{other:?}"),
    };
    (lk, text)
}

fn fmt_location(loc: KeyLocation) -> &'static str {
    match loc {
        KeyLocation::Standard => "Standard",
        KeyLocation::Left => "Left",
        KeyLocation::Right => "Right",
        KeyLocation::Numpad => "Numpad",
    }
}

fn hex_u16s(slice: &[u16]) -> String {
    let mut s = String::with_capacity(slice.len() * 5);
    for (i, u) in slice.iter().enumerate() {
        if i > 0 {
            s.push(',');
        }
        s.push_str(&format!("{u:04x}"));
    }
    s
}

fn mod_bits_to_ns_flags(bits: u8) -> NSEventModifierFlags {
    let mut f = NSEventModifierFlags::empty();
    if bits & 1 != 0 {
        f |= NSEventModifierFlags::Shift;
    }
    if bits & 2 != 0 {
        f |= NSEventModifierFlags::Control;
    }
    if bits & 4 != 0 {
        f |= NSEventModifierFlags::Option;
    }
    if bits & 8 != 0 {
        f |= NSEventModifierFlags::Command;
    }
    f
}

fn mod_bits_to_carbon_mods(bits: u8) -> u32 {
    let mut m = 0u32;
    if bits & 1 != 0 {
        m |= 0x02; // shiftKey >> 8
    }
    if bits & 2 != 0 {
        m |= 0x10; // controlKey >> 8
    }
    if bits & 4 != 0 {
        m |= 0x08; // optionKey >> 8
    }
    if bits & 8 != 0 {
        m |= 0x01; // cmdKey >> 8
    }
    m
}

unsafe fn uc_translate(
    layout_data: *const ffi::UCKeyboardLayout,
    sc: u16,
    action: u16,
    carbon_mods: u32,
    kbd_type: u32,
    opts: u32,
) -> (i32, Vec<u16>) {
    let mut buf = [0u16; 16];
    let mut actual_len: ffi::UniCharCount = 0;
    let mut dead_state: u32 = 0;
    let rc = ffi::UCKeyTranslate(
        layout_data,
        sc,
        action,
        carbon_mods,
        kbd_type,
        opts,
        &mut dead_state,
        buf.len() as ffi::UniCharCount,
        &mut actual_len,
        buf.as_mut_ptr(),
    );
    if rc != 0 {
        return (rc, Vec::new());
    }
    let n = (actual_len as usize).min(buf.len());
    (0, buf[..n].to_vec())
}

fn make_ns_event(sc: u16, chars: &str, chars_ig: &str, flags: NSEventModifierFlags, repeat: bool) -> objc2::rc::Retained<NSEvent> {
    let ns_chars = NSString::from_str(chars);
    let ns_chars_ig = NSString::from_str(chars_ig);
    NSEvent::keyEventWithType_location_modifierFlags_timestamp_windowNumber_context_characters_charactersIgnoringModifiers_isARepeat_keyCode(
        NSEventType::KeyDown,
        NSPoint::new(0.0, 0.0),
        flags,
        0.0,
        0,
        None,
        &ns_chars,
        &ns_chars_ig,
        repeat,
        sc,
    )
    .expect("NSEvent keyEventWithType failed")
}

fn emit_event_line(
    w: &mut BufWriter<File>,
    kind: &str,
    tag: &str,
    sc: u16,
    mod_bits: u8,
    chars_u16: &[u16],
    chars_ig_u16: &[u16],
    ns: &NSEvent,
    is_press: bool,
    is_repeat: bool,
    in_ime: bool,
    override_kc: Option<KeyCode>,
) {
    let ev = create_key_event(ns, is_press, is_repeat, in_ime, override_kc);
    let mods = event_mods(ns);
    let (lk, _) = fmt_key(&ev.logical_key);
    let (kwm, _) = fmt_key(&ev.platform_specific.key_without_modifiers);
    let txt = ev.text.map(esc).unwrap_or_else(|| "NONE".to_string());
    let txt_all = ev.platform_specific.text_with_all_modifiers.map(esc).unwrap_or_else(|| "NONE".to_string());
    let state = match ev.state {
        ElementState::Pressed => "Pressed",
        ElementState::Released => "Released",
    };
    writeln!(
        w,
        "{kind}\t{tag}\t{sc}\t{mod_bits}\t{}\t{}\t{}\t{}\t{lk}\t{}\t{state}\t{}\t{txt}\t{txt_all}\t{kwm}\t{}",
        hex_u16s(chars_u16),
        hex_u16s(chars_ig_u16),
        u8::from(is_press) << 2 | u8::from(is_repeat) << 1 | u8::from(in_ime),
        fmt_keycode(&ev.physical_key),
        fmt_location(ev.location),
        ev.repeat,
        mods.bits(),
    )
    .unwrap();
}

fn main() {
    let mut out_path = PathBuf::new();
    let mut list_only = false;
    let mut args = env::args().skip(1);
    while let Some(a) = args.next() {
        match a.as_str() {
            "--view" => return script::run(),
            "--out" => out_path = PathBuf::from(args.next().expect("missing --out value")),
            "--list-layouts" => list_only = true,
            other => panic!("unknown arg: {other}"),
        }
    }

    // Must run on the main thread (AppKit/HIToolbox contract).
    let _mtm = MainThreadMarker::new().expect("probe must execute on the main thread");

    let (arr, installed) = unsafe { list_installed_layouts() };
    if list_only {
        for l in &installed {
            println!("{}\t{}", l.id, l.name);
        }
        unsafe { CFRelease(arr as *const c_void) };
        return;
    }
    assert!(!out_path.as_os_str().is_empty(), "--out is required");

    let file = File::create(&out_path).expect("create output");
    let mut w = BufWriter::new(file);
    let kbd_type = unsafe { ffi::LMGetKbdType() } as u32;

    // 1. Keycode <-> scancode tables.
    for sc in 0u32..=0xFF {
        let kc = keycode_from_scancode(sc);
        writeln!(w, "FROM\t{sc:#04x}\t{}", fmt_keycode(&kc)).unwrap();
    }
    for sc in 0u32..=0xFF {
        let kc = keycode_from_scancode(sc);
        if matches!(kc, KeyCode::Unidentified(_)) {
            continue;
        }
        match keycode_to_scancode(kc) {
            Some(back) => writeln!(w, "TO\t{}\t{back:#04x}", fmt_keycode(&kc)).unwrap(),
            None => writeln!(w, "TO\t{}\tNONE", fmt_keycode(&kc)).unwrap(),
        }
        let (ck, _) = fmt_key(&code_to_key(kc, 0x7F));
        writeln!(w, "CODEKEY\t{}\t{ck}", fmt_keycode(&kc)).unwrap();
    }
    // Also check unidentified fallback.
    let unid = KeyCode::Unidentified(NativeKeyCode::MacOS(0x5E));
    match keycode_to_scancode(unid) {
        Some(back) => writeln!(w, "TO\t{}\t{back:#04x}", fmt_keycode(&unid)).unwrap(),
        None => writeln!(w, "TO\t{}\tNONE", fmt_keycode(&unid)).unwrap(),
    }
    let (uck, _) = fmt_key(&code_to_key(unid, 0x7F));
    writeln!(w, "CODEKEY\t{}\t{uck}", fmt_keycode(&unid)).unwrap();

    // 2. Extra function keys F21..F24.
    for (tag, s) in [
        ("f21", "\u{f718}"),
        ("f22", "\u{f719}"),
        ("f23", "\u{f71a}"),
        ("f24", "\u{f71b}"),
        ("other", "a"),
        ("empty", ""),
    ] {
        let kc = extra_function_key_to_code(0x42, s);
        writeln!(w, "EXTRA\t{tag}\t{}", fmt_keycode(&kc)).unwrap();
    }

    // 3. Real unoverridden TISCopyCurrentKeyboardLayoutInputSource check & retain count balance.
    unsafe {
        let cur = ffi::real_TISCopyCurrentKeyboardLayoutInputSource();
        assert!(!cur.is_null(), "current keyboard layout source is null");
        let cur_id = cf_string_to_rust(ffi::TISGetInputSourceProperty(cur, ffi::kTISPropertyInputSourceID) as *const c_void);
        let cur_name = cf_string_to_rust(ffi::TISGetInputSourceProperty(cur, ffi::kTISPropertyLocalizedName) as *const c_void);
        let cur_data_ref = ffi::TISGetInputSourceProperty(cur, ffi::kTISPropertyUnicodeKeyLayoutData);
        let cur_rc_before = CFGetRetainCount(cur as *const c_void);
        ffi::OVERRIDE_SOURCE.with(|o| o.set(ptr::null_mut()));
        let mut cur_disp_rows = 0usize;
        if !cur_data_ref.is_null() {
            let cur_ptr = CFDataGetBytePtr(cur_data_ref) as *const ffi::UCKeyboardLayout;
            for sc in 0u16..=0x7F {
                let _ = get_modifierless_char(sc);
                let (rc, u16s) = uc_translate(cur_ptr, sc, ffi::kUCKeyActionDisplay, 0, kbd_type, ffi::kUCKeyTranslateNoDeadKeysMask);
                writeln!(w, "CURRENT_DISP\t{sc}\t{rc}\t{}", hex_u16s(&u16s)).unwrap();
                cur_disp_rows += 1;
            }
        }
        let cur_rc_after = CFGetRetainCount(cur as *const c_void);
        assert_eq!(cur_rc_before, cur_rc_after, "unoverridden input source retain count leaked: {cur_rc_before} -> {cur_rc_after}");
        writeln!(w, "CURRENT_LAYOUT\t{cur_id}\t{cur_name}\t{kbd_type}\t{cur_rc_before}\t{cur_rc_after}\t{cur_disp_rows}").unwrap();
        CFRelease(cur as *const c_void);
    }

    // 4. All 17 target layouts read via TISCreateInputSourceList (no global layout switch).
    let mut loaded_count = 0usize;
    let mut edge_done = false;
    for target in TARGET_LAYOUTS {
        let Some(found) = target
            .ids
            .iter()
            .find_map(|id| installed.iter().find(|l| l.id == *id))
        else {
            writeln!(w, "LAYOUT_SKIP\t{}\t{}", target.tag, target.ids.join("|")).unwrap();
            eprintln!("SKIP layout {}: tried {:?}", target.tag, target.ids);
            continue;
        };
        loaded_count += 1;
        writeln!(w, "LAYOUT\t{}\t{}\t{}\t{kbd_type}", target.tag, found.id, found.name).unwrap();

        let rc_before = unsafe { CFGetRetainCount(found.src as *const c_void) };
        ffi::OVERRIDE_SOURCE.with(|o| o.set(found.src));

        // Record real Carbon display translation for every keycode 0x00..=0x7F.
        for sc in 0u16..=0x7F {
            let (rc, u16s) = unsafe {
                uc_translate(
                    found.layout_data,
                    sc,
                    ffi::kUCKeyActionDisplay,
                    0,
                    kbd_type,
                    ffi::kUCKeyTranslateNoDeadKeysMask,
                )
            };
            writeln!(w, "DISP\t{}\t{sc}\t{rc}\t{}", target.tag, hex_u16s(&u16s)).unwrap();
        }

        // Real NSEvent + unmodified create_key_event for every keycode (0..127) and modifier combo (0..15).
        for sc in 0u16..=0x7F {
            objc2::rc::autoreleasepool(|_| {
                let (ig_no_shift_rc, ig_no_shift_u16) = unsafe {
                    uc_translate(found.layout_data, sc, ffi::kUCKeyActionDown, 0, kbd_type, 0)
                };
                let ig_no_shift = if ig_no_shift_rc == 0 {
                    String::from_utf16_lossy(&ig_no_shift_u16)
                } else {
                    String::new()
                };
                let (ig_shift_rc, ig_shift_u16) = unsafe {
                    uc_translate(found.layout_data, sc, ffi::kUCKeyActionDown, 0x02, kbd_type, 0)
                };
                let ig_shift = if ig_shift_rc == 0 {
                    String::from_utf16_lossy(&ig_shift_u16)
                } else {
                    String::new()
                };

                for mod_bits in 0u8..16 {
                    let carbon_mods = mod_bits_to_carbon_mods(mod_bits);
                    let (c_rc, c_u16) = unsafe {
                        uc_translate(found.layout_data, sc, ffi::kUCKeyActionDown, carbon_mods, kbd_type, 0)
                    };
                    let chars = if c_rc == 0 {
                        String::from_utf16_lossy(&c_u16)
                    } else {
                        String::new()
                    };
                    let (chars_ig, chars_ig_u16) = if mod_bits & 1 != 0 {
                        (ig_shift.as_str(), ig_shift_u16.as_slice())
                    } else {
                        (ig_no_shift.as_str(), ig_no_shift_u16.as_slice())
                    };
                    let flags = mod_bits_to_ns_flags(mod_bits);
                    let ns = make_ns_event(sc, &chars, chars_ig, flags, false);
                    // Re-encode from the actual NSEvent so we record what AppKit returned.
                    let real_chars_u16: Vec<u16> = ns.characters().map(|s| s.to_string().encode_utf16().collect()).unwrap_or_default();
                    let real_ig_u16: Vec<u16> = ns.charactersIgnoringModifiers().map(|s| s.to_string().encode_utf16().collect()).unwrap_or_default();
                    let _ = chars_ig_u16;
                    emit_event_line(&mut w, "EV", target.tag, sc, mod_bits, &real_chars_u16, &real_ig_u16, &ns, true, false, false, None);
                }
            });
        }

        // Edge cases once on the first loaded layout.
        if !edge_done {
            edge_done = true;
            let ns_a = make_ns_event(0x00, "a", "a", NSEventModifierFlags::empty(), false);
            let a_u16: Vec<u16> = "a".encode_utf16().collect();
            emit_event_line(&mut w, "EDGE", target.tag, 0x00, 0, &a_u16, &a_u16, &ns_a, false, false, false, None);
            emit_event_line(&mut w, "EDGE", target.tag, 0x00, 0, &a_u16, &a_u16, &ns_a, true, true, false, None);
            emit_event_line(&mut w, "EDGE", target.tag, 0x00, 0, &a_u16, &a_u16, &ns_a, true, false, true, None);
            let ns_ovr = make_ns_event(0x00, "a", "a", NSEventModifierFlags::empty(), false);
            emit_event_line(&mut w, "EDGE", target.tag, 0x00, 0, &a_u16, &a_u16, &ns_ovr, true, false, false, Some(KeyCode::Enter));
            for (sc, ch) in [(0x6C, "\u{f718}"), (0x6D, "\u{f719}"), (0x6E, "\u{f71a}"), (0x6F, "\u{f71b}")] {
                let u16s: Vec<u16> = ch.encode_utf16().collect();
                let ns_f = make_ns_event(sc, ch, ch, NSEventModifierFlags::empty(), false);
                emit_event_line(&mut w, "EDGE", target.tag, sc, 0, &u16s, &u16s, &ns_f, true, false, false, None);
            }
        }

        ffi::OVERRIDE_SOURCE.with(|o| o.set(ptr::null_mut()));
        let rc_after = unsafe { CFGetRetainCount(found.src as *const c_void) };
        assert_eq!(rc_before, rc_after, "layout {} retain count leaked: {rc_before} -> {rc_after}", target.tag);
        writeln!(w, "RETAIN_OK\t{}\t{rc_before}\t{rc_after}", target.tag).unwrap();
    }

    // Print installed IDs to stderr if any target was skipped to aid debugging.
    if loaded_count < TARGET_LAYOUTS.len() {
        eprintln!("Loaded {loaded_count}/{} target layouts. Available layouts with UnicodeKeyLayoutData:", TARGET_LAYOUTS.len());
        for l in &installed {
            eprintln!("  {}\t{}", l.id, l.name);
        }
    }

    unsafe { CFRelease(arr as *const c_void) };
    w.flush().unwrap();
}
