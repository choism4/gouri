use std::{env, fs, path::PathBuf};

fn extract_fn(src: &str, sig: &str) -> String {
    let start = src
        .find(sig)
        .unwrap_or_else(|| panic!("missing function signature `{sig}`"));
    let brace_open = start + src[start..].find('{').expect("missing '{'");
    let mut depth = 0i32;
    let mut end = brace_open;
    for (off, ch) in src[brace_open..].char_indices() {
        match ch {
            '{' => depth += 1,
            '}' => {
                depth -= 1;
                if depth == 0 {
                    end = brace_open + off + 1;
                    break;
                }
            }
            _ => {}
        }
    }
    src[start..end].to_string()
}

fn main() {
    let tao_dir = PathBuf::from(env::var("TAO_SRC_DIR").expect("set TAO_SRC_DIR to unpacked tao-0.37.3"));
    let portal_path = tao_dir.join("src/platform_impl/linux/portal.rs");
    let taskbar_path = tao_dir.join("src/platform_impl/linux/taskbar.rs");
    let xdisplay_path = tao_dir.join("src/platform_impl/linux/x11/xdisplay.rs");

    println!("cargo:rerun-if-changed={}", portal_path.display());
    println!("cargo:rerun-if-changed={}", taskbar_path.display());
    println!("cargo:rerun-if-changed={}", xdisplay_path.display());

    let portal_src = fs::read_to_string(&portal_path).expect("read portal.rs");
    let taskbar_src = fs::read_to_string(&taskbar_path).expect("read taskbar.rs");
    let xdisplay_src = fs::read_to_string(&xdisplay_path).expect("read xdisplay.rs");

    let color_scheme_fn = extract_fn(&portal_src, "fn color_scheme_to_theme(");
    let xnot_desc_fn = extract_fn(&xdisplay_src, "fn description(&self)");

    let mut out = String::new();
    out.push_str("#[derive(Debug, Clone, Copy, PartialEq, Eq)]\n");
    out.push_str("pub enum Theme { Light, Dark }\n\n");
    out.push_str(&color_scheme_fn);
    out.push_str("\n\n");

    out.push_str("#[derive(Debug, Clone, Copy)]\n");
    out.push_str("pub enum XNotSupported { LibraryOpenError, XOpenDisplayFailed }\n");
    out.push_str("impl XNotSupported {\n");
    out.push_str("  pub ");
    out.push_str(&xnot_desc_fn.replace("XNotSupported::LibraryOpenError(_)", "XNotSupported::LibraryOpenError"));
    out.push_str("\n}\n\n");

    // Extract literal strings verified directly in unmodified upstream files.
    let checks = [
        ("portal_bus_name", &portal_src, "org.freedesktop.portal.Desktop"),
        ("portal_object_path", &portal_src, "/org/freedesktop/portal/desktop"),
        ("portal_interface", &portal_src, "org.freedesktop.portal.Settings"),
        ("portal_read_method", &portal_src, "Read"),
        ("portal_signal", &portal_src, "SettingChanged"),
        ("portal_namespace", &portal_src, "org.freedesktop.appearance"),
        ("portal_key", &portal_src, "color-scheme"),
        ("unity_lib_4", &taskbar_src, "libunity.so.4"),
        ("unity_lib_6", &taskbar_src, "libunity.so.6"),
        ("unity_lib_9", &taskbar_src, "libunity.so.9"),
    ];
    out.push_str("pub const UPSTREAM_STRINGS: &[(&str, &str)] = &[\n");
    for (k, src, lit) in checks {
        let needle = format!("\"{lit}\"");
        assert!(src.contains(&needle), "upstream file missing expected literal {needle} for {k}");
        out.push_str(&format!("  ({k:?}, {lit:?}),\n"));
    }
    out.push_str("];\n");

    let out_dir = PathBuf::from(env::var("OUT_DIR").expect("OUT_DIR"));
    fs::write(out_dir.join("upstream_extract.rs"), out).expect("write upstream_extract.rs");
}
