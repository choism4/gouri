#![allow(dead_code, unused_imports, unused_unsafe, non_snake_case, unexpected_cfgs)]

#[macro_use]
extern crate bitflags;
#[macro_use]
extern crate log;

use std::{
    env,
    fs::File,
    io::{BufWriter, Write},
    mem,
    path::PathBuf,
};

use windows::{
    core::PCWSTR,
    Win32::{
        Foundation::{HINSTANCE, HWND, LPARAM, LRESULT, WPARAM},
        System::LibraryLoader::GetModuleHandleW,
        UI::{
            Input::KeyboardAndMouse::{
                ActivateKeyboardLayout, GetAsyncKeyState, GetKeyState, GetKeyboardLayout,
                GetKeyboardLayoutList, GetKeyboardState, LoadKeyboardLayoutW, MapVirtualKeyExW,
                SetKeyboardState, ToUnicodeEx, UnloadKeyboardLayout, ACTIVATE_KEYBOARD_LAYOUT_FLAGS,
                HKL, MAPVK_VK_TO_VSC_EX, MAPVK_VSC_TO_VK_EX, VIRTUAL_KEY,
                VK_ADD, VK_CAPITAL, VK_CONTROL, VK_DECIMAL, VK_DIVIDE, VK_F4, VK_LCONTROL,
                VK_LMENU, VK_LSHIFT, VK_MENU, VK_MULTIPLY, VK_NUMLOCK, VK_NUMPAD0, VK_NUMPAD1,
                VK_NUMPAD2, VK_NUMPAD3, VK_NUMPAD4, VK_NUMPAD5, VK_NUMPAD6, VK_NUMPAD7,
                VK_NUMPAD8, VK_NUMPAD9, VK_OEM_3, VK_OEM_4, VK_PAUSE, VK_RCONTROL, VK_RETURN,
                VK_RMENU, VK_RSHIFT, VK_SCROLL, VK_SEPARATOR, VK_SHIFT, VK_SUBTRACT,
            },
            WindowsAndMessaging::{
                CreateWindowExW, DefWindowProcW, DestroyWindow, PeekMessageW, PostMessageW,
                RegisterClassExW, HWND_MESSAGE, MSG, PM_NOREMOVE, PM_REMOVE, WINDOW_EX_STYLE,
                WINDOW_STYLE, WM_CHAR, WM_DEADCHAR, WM_KEYDOWN, WM_KEYFIRST, WM_KEYLAST,
                WM_KEYUP, WM_KILLFOCUS, WM_SETFOCUS, WM_SYSCHAR, WM_SYSDEADCHAR, WM_SYSKEYDOWN,
                WM_SYSKEYUP, WNDCLASSEXW,
            },
        },
    },
};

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
            use windows::Win32::UI::Input::KeyboardAndMouse::HKL;
            #[allow(non_snake_case)]
            #[inline]
            pub fn PRIMARYLANGID(hkl: HKL) -> u32 {
                ((hkl.0 as usize) & 0x3FF) as u32
            }
        }

        pub mod event_loop {
            use windows::Win32::Foundation::LRESULT;
            #[derive(Debug, Clone, Copy, PartialEq, Eq)]
            pub enum ProcResult {
                DefWindowProc,
                Value(LRESULT),
            }
        }

        include!(concat!(env!("OUT_DIR"), "/platform_mods.rs"));
    }

    pub use self::platform::keycode::{keycode_from_scancode, keycode_to_scancode};

    #[derive(Debug, Clone, Eq, PartialEq, Hash)]
    pub struct KeyEventExtra {
        pub text_with_all_modifiers: Option<&'static str>,
        pub key_without_modifiers: crate::keyboard::Key<'static>,
    }
}

use crate::{
    keyboard::{Key, KeyCode, KeyLocation, NativeKeyCode},
    platform_impl::platform::{
        event_loop::ProcResult,
        keyboard::KeyEventBuilder,
        keyboard_layout::{WindowsModifiers, LAYOUT_CACHE},
        keycode::{keycode_from_scancode, keycode_to_scancode},
    },
};

const TARGET_LAYOUTS: &[(&str, &str)] = &[
    ("us", "00000409"),
    ("uk", "00000809"),
    ("de", "00000407"),
    ("fr", "0000040C"),
    ("es", "0000040A"),
    ("pl", "00000415"),
    ("trq", "0000041F"),
    ("ru", "00000419"),
    ("el", "00000408"),
    ("ar", "00000401"),
    ("he", "0000040D"),
    ("ko", "00000412"),
    ("ja", "00000411"),
    ("de_ch", "00000807"),
    ("us_intl", "00020409"),
    ("ca_multi", "00011009"),
];

const NUMPAD_VKEYS: [u16; 16] = [
    VK_NUMPAD0.0, VK_NUMPAD1.0, VK_NUMPAD2.0, VK_NUMPAD3.0, VK_NUMPAD4.0, VK_NUMPAD5.0,
    VK_NUMPAD6.0, VK_NUMPAD7.0, VK_NUMPAD8.0, VK_NUMPAD9.0, VK_MULTIPLY.0, VK_ADD.0,
    VK_SEPARATOR.0, VK_SUBTRACT.0, VK_DECIMAL.0, VK_DIVIDE.0,
];

struct LoadedLayouts {
    original: HKL,
    loaded_to_unload: Vec<HKL>,
}

impl LoadedLayouts {
    fn new() -> Self {
        let original = unsafe { GetKeyboardLayout(0) };
        Self {
            original,
            loaded_to_unload: Vec::new(),
        }
    }

    fn existing_hkls() -> Vec<HKL> {
        unsafe {
            let n = GetKeyboardLayoutList(None);
            if n <= 0 {
                return Vec::new();
            }
            let mut v = vec![HKL::default(); n as usize];
            let got = GetKeyboardLayoutList(Some(&mut v));
            v.truncate(got.max(0) as usize);
            v
        }
    }

    fn load_klid(&mut self, klid: &str) -> Option<HKL> {
        let before = Self::existing_hkls();
        let wide: Vec<u16> = klid.encode_utf16().chain(std::iter::once(0)).collect();
        // KLF_NOTELLSHELL = 0x00000080: avoid notifying shell / global activation.
        const KLF_NOTELLSHELL: u32 = 0x0000_0080;
        let hkl = unsafe { LoadKeyboardLayoutW(PCWSTR(wide.as_ptr()), ACTIVATE_KEYBOARD_LAYOUT_FLAGS(KLF_NOTELLSHELL)) }.ok()?;
        if hkl.0.is_null() {
            return None;
        }
        if !before.iter().any(|x| x.0 == hkl.0) && !self.loaded_to_unload.iter().any(|x| x.0 == hkl.0) {
            self.loaded_to_unload.push(hkl);
        }
        Some(hkl)
    }
}

impl Drop for LoadedLayouts {
    fn drop(&mut self) {
        unsafe {
            let _ = ActivateKeyboardLayout(self.original, ACTIVATE_KEYBOARD_LAYOUT_FLAGS(0));
            for hkl in self.loaded_to_unload.drain(..) {
                if hkl.0 != self.original.0 {
                    let _ = UnloadKeyboardLayout(hkl);
                }
            }
        }
    }
}

fn fmt_keycode(k: &KeyCode) -> String {
    match k {
        KeyCode::Unidentified(NativeKeyCode::Windows(c)) => format!("Unidentified:Windows({c})"),
        KeyCode::Unidentified(NativeKeyCode::MacOS(c)) => format!("Unidentified:MacOS({c})"),
        KeyCode::Unidentified(NativeKeyCode::Gtk(c)) => format!("Unidentified:Gtk({c})"),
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

fn fmt_key(k: &Key<'_>) -> (String, String, String) {
    // Returns (logical_key, dead_key, text)
    let text = k.to_text().map(esc).unwrap_or_else(|| "NONE".to_string());
    match k {
        Key::Character(s) => (format!("Char({})", esc(s)), "NONE".to_string(), text),
        Key::Dead(Some(c)) => {
            let cs = c.to_string();
            (format!("Dead({})", esc(&cs)), esc(&cs), text)
        }
        Key::Dead(None) => ("Dead(NONE)".to_string(), "EMPTY".to_string(), text),
        Key::Unidentified(NativeKeyCode::Windows(sc)) => {
            (format!("Unidentified:Windows({sc})"), "NONE".to_string(), text)
        }
        Key::Unidentified(NativeKeyCode::Unidentified) => {
            ("Unidentified:Unidentified".to_string(), "NONE".to_string(), text)
        }
        Key::Unidentified(other) => (format!("Unidentified:{other:?}"), "NONE".to_string(), text),
        other => (format!("Named:{other:?}"), "NONE".to_string(), text),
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

fn hex_u16s(slice: &[u16]) -> String {
    let mut s = String::with_capacity(slice.len() * 4);
    for (i, u) in slice.iter().enumerate() {
        if i > 0 {
            s.push(',');
        }
        s.push_str(&format!("{u:04x}"));
    }
    s
}

fn hex_bytes(slice: &[u8]) -> String {
    let mut s = String::with_capacity(slice.len() * 2);
    for b in slice {
        s.push_str(&format!("{b:02x}"));
    }
    s
}

fn make_lparam(sc: u8, extended: bool, prev_down: bool, trans_up: bool) -> LPARAM {
    let mut v: isize = (sc as isize) << 16;
    if extended {
        v |= 1 << 24;
    }
    if prev_down {
        v |= 1 << 30;
    }
    if trans_up {
        v |= 1 << 31;
    }
    LPARAM(v)
}

fn run_layout_mode(out_path: &PathBuf) {
    let file = File::create(out_path).expect("create layouts output");
    let mut w = BufWriter::new(file);
    let mut loader = LoadedLayouts::new();

    // 1. Keycode <-> scancode table across all 0x0000..=0x00FF and 0xE000..=0xE0FF.
    for base in [0x0000u32, 0xE000u32] {
        for lo in 0..=0xFFu32 {
            let sc = base | lo;
            let kc = keycode_from_scancode(sc);
            writeln!(w, "SC\t{sc:#06x}\t{}", fmt_keycode(&kc)).unwrap();
        }
    }

    // 2. Load each target layout without global shell activation, record OS tables and tao output.
    for &(name, klid) in TARGET_LAYOUTS {
        let hkl = loader
            .load_klid(klid)
            .unwrap_or_else(|| panic!("failed to load required layout {name} ({klid})"));
        unsafe {
            let _ = ActivateKeyboardLayout(hkl, ACTIVATE_KEYBOARD_LAYOUT_FLAGS(0));
        }
        let hkl_val = hkl.0 as usize;

        // Record MapVirtualKeyExW tables (VK->SC and SC->VK).
        for vk in 0u16..256 {
            let sc = unsafe { MapVirtualKeyExW(vk as u32, MAPVK_VK_TO_VSC_EX, Some(hkl)) };
            if sc != 0 {
                writeln!(w, "MAP\t{klid}\t{vk}\t{sc:#06x}").unwrap();
            }
        }
        for base in [0x0000u32, 0xE000u32] {
            for lo in 0..=0xFFu32 {
                let sc = base | lo;
                let vk = unsafe { MapVirtualKeyExW(sc, MAPVK_VSC_TO_VK_EX, Some(hkl)) };
                if vk != 0 {
                    writeln!(w, "SMAP\t{klid}\t{sc:#06x}\t{vk}").unwrap();
                }
            }
        }

        // Record raw ToUnicodeEx responses for every modifier (0..15) and mapped VK (plus numpad VKs).
        let mut dead_uni_count = 0usize;
        let mut ligature_uni_count = 0usize;
        let mut ks = [0u8; 256];
        for mod_bits in 0u8..16 {
            let mods = WindowsModifiers::from_bits_truncate(mod_bits);
            mods.apply_to_kbd_state(&mut ks);
            for vk in 0u16..256 {
                let sc = unsafe { MapVirtualKeyExW(vk as u32, MAPVK_VK_TO_VSC_EX, Some(hkl)) };
                if sc == 0 && !NUMPAD_VKEYS.contains(&vk) {
                    continue;
                }
                let mut buf = [0u16; 8];
                let len1 = unsafe { ToUnicodeEx(vk as u32, sc, &ks, &mut buf, 0, Some(hkl)) };
                if len1 < 0 {
                    dead_uni_count += 1;
                    let mut buf2 = [0u16; 8];
                    let len2 = unsafe { ToUnicodeEx(vk as u32, sc, &ks, &mut buf2, 0, Some(hkl)) };
                    let h = if len2 > 0 {
                        hex_u16s(&buf2[..(len2 as usize).min(buf2.len())])
                    } else {
                        String::new()
                    };
                    // Drain any lingering dead-key state before the next key probe.
                    if len2 < 0 {
                        let zero = [0u8; 256];
                        let mut drain = [0u16; 8];
                        let _ = unsafe { ToUnicodeEx(0x20, 0x39, &zero, &mut drain, 0, Some(hkl)) };
                    }
                    writeln!(w, "UNI\t{klid}\t{mod_bits}\t{vk}\t{sc:#06x}\t{len1}\t{len2}\t{h}").unwrap();
                } else {
                    if len1 > 1 {
                        ligature_uni_count += 1;
                    }
                    let h = if len1 > 0 {
                        hex_u16s(&buf[..(len1 as usize).min(buf.len())])
                    } else {
                        String::new()
                    };
                    writeln!(w, "UNI\t{klid}\t{mod_bits}\t{vk}\t{sc:#06x}\t{len1}\t0\t{h}").unwrap();
                }
            }
        }
        writeln!(w, "LAYOUT_STATS\t{klid}\tdead={dead_uni_count}\tligature={ligature_uni_count}").unwrap();

        // Compute tao's own LayoutCache output for this real layout.
        // Drain any lingering dead key first before prepare_layout runs.
        unsafe {
            let zero = [0u8; 256];
            let mut tmp = [0u16; 8];
            let _ = ToUnicodeEx(0x20, 0x39, &zero, &mut tmp, 0, Some(hkl));
        }
        let mut cache = LAYOUT_CACHE.lock();
        cache.layouts.clear();
        let (got_hkl, layout) = cache.get_current_layout();
        assert_eq!(got_hkl.0, hkl.0, "ActivateKeyboardLayout did not switch thread layout for {klid}");
        let layout_ptr = layout as *const _;
        let (got_hkl2, layout2) = cache.get_current_layout();
        assert_eq!(got_hkl2.0, got_hkl.0, "same-layout reuse returned different HKL for {klid}");
        assert_eq!(layout2 as *const _, layout_ptr, "same-layout reuse did not return cached entry for {klid}");
        let (_, layout) = cache.get_current_layout();
        writeln!(w, "LAYOUT_META\t{name}\t{klid}\t{hkl_val:#x}\t{}", layout.has_alt_graph).unwrap();

        // Record keycode_to_scancode for key Korean/non-Korean difference.
        for kc in [KeyCode::Lang1, KeyCode::Lang2] {
            match keycode_to_scancode(kc) {
                Some(sc) => writeln!(w, "KCTS\t{klid}\t{}\t{sc:#06x}", fmt_keycode(&kc)).unwrap(),
                None => writeln!(w, "KCTS\t{klid}\t{}\tNONE", fmt_keycode(&kc)).unwrap(),
            }
        }

        // Query every mapped VK (and numpad VKs) with every modifier (0..15) and NumLock (0..1).
        for vk in 0u16..256 {
            let sc_raw = unsafe { MapVirtualKeyExW(vk as u32, MAPVK_VK_TO_VSC_EX, Some(hkl)) };
            if sc_raw == 0 && !NUMPAD_VKEYS.contains(&vk) {
                continue;
            }
            let sc = sc_raw as u16;
            let ext = if (sc & 0xE000) == 0xE000 { 1 } else { 0 };
            let kc = keycode_from_scancode(sc as u32);
            for mod_bits in 0u8..16 {
                let mods = WindowsModifiers::from_bits_truncate(mod_bits);
                for numlock in [false, true] {
                    let key = layout.get_key(mods, numlock, VIRTUAL_KEY(vk), sc, kc);
                    let (lk, dk, txt) = fmt_key(&key);
                    writeln!(
                        w,
                        "KEY\t{klid}\t{vk}\t{sc:#06x}\t{ext}\t{mod_bits}\t{}\t{}\t{lk}\t{dk}\t{txt}",
                        u8::from(numlock),
                        fmt_keycode(&kc)
                    )
                    .unwrap();
                }
            }
        }
        drop(cache);
    }
    w.flush().unwrap();
}

unsafe extern "system" fn msg_only_wndproc(hwnd: HWND, msg: u32, wparam: WPARAM, lparam: LPARAM) -> LRESULT {
    DefWindowProcW(hwnd, msg, wparam, lparam)
}

fn create_message_only_window() -> HWND {
    let class_name: Vec<u16> = "TaoW6CompareMsgOnly\0".encode_utf16().collect();
    let hinst: HINSTANCE = unsafe { GetModuleHandleW(None).unwrap().into() };
    let cls = WNDCLASSEXW {
        cbSize: mem::size_of::<WNDCLASSEXW>() as u32,
        lpfnWndProc: Some(msg_only_wndproc),
        hInstance: hinst,
        lpszClassName: PCWSTR(class_name.as_ptr()),
        ..Default::default()
    };
    unsafe {
        let _ = RegisterClassExW(&cls);
        CreateWindowExW(
            WINDOW_EX_STYLE(0),
            PCWSTR(class_name.as_ptr()),
            PCWSTR::null(),
            WINDOW_STYLE(0),
            0,
            0,
            0,
            0,
            Some(HWND_MESSAGE),
            None,
            Some(hinst),
            None,
        )
        .expect("CreateWindowExW HWND_MESSAGE failed")
    }
}

struct MsgStep {
    msg: u32,
    wparam: usize,
    lparam: isize,
}

struct Seq {
    id: &'static str,
    klid: &'static str,
    kbd_state: [u8; 256],
    steps: Vec<MsgStep>,
}

fn build_sequences() -> Vec<Seq> {
    let mut seqs = Vec::new();

    // 1. Normal press + repeat + char + release (US).
    seqs.push(Seq {
        id: "us_press_repeat_release",
        klid: "00000409",
        kbd_state: [0; 256],
        steps: vec![
            MsgStep { msg: WM_KEYDOWN, wparam: b'A' as usize, lparam: make_lparam(0x1E, false, false, false).0 },
            MsgStep { msg: WM_CHAR, wparam: b'a' as usize, lparam: 0 },
            MsgStep { msg: WM_KEYDOWN, wparam: b'A' as usize, lparam: make_lparam(0x1E, false, true, false).0 },
            MsgStep { msg: WM_CHAR, wparam: b'a' as usize, lparam: 0 },
            MsgStep { msg: WM_KEYUP, wparam: b'A' as usize, lparam: make_lparam(0x1E, false, true, true).0 },
        ],
    });

    // 2. Dead key then combining letter (German ^ + e -> ê).
    seqs.push(Seq {
        id: "de_dead_combine",
        klid: "00000407",
        kbd_state: [0; 256],
        steps: vec![
            MsgStep { msg: WM_KEYDOWN, wparam: VK_OEM_3.0 as usize, lparam: make_lparam(0x29, false, false, false).0 },
            MsgStep { msg: WM_DEADCHAR, wparam: '^' as usize, lparam: 0 },
            MsgStep { msg: WM_KEYDOWN, wparam: b'E' as usize, lparam: make_lparam(0x12, false, false, false).0 },
            MsgStep { msg: WM_CHAR, wparam: 'ê' as usize, lparam: 0 },
            MsgStep { msg: WM_KEYUP, wparam: b'E' as usize, lparam: make_lparam(0x12, false, true, true).0 },
        ],
    });

    // 3. Dead key then non-combining letter (French ^ + x -> ^x, 2 graphemes fallback).
    seqs.push(Seq {
        id: "fr_dead_uncombined",
        klid: "0000040C",
        kbd_state: [0; 256],
        steps: vec![
            MsgStep { msg: WM_KEYDOWN, wparam: VK_OEM_4.0 as usize, lparam: make_lparam(0x1A, false, false, false).0 },
            MsgStep { msg: WM_DEADCHAR, wparam: '^' as usize, lparam: 0 },
            MsgStep { msg: WM_KEYDOWN, wparam: b'X' as usize, lparam: make_lparam(0x2D, false, false, false).0 },
            MsgStep { msg: WM_CHAR, wparam: '^' as usize, lparam: 0 },
            MsgStep { msg: WM_CHAR, wparam: 'x' as usize, lparam: 0 },
            MsgStep { msg: WM_KEYUP, wparam: b'X' as usize, lparam: make_lparam(0x2D, false, true, true).0 },
        ],
    });

    // 4. AltGr fake Ctrl suppression + Q -> @ on German.
    let mut de_altgr = [0u8; 256];
    de_altgr[VK_CONTROL.0 as usize] = 0x80;
    de_altgr[VK_MENU.0 as usize] = 0x80;
    de_altgr[VK_RMENU.0 as usize] = 0x80;
    seqs.push(Seq {
        id: "de_altgr_q",
        klid: "00000407",
        kbd_state: de_altgr,
        steps: vec![
            MsgStep { msg: WM_KEYDOWN, wparam: VK_CONTROL.0 as usize, lparam: make_lparam(0x1D, false, false, false).0 },
            MsgStep { msg: WM_KEYDOWN, wparam: VK_RMENU.0 as usize, lparam: make_lparam(0x38, true, false, false).0 },
            MsgStep { msg: WM_KEYDOWN, wparam: b'Q' as usize, lparam: make_lparam(0x10, false, false, false).0 },
            MsgStep { msg: WM_CHAR, wparam: '@' as usize, lparam: 0 },
            MsgStep { msg: WM_KEYUP, wparam: VK_CONTROL.0 as usize, lparam: make_lparam(0x1D, false, true, true).0 },
            MsgStep { msg: WM_KEYUP, wparam: VK_RMENU.0 as usize, lparam: make_lparam(0x38, true, true, true).0 },
        ],
    });

    // 5. Numpad NumLock ON vs OFF + extended Enter + NumpadDivide.
    let mut nl_on = [0u8; 256];
    nl_on[VK_NUMLOCK.0 as usize] = 0x01;
    seqs.push(Seq {
        id: "us_numpad_on",
        klid: "00000409",
        kbd_state: nl_on,
        steps: vec![
            MsgStep { msg: WM_KEYDOWN, wparam: VK_NUMPAD1.0 as usize, lparam: make_lparam(0x4F, false, false, false).0 },
            MsgStep { msg: WM_CHAR, wparam: '1' as usize, lparam: 0 },
            MsgStep { msg: WM_KEYDOWN, wparam: VK_DECIMAL.0 as usize, lparam: make_lparam(0x53, false, false, false).0 },
            MsgStep { msg: WM_CHAR, wparam: '.' as usize, lparam: 0 },
            MsgStep { msg: WM_KEYDOWN, wparam: VK_DIVIDE.0 as usize, lparam: make_lparam(0x35, true, false, false).0 },
            MsgStep { msg: WM_CHAR, wparam: '/' as usize, lparam: 0 },
            MsgStep { msg: WM_KEYDOWN, wparam: VK_RETURN.0 as usize, lparam: make_lparam(0x1C, true, false, false).0 },
        ],
    });
    seqs.push(Seq {
        id: "de_numpad_decimal_off",
        klid: "00000407",
        kbd_state: [0; 256],
        steps: vec![
            MsgStep { msg: WM_KEYDOWN, wparam: VK_DECIMAL.0 as usize, lparam: make_lparam(0x53, false, false, false).0 },
            MsgStep { msg: WM_KEYUP, wparam: VK_DECIMAL.0 as usize, lparam: make_lparam(0x53, false, true, true).0 },
        ],
    });

    // 6. Alt code sequence (Alt down, numpad 6, 5, Alt up -> 'A' via WM_SYSCHAR/WM_CHAR).
    let mut alt_down = [0u8; 256];
    alt_down[VK_MENU.0 as usize] = 0x80;
    alt_down[VK_LMENU.0 as usize] = 0x80;
    seqs.push(Seq {
        id: "us_alt_code_65",
        klid: "00000409",
        kbd_state: alt_down,
        steps: vec![
            MsgStep { msg: WM_SYSKEYDOWN, wparam: VK_MENU.0 as usize, lparam: make_lparam(0x38, false, false, false).0 },
            MsgStep { msg: WM_SYSKEYDOWN, wparam: VK_NUMPAD6.0 as usize, lparam: make_lparam(0x4D, false, false, false).0 },
            MsgStep { msg: WM_SYSKEYDOWN, wparam: VK_NUMPAD5.0 as usize, lparam: make_lparam(0x4C, false, false, false).0 },
            MsgStep { msg: WM_KEYUP, wparam: VK_MENU.0 as usize, lparam: make_lparam(0x38, false, true, true).0 },
            MsgStep { msg: WM_CHAR, wparam: b'A' as usize, lparam: 0 },
        ],
    });

    // 7. Surrogate pair & UTF-32 char & stray IME WM_CHAR.
    seqs.push(Seq {
        id: "us_surrogate_and_stray",
        klid: "00000409",
        kbd_state: [0; 256],
        steps: vec![
            MsgStep { msg: WM_CHAR, wparam: b'z' as usize, lparam: 0 }, // stray IME char
            MsgStep { msg: WM_KEYDOWN, wparam: b'A' as usize, lparam: make_lparam(0x1E, false, false, false).0 },
            MsgStep { msg: WM_CHAR, wparam: 0xD83D, lparam: 0 },
            MsgStep { msg: WM_CHAR, wparam: 0xDE00, lparam: 0 },
            MsgStep { msg: WM_KEYDOWN, wparam: b'A' as usize, lparam: make_lparam(0x1E, false, false, false).0 },
            MsgStep { msg: WM_CHAR, wparam: 0x1F680, lparam: 0 },
        ],
    });

    // 8. Ctrl+A, Ctrl+NumLock, Ctrl+Pause, Alt+F4.
    let mut ctrl_down = [0u8; 256];
    ctrl_down[VK_CONTROL.0 as usize] = 0x80;
    ctrl_down[VK_LCONTROL.0 as usize] = 0x80;
    seqs.push(Seq {
        id: "us_ctrl_combos",
        klid: "00000409",
        kbd_state: ctrl_down,
        steps: vec![
            MsgStep { msg: WM_KEYDOWN, wparam: b'A' as usize, lparam: make_lparam(0x1E, false, false, false).0 },
            MsgStep { msg: WM_CHAR, wparam: 0x01, lparam: 0 },
            MsgStep { msg: WM_KEYDOWN, wparam: VK_PAUSE.0 as usize, lparam: make_lparam(0x45, true, false, false).0 },
            MsgStep { msg: WM_KEYDOWN, wparam: VK_PAUSE.0 as usize, lparam: make_lparam(0x45, false, false, false).0 },
            MsgStep { msg: WM_SYSKEYDOWN, wparam: VK_F4.0 as usize, lparam: make_lparam(0x3E, false, false, false).0 },
        ],
    });

    // 9. Focus change (WM_KILLFOCUS with held keys; WM_SETFOCUS with recorded async state).
    let mut held = [0u8; 256];
    held[VK_CAPITAL.0 as usize] = 0x81;
    held[VK_LSHIFT.0 as usize] = 0x80;
    held[b'A' as usize] = 0x80;
    seqs.push(Seq {
        id: "us_focus_held_keys",
        klid: "00000409",
        kbd_state: held,
        steps: vec![
            MsgStep { msg: WM_KILLFOCUS, wparam: 0, lparam: 0 },
            MsgStep { msg: WM_SETFOCUS, wparam: 0, lparam: 0 },
        ],
    });

    // 10. Korean & Japanese special keys.
    seqs.push(Seq {
        id: "ko_hangul_hanja",
        klid: "00000412",
        kbd_state: [0; 256],
        steps: vec![
            MsgStep { msg: WM_KEYDOWN, wparam: 0x15, lparam: make_lparam(0xF2, true, false, false).0 },
            MsgStep { msg: WM_KEYDOWN, wparam: 0x19, lparam: make_lparam(0xF1, true, false, false).0 },
        ],
    });
    seqs.push(Seq {
        id: "ja_kana_kanji",
        klid: "00000411",
        kbd_state: [0; 256],
        steps: vec![
            MsgStep { msg: WM_KEYDOWN, wparam: 0x15, lparam: make_lparam(0x72, false, false, false).0 },
            MsgStep { msg: WM_KEYDOWN, wparam: 0x19, lparam: make_lparam(0x71, false, false, false).0 },
        ],
    });

    // 11. Extended grapheme clusters from PR 163 review: thumbs-up skin tone & a+ZWJ+b.
    seqs.push(Seq {
        id: "us_grapheme_emoji_and_zwj",
        klid: "00000409",
        kbd_state: [0; 256],
        steps: vec![
            MsgStep { msg: WM_KEYDOWN, wparam: b'A' as usize, lparam: make_lparam(0x1E, false, false, false).0 },
            MsgStep { msg: WM_CHAR, wparam: 0xD83D, lparam: 0 },
            MsgStep { msg: WM_CHAR, wparam: 0xDC4D, lparam: 0 },
            MsgStep { msg: WM_CHAR, wparam: 0xD83C, lparam: 0 },
            MsgStep { msg: WM_CHAR, wparam: 0xDFFD, lparam: 0 },
            MsgStep { msg: WM_KEYDOWN, wparam: b'A' as usize, lparam: make_lparam(0x1E, false, false, false).0 },
            MsgStep { msg: WM_CHAR, wparam: b'a' as usize, lparam: 0 },
            MsgStep { msg: WM_CHAR, wparam: 0x200D, lparam: 0 },
            MsgStep { msg: WM_CHAR, wparam: b'b' as usize, lparam: 0 },
        ],
    });

    // 12. System key messages (normal WM_SYSKEYDOWN, WM_SYSCHAR, WM_SYSDEADCHAR, WM_SYSKEYUP).
    seqs.push(Seq {
        id: "de_syskey_sequence",
        klid: "00000407",
        kbd_state: alt_down,
        steps: vec![
            MsgStep { msg: WM_SYSKEYDOWN, wparam: b'A' as usize, lparam: make_lparam(0x1E, false, false, false).0 },
            MsgStep { msg: WM_SYSCHAR, wparam: b'a' as usize, lparam: 0 },
            MsgStep { msg: WM_SYSKEYUP, wparam: b'A' as usize, lparam: make_lparam(0x1E, false, true, true).0 },
            MsgStep { msg: WM_SYSKEYDOWN, wparam: VK_OEM_3.0 as usize, lparam: make_lparam(0x29, false, false, false).0 },
            MsgStep { msg: WM_SYSDEADCHAR, wparam: '^' as usize, lparam: 0 },
        ],
    });

    seqs
}

fn run_messages_mode(out_path: &PathBuf) {
    let file = File::create(out_path).expect("create messages output");
    let mut w = BufWriter::new(file);
    let mut loader = LoadedLayouts::new();
    let hwnd = create_message_only_window();

    let seqs = build_sequences();
    for seq in seqs {
        let hkl = loader
            .load_klid(seq.klid)
            .unwrap_or_else(|| panic!("failed to load layout {} for sequence {}", seq.klid, seq.id));
        unsafe {
            let prev = ActivateKeyboardLayout(hkl, ACTIVATE_KEYBOARD_LAYOUT_FLAGS(0))
                .expect("ActivateKeyboardLayout failed in message mode");
            assert!(!prev.0.is_null(), "ActivateKeyboardLayout returned null for sequence {}", seq.id);
            let active = GetKeyboardLayout(0);
            assert_eq!(active.0, hkl.0, "thread layout did not switch for sequence {}", seq.id);
            SetKeyboardState(&seq.kbd_state).expect("SetKeyboardState failed");
            // Clear any queued messages from prior sequence.
            let mut drain = MSG::default();
            while PeekMessageW(&mut drain, Some(hwnd), 0, 0, PM_REMOVE).as_bool() {}
            // Post the entire sequence into the real HWND_MESSAGE queue.
            for (i, step) in seq.steps.iter().enumerate() {
                PostMessageW(Some(hwnd), step.msg, WPARAM(step.wparam), LPARAM(step.lparam))
                    .unwrap_or_else(|e| panic!("PostMessageW failed for {} step {i}: {e}", seq.id));
            }
        }

        let builder = KeyEventBuilder::default();
        let mut step_idx = 0usize;
        let mut msg = MSG::default();
        while unsafe { PeekMessageW(&mut msg, Some(hwnd), 0, 0, PM_REMOVE) }.as_bool() {
            // Snapshot exact thread kbd state, async state, and next peeked key msg.
            let mut cur_kbd = [0u8; 256];
            let mut cur_async = [0u8; 256];
            unsafe {
                let _ = GetKeyboardState(&mut cur_kbd);
                for vk in 0u16..256 {
                    let down = (GetAsyncKeyState(vk as i32) & (1 << 15)) != 0;
                    if down {
                        cur_async[vk as usize] = 0x80;
                    }
                    if matches!(VIRTUAL_KEY(vk), VK_CAPITAL | VK_NUMLOCK | VK_SCROLL) {
                        if (GetKeyState(vk as i32) & 1) != 0 {
                            cur_async[vk as usize] |= 1;
                        }
                    }
                }
            }
            let mut peeked = MSG::default();
            let has_peek = unsafe { PeekMessageW(&mut peeked, Some(hwnd), WM_KEYFIRST, WM_KEYLAST, PM_NOREMOVE) }.as_bool();
            writeln!(
                w,
                "MSG_IN\t{}\t{step_idx}\t{}\t{}\t{}\t{}\t{}\t{}\t{}\t{}\t{}",
                seq.id,
                seq.klid,
                msg.message,
                msg.wParam.0,
                msg.lParam.0,
                hex_bytes(&cur_kbd),
                hex_bytes(&cur_async),
                u8::from(has_peek),
                if has_peek { peeked.message } else { 0 },
                if has_peek { peeked.lParam.0 } else { 0 },
            )
            .unwrap();

            let mut proc_res = ProcResult::DefWindowProc;
            let events = builder.process_message(hwnd, msg.message, msg.wParam, msg.lParam, &mut proc_res);
            let pr_str = match proc_res {
                ProcResult::DefWindowProc => "DefWindowProc".to_string(),
                ProcResult::Value(v) => format!("Value({})", v.0),
            };
            writeln!(w, "MSG_RES\t{}\t{step_idx}\t{pr_str}\t{}", seq.id, events.len()).unwrap();
            for (ei, ev) in events.iter().enumerate() {
                let (lk, _, _) = fmt_key(&ev.event.logical_key);
                let (kwm, _, _) = fmt_key(&ev.event.platform_specific.key_without_modifiers);
                let txt = ev.event.text.map(esc).unwrap_or_else(|| "NONE".to_string());
                let txt_all = ev.event.platform_specific.text_with_all_modifiers.map(esc).unwrap_or_else(|| "NONE".to_string());
                let state = match ev.event.state {
                    crate::event::ElementState::Pressed => "Pressed",
                    crate::event::ElementState::Released => "Released",
                };
                writeln!(
                    w,
                    "MSG_OUT\t{}\t{step_idx}\t{ei}\t{}\t{lk}\t{}\t{state}\t{}\t{txt}\t{txt_all}\t{kwm}\t{}",
                    seq.id,
                    fmt_keycode(&ev.event.physical_key),
                    fmt_location(ev.event.location),
                    ev.event.repeat,
                    ev.is_synthetic,
                )
                .unwrap();
            }
            step_idx += 1;
        }
    }

    unsafe {
        let _ = DestroyWindow(hwnd);
    }
    w.flush().unwrap();
}

fn main() {
    let mut mode = String::new();
    let mut out = PathBuf::new();
    let mut args = env::args().skip(1);
    while let Some(a) = args.next() {
        match a.as_str() {
            "--mode" => mode = args.next().expect("missing --mode value"),
            "--out" => out = PathBuf::from(args.next().expect("missing --out value")),
            other => panic!("unknown arg: {other}"),
        }
    }
    assert!(!out.as_os_str().is_empty(), "--out is required");
    match mode.as_str() {
        "layout" => run_layout_mode(&out),
        "messages" => run_messages_mode(&out),
        other => panic!("unknown --mode {other:?}"),
    }
}
