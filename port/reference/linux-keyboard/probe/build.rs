use std::{env, fs, path::PathBuf};

fn main() {
    println!("cargo:rerun-if-env-changed=TAO_CRATE_DIR");
    let tao_dir = env::var("TAO_CRATE_DIR")
        .expect("TAO_CRATE_DIR must point to the extracted, unedited tao-0.37.3 crate directory");
    let root = PathBuf::from(tao_dir)
        .canonicalize()
        .expect("failed to canonicalize TAO_CRATE_DIR");

    let files = [
        ("root_keyboard.rs", root.join("src/keyboard.rs")),
        ("linux_keycode.rs", root.join("src/platform_impl/linux/keycode.rs")),
        ("linux_keyboard.rs", root.join("src/platform_impl/linux/keyboard.rs")),
        ("linux_icon.rs", root.join("src/platform_impl/linux/icon.rs")),
    ];
    for (_, path) in &files {
        assert!(path.is_file(), "missing upstream file: {}", path.display());
    }

    let out_dir = PathBuf::from(env::var("OUT_DIR").expect("OUT_DIR not set"));
    let root_kb = files[0].1.to_string_lossy().replace('\\', "/");
    fs::write(
        out_dir.join("root_keyboard.rs"),
        format!("#[path = {:?}]\nmod inner;\npub use inner::*;\n", root_kb),
    )
    .expect("write root_keyboard.rs");

    let platform_mods = format!(
        "#[path = {:?}]\npub mod keycode;\n#[path = {:?}]\npub mod keyboard;\n#[path = {:?}]\npub mod icon;\n",
        files[1].1.to_string_lossy().replace('\\', "/"),
        files[2].1.to_string_lossy().replace('\\', "/"),
        files[3].1.to_string_lossy().replace('\\', "/"),
    );
    fs::write(out_dir.join("platform_mods.rs"), platform_mods).expect("write platform_mods.rs");
}
