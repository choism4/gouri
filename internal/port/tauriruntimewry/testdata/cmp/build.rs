use std::env;
use std::fs;
use std::path::PathBuf;

fn extract_block(src: &str, needle: &str) -> String {
    let start = src.find(needle).unwrap_or_else(|| panic!("cannot find `{needle}`"));
    let mut depth = 0usize;
    let mut started = false;
    let mut end = start;
    for (off, ch) in src[start..].char_indices() {
        if ch == '{' {
            depth += 1;
            started = true;
        } else if ch == '}' {
            depth -= 1;
            if started && depth == 0 {
                end = start + off + 1;
                break;
            }
        }
    }
    src[start..end].to_string()
}

fn main() {
    println!("cargo:rerun-if-env-changed=WV_SRC_DIR");
    println!("cargo:rerun-if-env-changed=TRW_SRC_DIR");
    let manifest_dir = PathBuf::from(env::var("CARGO_MANIFEST_DIR").expect("CARGO_MANIFEST_DIR"));
    let wv_dir = env::var("WV_SRC_DIR")
        .map(PathBuf::from)
        .unwrap_or_else(|_| manifest_dir.join("window-vibrancy-0.8.1"));
    let trw_dir = env::var("TRW_SRC_DIR")
        .map(PathBuf::from)
        .unwrap_or_else(|_| manifest_dir.join("tauri-runtime-wry-2.12.5"));

    let out_dir = PathBuf::from(env::var("OUT_DIR").expect("OUT_DIR"));
    let mac_mod = wv_dir
        .canonicalize()
        .unwrap_or_else(|e| {
            panic!(
                "cannot find unpacked window-vibrancy 0.8.1 at {}: {e} (set WV_SRC_DIR)",
                wv_dir.display()
            )
        })
        .join("src")
        .join("macos")
        .join("mod.rs");
    let dialog_win = trw_dir
        .canonicalize()
        .unwrap_or_else(|e| {
            panic!(
                "cannot find unpacked tauri-runtime-wry 2.12.5 at {}: {e} (set TRW_SRC_DIR)",
                trw_dir.display()
            )
        })
        .join("src")
        .join("dialog")
        .join("windows.rs");

    let wv_src = fs::read_to_string(&mac_mod).expect("read window-vibrancy src/macos/mod.rs");
    let mut enums = String::from("#![allow(deprecated, dead_code)]\n");
    enums.push_str("#[repr(u64)]\n#[derive(Clone, Copy, Debug, PartialEq)]\n");
    enums.push_str(&extract_block(&wv_src, "pub enum NSVisualEffectMaterial {"));
    enums.push('\n');
    enums.push_str("#[repr(u64)]\n#[derive(Clone, Copy, Debug, PartialEq)]\n");
    enums.push_str(&extract_block(&wv_src, "pub enum NSVisualEffectState {"));
    enums.push('\n');
    enums.push_str("#[repr(u64)]\n#[derive(Clone, Copy, Debug, PartialEq)]\n");
    enums.push_str(&extract_block(&wv_src, "pub enum NSGlassEffectViewStyle {"));
    enums.push('\n');
    let enums_path = out_dir.join("wv_enums.rs");
    fs::write(&enums_path, enums).expect("write wv_enums.rs");

    let trw_src = fs::read_to_string(&dialog_win).expect("read dialog/windows.rs");
    fs::write(
        out_dir.join("remove_hyperlink.rs"),
        extract_block(&trw_src, "fn remove_hyperlink("),
    )
    .expect("write remove_hyperlink.rs");

    let generated = format!("#[path = {enums_path:?}]\npub mod wv_macos;\n");
    fs::write(out_dir.join("upstream_mounts.rs"), generated).expect("write upstream_mounts.rs");
}
