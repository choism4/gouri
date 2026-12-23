use std::{env, fs, path::PathBuf};

fn main() {
    println!("cargo:rerun-if-env-changed=TAO_CRATE_DIR");
    let tao_dir = env::var("TAO_CRATE_DIR")
        .expect("TAO_CRATE_DIR must point to the extracted, unedited tao-0.37.3 crate directory");
    let root = PathBuf::from(tao_dir)
        .canonicalize()
        .expect("failed to canonicalize TAO_CRATE_DIR");

    // Verify all files we include exist in the extracted crate.
    let files = [
        ("root_keyboard.rs", root.join("src/keyboard.rs")),
        ("win_keycode.rs", root.join("src/platform_impl/windows/keycode.rs")),
        ("win_keyboard_layout.rs", root.join("src/platform_impl/windows/keyboard_layout.rs")),
        ("win_keyboard.rs", root.join("src/platform_impl/windows/keyboard.rs")),
    ];
    for (_, path) in &files {
        assert!(path.is_file(), "missing upstream file: {}", path.display());
    }

    let out_dir = PathBuf::from(env::var("OUT_DIR").expect("OUT_DIR not set"));
    let strip_verbatim = |p: &PathBuf| -> String {
        let s = p.to_string_lossy().replace('\\', "/");
        if let Some(rest) = s.strip_prefix("//?/") {
            rest.to_string()
        } else {
            s
        }
    };
    let mut generated = String::new();
    for (name, path) in &files {
        let escaped = strip_verbatim(path);
        generated.push_str(&format!(
            "pub const {}_PATH: &str = {:?};\n",
            name.trim_end_matches(".rs").to_ascii_uppercase(),
            escaped
        ));
    }
    fs::write(out_dir.join("tao_paths.rs"), generated).expect("write tao_paths.rs");

    // Emit one #[path = ...] module shim per file so upstream sources stay unedited.
    for (name, path) in &files {
        let escaped = strip_verbatim(path);
        let shim = format!("#[path = {:?}]\nmod inner;\npub use inner::*;\n", escaped);
        fs::write(out_dir.join(name), shim).expect("write shim");
    }
}
