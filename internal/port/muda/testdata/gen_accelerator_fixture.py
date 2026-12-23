#!/usr/bin/env python3
# Copyright 2022-2022 Tauri Programme within The Commons Conservancy
# SPDX-License-Identifier: Apache-2.0
# SPDX-License-Identifier: MIT
"""Generate accelerator parsing fixture by compiling muda 0.20.0's accelerator/mod.rs
against keyboard-types 0.8.3 with rustc for macOS, Windows, and Linux semantics.

Usage:
  python3 internal/port/muda/testdata/gen_accelerator_fixture.py \
      <path-to-muda-0.20.0> <path-to-keyboard-types-0.8.3> <workdir>
"""

import json
import pathlib
import re
import subprocess
import sys

TEST_INPUTS = [
    # Empty / whitespace / lone modifiers
    "",
    " ",
    "   ",
    "\t",
    "Alt",
    "Option",
    "Ctrl",
    "Control",
    "Cmd",
    "Command",
    "Super",
    "Meta",
    "Shift",
    "CmdOrCtrl",
    "CmdOrControl",
    "CommandOrCtrl",
    "CommandOrControl",
    "Hyper",
    "Turbo",
    "Hyper+A",
    "Turbo+A",
    # Plus sign edge cases
    "+",
    "++",
    "+++",
    "++++",
    "Ctrl+",
    "Ctrl++",
    "Ctrl+++",
    "Ctrl++++",
    "Shift+Plus",
    "Ctrl+Shift++",
    "+A",
    "++A",
    "Ctrl++A",
    "Ctrl+ +A",
    "Ctrl+ +",
    "Ctrl+ + ",
    "Plus",
    "plus",
    "PLUS",
    # Duplicate modifiers
    "Ctrl+Ctrl+A",
    "Control+Ctrl+A",
    "CmdOrCtrl+Ctrl+A",
    "CmdOrCtrl+Cmd+A",
    "CmdOrCtrl+Command+A",
    "Shift+Shift+Shift+Q",
    "Option+Alt+Space",
    "Super+Meta+Cmd+Command+K",
    "Ctrl+Shift+Ctrl+Shift+Enter",
    # Wrong modifier order / multiple main keys / invalid tokens
    "Shift+KeyQ+Alt",
    "Ctrl+C+Shift",
    "A+B",
    "A+Ctrl",
    "KeyA+KeyB",
    "Foo+A",
    "Ctrl+Bar+A",
    "UnknownKey",
    "Ctrl+Unknown",
    "NumSubstract",
    "Ctrl+NumSubstract",
    "AA",
    "Ctrl+AA",
    "Ctrl+\t",
    "Ctrl+ ",
    " +Ctrl+A",
    "Ctrl+ +Shift+A",
    # Case & whitespace variations
    "ctrl+shift+a",
    "CTRL+SHIFT+A",
    "SHIFT + ALT + KEYQ",
    "  CmdOrCtrl  +  z  ",
    "cTrL+c",
    "\tAlt\t+\tF4\t",
    "option+command+digit0",
    "cmdorctrl+equal",
    "commandorcontrol+minus",
    "cmdorcontrol+shift+keyv",
    "commandorctrl+alt+h",
    "Meta+Control+F",
    "Super+Space",
    # Single letters & Key*
    "a", "A", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m",
    "n", "o", "p", "q", "r", "s", "t", "u", "v", "w", "x", "y", "z",
    "KeyA", "KeyQ", "KeyZ", "keya", "KEYM", "keyx",
    # Digits & Digit*
    "0", "1", "2", "3", "4", "5", "6", "7", "8", "9",
    "Digit0", "Digit1", "Digit5", "Digit9", "digit0",
    # Punctuation
    "-", "=", ",", ".", "/", ";", "'", "`", "[", "]", "\\",
    "Backquote", "Minus", "Equal", "BracketLeft", "BracketRight",
    "Backslash", "Semicolon", "Quote", "Comma", "Period", "Slash",
    "IntlBackslash", "IntlRo", "IntlYen",
    "Ctrl+-", "Ctrl+=", "Ctrl+,", "Ctrl+.", "Ctrl+/", "Ctrl+;",
    "Ctrl+'", "Ctrl+`", "Ctrl+[", "Ctrl+]", "Ctrl+\\",
    # Function keys F1..F35 + invalid
    "F0", "F1", "F2", "F3", "F4", "F5", "F6", "F7", "F8", "F9", "F10",
    "F11", "F12", "F13", "F14", "F15", "F16", "F17", "F18", "F19", "F20",
    "F21", "F22", "F23", "F24", "F25", "F26", "F27", "F28", "F29", "F30",
    "F31", "F32", "F33", "F34", "F35", "F36", "F100",
    "f1", "Ctrl+F12", "Alt+F4", "Shift+F24", "CmdOrCtrl+F35",
    # Navigation & editing
    "Backspace", "Tab", "Enter", "Return", "Space", "Spacebar",
    "Escape", "Esc", "Delete", "Del", "Insert", "Ins",
    "Home", "End", "PageUp", "PageDown",
    "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight",
    "Up", "Down", "Left", "Right",
    "CapsLock", "Capslock", "NumLock", "Numlock", "ScrollLock",
    "PrintScreen", "Pause", "PauseBreak",
    "ContextMenu", "Menu", "Apps",
    # Numpad
    "Num0", "Num1", "Num2", "Num3", "Num4", "Num5", "Num6", "Num7", "Num8", "Num9",
    "Numpad0", "Numpad9",
    "NumAdd", "NumPlus", "NumpadAdd",
    "NumSubtract", "NumpadSubtract",
    "NumMultiply", "NumpadMultiply",
    "NumDivide", "NumpadDivide",
    "NumDecimal", "NumpadDecimal",
    "NumEnter", "NumpadEnter",
    "NumpadEqual", "NumpadComma",
    # Media, audio, browser, launch, lock, misc aliases
    "VolumeUp", "AudioVolumeUp",
    "VolumeDown", "AudioVolumeDown",
    "VolumeMute", "AudioVolumeMute",
    "MediaPlayPause", "MediaStop", "MediaTrackNext", "MediaTrackPrevious",
    "MediaSelect", "LaunchMediaPlayer",
    "LaunchApp1", "LaunchApplication1", "MyComputer",
    "LaunchApp2", "LaunchApplication2", "Calculator",
    "BrowserBack", "BrowserForward", "BrowserRefresh", "BrowserStop",
    "BrowserSearch", "BrowserFavorites", "BrowserHome",
    "MetaLeft", "OSLeft", "MetaRight", "OSRight",
    "SuperLeft", "SuperRight",
    "Convert", "NonConvert", "KanaMode",
    "Lang1", "Lang2", "Lang3", "Lang4", "Lang5",
    "Power", "Sleep", "WakeUp", "Eject",
    # Named keys (KeyAccelerator vs Accelerator differences)
    "Clear", "Copy", "Cut", "Paste", "Undo", "Redo",
    "ZoomIn", "ZoomOut", "Dead", "Compose", "Unidentified",
    "Ctrl+Copy", "Shift+ZoomIn", "Alt+Enter", "CmdOrCtrl+Backspace",
    "Shift+Space", "Ctrl+Escape", "CmdOrCtrl+Tab",
    # Unicode / non-ASCII edge cases (to_uppercase vs to_ascii_uppercase!)
    "µ",
    "Ctrl+µ",
    "é",
    "Ctrl+é",
    "É",
    "ß",
    "Ctrl+ß",
    "€",
    "Ctrl+€",
    "Ctrl+Shift+€",
    "£",
    "Ctrl+£",
    "e\u0301",
    "Ctrl+e\u0301",
    "\u017f",
    "Ctrl+\u017f",
    "\u212a",
    "Ctrl+\u212a",
    "한",
    "Ctrl+한",
    "😀",
    "Ctrl+😀",
    "Ctrl+§",
    "Ctrl+°",
    "?",
    "Ctrl+?",
    "!",
    "Ctrl+!",
    "@",
    "Ctrl+@",
    "\"",
    "Ctrl+\"",
    "Shift+/",
    "Shift+1",
]


def rs_str(s: str) -> str:
    return (
        '"'
        + s.replace("\\", "\\\\")
        .replace('"', '\\"')
        .replace("\n", "\\n")
        .replace("\r", "\\r")
        .replace("\t", "\\t")
        + '"'
    )


def run_for_os(muda_src: pathlib.Path, kt_src: pathlib.Path, workdir: pathlib.Path, sim_macos: bool):
    os_name = "macos" if sim_macos else "non_macos"
    out_dir = workdir / os_name
    out_dir.mkdir(parents=True, exist_ok=True)

    # Patch only target_os = "macos" cfgs in accelerator/mod.rs so we test both
    # macOS and non-macOS (Windows/Linux) branches with real rustc.
    acc_rs = (muda_src / "src" / "accelerator" / "mod.rs").read_text(encoding="utf-8")
    # Remove platform module declarations and unit tests (we only call parse_*).
    acc_rs = acc_rs.split("#[cfg(test)]")[0]
    acc_rs = re.sub(r"#\[derive\(thiserror::Error,\s*Debug,\s*PartialEq,\s*Eq\)\]", "#[derive(Debug, PartialEq, Eq)]", acc_rs)
    acc_rs = re.sub(r"#\[error\([^\n]*\)\]", "", acc_rs)
    acc_rs = re.sub(r"#\[cfg\(all\(\s*any\([^)]*\),\s*feature = \"gtk[34]\"[^)]*\)\)\]\s*pub\(crate\) mod gtk[34]?;", "", acc_rs, flags=re.S)
    acc_rs = re.sub(r"#\[cfg\(target_os = \"macos\"\)\]\s*pub\(crate\) mod macos;", "", acc_rs)
    acc_rs = re.sub(r"#\[cfg\(target_os = \"windows\"\)\]\s*pub\(crate\) mod windows;", "", acc_rs)
    # Force cfg(target_os = "macos") to our simulated OS.
    if sim_macos:
        acc_rs = acc_rs.replace('#[cfg(target_os = "macos")]', '#[cfg(all())]')
        acc_rs = acc_rs.replace('#[cfg(not(target_os = "macos"))]', '#[cfg(any())]')
    else:
        acc_rs = acc_rs.replace('#[cfg(target_os = "macos")]', '#[cfg(any())]')
        acc_rs = acc_rs.replace('#[cfg(not(target_os = "macos"))]', '#[cfg(all())]')
    (out_dir / "accel_mod.rs").write_text(acc_rs, encoding="utf-8")

    # Minimal bitflags macro shim for keyboard-types 0.8.3 (only needs Modifiers).
    # Note: write a tiny standalone keyboard_types crate compiled from real source!
    kt_lib = (kt_src / "src" / "lib.rs").read_text(encoding="utf-8")
    kt_lib = kt_lib.replace("use bitflags::bitflags;", r'''
macro_rules! bitflags {
    (
        $(#[$meta:meta])*
        pub struct $Name:ident : $T:ty {
            $(
                $(#[$cmeta:meta])*
                const $Const:ident = $val:expr;
            )*
        }
    ) => {
        $(#[$meta])*
        pub struct $Name($T);
        impl $Name {
            $(
                $(#[$cmeta])*
                pub const $Const: Self = Self($val);
            )*
            pub const fn empty() -> Self { Self(0) }
            pub const fn bits(self) -> $T { self.0 }
            pub const fn intersects(self, other: Self) -> bool { (self.0 & other.0) != 0 }
            pub const fn contains(self, other: Self) -> bool { (self.0 & other.0) == other.0 }
            pub fn insert(&mut self, other: Self) { self.0 |= other.0; }
            pub fn remove(&mut self, other: Self) { self.0 &= !other.0; }
            pub const fn is_empty(self) -> bool { self.0 == 0 }
            pub const fn union(self, other: Self) -> Self { Self(self.0 | other.0) }
        }
        impl core::ops::BitOr for $Name {
            type Output = Self;
            fn bitor(self, rhs: Self) -> Self { Self(self.0 | rhs.0) }
        }
        impl core::ops::BitOrAssign for $Name {
            fn bitor_assign(&mut self, rhs: Self) { self.0 |= rhs.0; }
        }
        impl core::ops::BitAnd for $Name {
            type Output = Self;
            fn bitand(self, rhs: Self) -> Self { Self(self.0 & rhs.0) }
        }
        impl core::ops::BitXor for $Name {
            type Output = Self;
            fn bitxor(self, rhs: Self) -> Self { Self(self.0 ^ rhs.0) }
        }
        impl core::ops::Not for $Name {
            type Output = Self;
            fn not(self) -> Self { Self(!self.0) }
        }
    };
}
''')
    # Copy keyboard-types src files into out_dir/kt/ and symlink docs for doc comments.
    kt_out = out_dir / "kt"
    kt_out.mkdir(exist_ok=True)
    docs_link = out_dir / "docs"
    if not docs_link.exists():
        docs_link.symlink_to(kt_src / "docs")
    for f in (kt_src / "src").glob("*.rs"):
        text = f.read_text(encoding="utf-8")
        if f.name == "modifiers.rs":
            text = text.replace("bitflags::bitflags!", "bitflags!")
        (kt_out / f.name).write_text(text, encoding="utf-8")
    # Put macro after inner crate attributes/extern crate so modifiers.rs sees it.
    orig_kt_lib = (kt_src / "src" / "lib.rs").read_text(encoding="utf-8")
    anchor = "extern crate alloc;"
    assert anchor in orig_kt_lib
    macro_src = r'''
macro_rules! bitflags {
    (
        $(#[$meta:meta])*
        pub struct $Name:ident : $T:ty {
            $(
                $(#[$cmeta:meta])*
                const $Const:ident = $val:expr;
            )*
        }
    ) => {
        $(#[$meta])*
        pub struct $Name($T);
        impl $Name {
            $(
                $(#[$cmeta])*
                pub const $Const: Self = Self($val);
            )*
            pub const fn empty() -> Self { Self(0) }
            pub const fn bits(self) -> $T { self.0 }
            pub const fn intersects(self, other: Self) -> bool { (self.0 & other.0) != 0 }
            pub const fn contains(self, other: Self) -> bool { (self.0 & other.0) == other.0 }
            pub fn insert(&mut self, other: Self) { self.0 |= other.0; }
            pub fn remove(&mut self, other: Self) { self.0 &= !other.0; }
            pub const fn is_empty(self) -> bool { self.0 == 0 }
            pub const fn union(self, other: Self) -> Self { Self(self.0 | other.0) }
        }
        impl core::ops::BitOr for $Name {
            type Output = Self;
            fn bitor(self, rhs: Self) -> Self { Self(self.0 | rhs.0) }
        }
        impl core::ops::BitOrAssign for $Name {
            fn bitor_assign(&mut self, rhs: Self) { self.0 |= rhs.0; }
        }
        impl core::ops::BitAnd for $Name {
            type Output = Self;
            fn bitand(self, rhs: Self) -> Self { Self(self.0 & rhs.0) }
        }
        impl core::ops::BitAndAssign for $Name {
            fn bitand_assign(&mut self, rhs: Self) { self.0 &= rhs.0; }
        }
        impl core::ops::BitXor for $Name {
            type Output = Self;
            fn bitxor(self, rhs: Self) -> Self { Self(self.0 ^ rhs.0) }
        }
        impl core::ops::Not for $Name {
            type Output = Self;
            fn not(self) -> Self { Self(!self.0) }
        }
    };
}
'''
    (kt_out / "lib.rs").write_text(
        orig_kt_lib.replace(anchor, anchor + "\n" + macro_src, 1),
        encoding="utf-8",
    )

    # Compile keyboard_types rlib
    import os
    rust_env = os.environ.copy()
    rust_env["CARGO_PKG_VERSION"] = "0.8.3"
    kt_rlib = out_dir / "libkeyboard_types.rlib"
    r = subprocess.run(
        ["rustc", "--edition=2021", "--crate-name=keyboard_types", "--crate-type=lib",
         str(kt_out / "lib.rs"), "-o", str(kt_rlib)],
        capture_output=True, text=True, env=rust_env
    )
    if r.returncode != 0:
        raise RuntimeError(f"keyboard_types compile failed:\n{r.stderr}")

    in_array = ",\n".join(f"        {rs_str(s)}" for s in TEST_INPUTS)
    runner = r'''
extern crate keyboard_types;

#[allow(dead_code, unused_imports, unused_variables)]
#[path = "accel_mod.rs"]
mod accelerator;

use accelerator::{Accelerator, AcceleratorParseError, Key, KeyAccelerator};
use std::str::FromStr;

fn jstr(s: &str) -> String {
    let mut out = String::from("\"");
    for c in s.chars() {
        match c {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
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

fn fmt_err(e: &AcceleratorParseError) -> String {
    match e {
        AcceleratorParseError::UnsupportedKey(s) => format!(
            "{{\"kind\":\"UnsupportedKey\",\"msg\":{},\"arg\":{}}}",
            jstr(&format!("Couldn't recognize \"{}\" as a valid key for accelerator, if you feel like it should be, please report this to https://github.com/tauri-apps/muda", s)),
            jstr(s)
        ),
        AcceleratorParseError::EmptyToken(s) => format!(
            "{{\"kind\":\"EmptyToken\",\"msg\":{},\"arg\":{}}}",
            jstr(&format!("Found empty token while parsing accelerator: {}", s)),
            jstr(s)
        ),
        AcceleratorParseError::InvalidFormat(s) => format!(
            "{{\"kind\":\"InvalidFormat\",\"msg\":{},\"arg\":{}}}",
            jstr(&format!("Invalid accelerator format: \"{}\", an accelerator should have the modifiers first and only one main key, for example: \"Shift + Alt + K\"", s)),
            jstr(s)
        ),
    }
}

fn fmt_key(k: &Key) -> String {
    match k {
        Key::Character(s) => format!("{{\"kind\":\"Character\",\"value\":{}}}", jstr(s)),
        Key::Named(n) => format!("{{\"kind\":\"Named\",\"value\":{}}}", jstr(&n.to_string())),
    }
}

fn main() {
    let inputs = [
__IN_ARRAY__
    ];
    println!("[");
    for (i, s) in inputs.iter().enumerate() {
        let comma = if i + 1 < inputs.len() { "," } else { "" };
        let acc = match Accelerator::from_str(s) {
            Ok(a) => format!("{{\"ok\":true,\"mods\":{},\"key\":{}}}", a.mods.bits(), jstr(&a.key.to_string())),
            Err(e) => format!("{{\"ok\":false,\"err\":{}}}", fmt_err(&e)),
        };
        let kacc = match KeyAccelerator::from_str(s) {
            Ok(a) => format!("{{\"ok\":true,\"mods\":{},\"key\":{}}}", a.mods.bits(), fmt_key(&a.key)),
            Err(e) => format!("{{\"ok\":false,\"err\":{}}}", fmt_err(&e)),
        };
        println!("  {{\"input\":{},\"accelerator\":{},\"key_accelerator\":{}}}{}", jstr(s), acc, kacc, comma);
    }
    println!("]");
}
'''.replace("__IN_ARRAY__", in_array)
    runner_rs = out_dir / "runner.rs"
    runner_rs.write_text(runner, encoding="utf-8")
    exe = out_dir / "runner"
    r = subprocess.run(
        ["rustc", "--edition=2021", "--extern", f"keyboard_types={kt_rlib}",
         str(runner_rs), "-o", str(exe)],
        capture_output=True, text=True
    )
    if r.returncode != 0:
        raise RuntimeError(f"runner compile failed ({os_name}):\n{r.stderr[:4000]}")
    out = subprocess.run([str(exe)], capture_output=True, text=True, check=True).stdout
    return json.loads(out)


def main() -> int:
    if len(sys.argv) != 4:
        print("usage: gen_accelerator_fixture.py <muda-0.20.0> <keyboard-types-0.8.3> <workdir>", file=sys.stderr)
        return 2
    muda_src = pathlib.Path(sys.argv[1])
    kt_src = pathlib.Path(sys.argv[2])
    workdir = pathlib.Path(sys.argv[3])
    mac = run_for_os(muda_src, kt_src, workdir, sim_macos=True)
    non_mac = run_for_os(muda_src, kt_src, workdir, sim_macos=False)
    data = {
        "source": "muda 0.20.0 src/accelerator/mod.rs + keyboard-types 0.8.3 (compiled with rustc)",
        "count": len(TEST_INPUTS),
        "macos": mac,
        "windows": non_mac,
        "linux": non_mac,
    }
    dest = pathlib.Path(__file__).resolve().parent / "accelerator_fixture.json"
    dest.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    print(f"wrote {dest}: {len(TEST_INPUTS)} inputs x 3 OSes")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
