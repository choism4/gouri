use std::env;
use std::fs;
use std::path::PathBuf;

fn main() {
    println!("cargo:rerun-if-env-changed=TAURI_SRC_DIR");
    let manifest_dir = PathBuf::from(env::var("CARGO_MANIFEST_DIR").expect("CARGO_MANIFEST_DIR"));
    let tauri_dir = env::var("TAURI_SRC_DIR")
        .map(PathBuf::from)
        .unwrap_or_else(|_| manifest_dir.join("..").join("..").join("tauri-2.12.7"));
    let tauri_dir = tauri_dir
        .canonicalize()
        .unwrap_or_else(|e| panic!("cannot find unpacked tauri 2.12.7 at {}: {e} (set TAURI_SRC_DIR)", tauri_dir.display()));

    let fmt_cb = tauri_dir.join("src").join("ipc").join("format_callback.rs");
    let proto_mod = tauri_dir.join("src").join("protocol").join("mod.rs");
    assert!(fmt_cb.is_file(), "missing {}", fmt_cb.display());
    assert!(proto_mod.is_file(), "missing {}", proto_mod.display());

    let out_dir = PathBuf::from(env::var("OUT_DIR").expect("OUT_DIR"));
    let generated = format!(
        "pub mod ipc {{\n\
             #[derive(Debug, Clone, Copy, PartialEq, Eq)]\n\
             pub struct CallbackFn(pub u32);\n\
             #[path = {fmt_cb:?}]\n\
             pub mod format_callback;\n\
         }}\n\
         #[path = {proto_mod:?}]\n\
         pub mod protocol;\n"
    );
    fs::write(out_dir.join("upstream_mounts.rs"), generated).expect("write upstream_mounts.rs");
}
