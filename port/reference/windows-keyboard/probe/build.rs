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

    // Emit root_keyboard.rs shim and a sibling platform_mods.rs so that
    // keyboard_layout.rs's `use super::keyboard::ExScancode;` resolves directly
    // against unedited upstream sources.
    let root_kb = strip_verbatim(&files[0].1);
    fs::write(
        out_dir.join("root_keyboard.rs"),
        format!("#[path = {:?}]\nmod inner;\npub use inner::*;\n", root_kb),
    )
    .expect("write root_keyboard.rs");

    let platform_mods = format!(
        "#[path = {:?}]\npub mod keycode;\n#[path = {:?}]\npub mod keyboard_layout;\n#[path = {:?}]\npub mod keyboard;\n",
        strip_verbatim(&files[1].1),
        strip_verbatim(&files[2].1),
        strip_verbatim(&files[3].1),
    );
    fs::write(out_dir.join("platform_mods.rs"), platform_mods).expect("write platform_mods.rs");
}
