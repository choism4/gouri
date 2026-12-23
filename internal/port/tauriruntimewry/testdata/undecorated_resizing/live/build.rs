// Mounts the unmodified src/undecorated_resizing.rs and src/util.rs of the unpacked crate.

use std::{env, fs, path::PathBuf};

fn main() {
    println!("cargo:rerun-if-env-changed=TRW_SRC_DIR");
    let dir = PathBuf::from(env::var("TRW_SRC_DIR").expect("set TRW_SRC_DIR to the unpacked tauri-runtime-wry-2.12.5"));
    let mut mounts = String::new();
    for name in ["undecorated_resizing", "util"] {
        let file = dir.join("src").join(name).with_extension("rs");
        assert!(file.is_file(), "TRW_SRC_DIR has no src/{name}.rs");
        println!("cargo:rerun-if-changed={}", file.display());
        mounts += &format!("#[path = {file:?}]\nmod {name};\n");
    }
    fs::write(PathBuf::from(env::var("OUT_DIR").unwrap()).join("mount.rs"), mounts).unwrap();
}
