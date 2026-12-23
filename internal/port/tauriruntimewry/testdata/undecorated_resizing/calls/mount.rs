// Build script of both programs: finds the unpacked crate and mounts the unmodified
// src/undecorated_resizing.rs as a module.

use std::{env, fs, path::PathBuf};

pub fn mount(cfgs: &[&str]) {
    println!("cargo:rerun-if-env-changed=TRW_SRC_DIR");
    let dir = env::var("TRW_SRC_DIR").expect("set TRW_SRC_DIR to the unpacked tauri-runtime-wry-2.12.5");
    let file = PathBuf::from(dir)
        .join("src/undecorated_resizing.rs")
        .canonicalize()
        .expect("TRW_SRC_DIR has no src/undecorated_resizing.rs");
    println!("cargo:rerun-if-changed={}", file.display());
    for cfg in cfgs {
        println!("cargo:rustc-cfg={cfg}");
    }
    let out = PathBuf::from(env::var("OUT_DIR").unwrap()).join("mount.rs");
    fs::write(out, format!("#[path = {:?}]\nmod undecorated_resizing;\n", file)).unwrap();
}
