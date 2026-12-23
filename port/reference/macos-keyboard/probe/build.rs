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
        ("mac_keycode.rs", root.join("src/platform_impl/macos/keycode.rs")),
        ("mac_event.rs", root.join("src/platform_impl/macos/event.rs")),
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
        "#[path = {:?}]\npub mod keycode;\n#[path = {:?}]\npub mod event;\n",
        files[1].1.to_string_lossy().replace('\\', "/"),
        files[2].1.to_string_lossy().replace('\\', "/"),
    );
    fs::write(out_dir.join("platform_mods.rs"), platform_mods).expect("write platform_mods.rs");

    // Copy entire functions, including signatures and comments. The receiver
    // substitutes for the Objective-C class so this path never opens a window.
    let source = root.join("src/platform_impl/macos/view.rs");
    println!("cargo:rerun-if-changed={}", source.display());
    let view = fs::read_to_string(source).unwrap();
    let mut code = String::new();
    for name in ["is_arrow_key", "is_corporate_character", "update_potentially_stale_modifiers",
        "key_down", "key_up", "flags_changed", "has_marked_text", "marked_range",
        "set_marked_text", "unmark_text", "insert_text", "do_command_by_selector"] {
        if name == "key_down" { code.push_str("impl ScriptView {\n"); }
        let line = view.lines().find(|s| s.trim_start().starts_with(&format!("fn {name}("))).unwrap();
        let end = format!("\n{}}}", &line[..line.len() - line.trim_start().len()]);
        let start = view.find(line).unwrap();
        let len = view[start..].find(&end).unwrap() + end.len();
        code.push_str(&view[start..start+len]);
        code.push('\n');
    }
    code.push_str("}\n");
    fs::write(out_dir.join("script_view.rs"), code).unwrap();
}
