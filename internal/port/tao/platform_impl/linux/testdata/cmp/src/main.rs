use std::{fs, path::PathBuf};

include!(concat!(env!("OUT_DIR"), "/upstream_extract.rs"));

fn esc(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '\\' => out.push_str("\\\\"),
            '"' => out.push_str("\\\""),
            '\n' => out.push_str("\\n"),
            _ => out.push(c),
        }
    }
    out
}

fn main() {
    let mut lines: Vec<String> = Vec::new();

    // 1. portal::color_scheme_to_theme
    for v in [0u32, 1, 2, 3, 4, 99, u32::MAX] {
        let th = match color_scheme_to_theme(v) {
            Theme::Light => "Light",
            Theme::Dark => "Dark",
        };
        lines.push(format!("{{\"case\":\"color_scheme\",\"input\":{v},\"theme\":\"{th}\"}}"));
    }

    // 2. XNotSupported::description
    lines.push(format!(
        "{{\"case\":\"xnot_desc\",\"kind\":\"LibraryOpenError\",\"text\":\"{}\"}}",
        esc(XNotSupported::LibraryOpenError.description())
    ));
    lines.push(format!(
        "{{\"case\":\"xnot_desc\",\"kind\":\"XOpenDisplayFailed\",\"text\":\"{}\"}}",
        esc(XNotSupported::XOpenDisplayFailed.description())
    ));

    // 3. Verified D-Bus / libunity literals from unmodified portal.rs & taskbar.rs
    for (k, v) in UPSTREAM_STRINGS {
        lines.push(format!(
            "{{\"case\":\"literal\",\"key\":\"{}\",\"value\":\"{}\"}}",
            esc(k),
            esc(v)
        ));
    }

    let manifest_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    let out_dir = manifest_dir.join("generated/fixtures");
    fs::create_dir_all(&out_dir).expect("create generated/fixtures");
    let out_path = out_dir.join("linux_small.jsonl");
    let mut content = lines.join("\n");
    content.push('\n');
    fs::write(&out_path, content).expect("write linux_small.jsonl");
    println!("linux_small rows: {}", lines.len());
}
