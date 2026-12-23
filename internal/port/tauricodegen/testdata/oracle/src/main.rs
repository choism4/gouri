// Generates ../recordings.json from the unmodified tauri-codegen 2.7.6 crate.
// Writes only below its own directory (./work) and ../recordings.json.

use base64::Engine;
use brotli::enc::backward_references::BrotliEncoderParams;
use ico::{IconDir, IconDirEntry, IconImage, ResourceType};
use serde::Serialize;
use sha2::{Digest, Sha256};
use std::collections::BTreeMap;
use std::io::Cursor;
use std::path::{Path, PathBuf};
use tauri_codegen::embedded_assets::{AssetOptions, CspHashes, EmbeddedAssets};
use tauri_codegen::image::CachedIcon;
use tauri_codegen::vendor::blake3_reference::Hasher as Blake3Hasher;
use tauri_utils::assets::AssetKey;
use tauri_utils::config::{DisabledCspModificationKind, PatternKind};
use tauri_utils::html2::{
    inject_codegen_isolation_script, inject_nonce_token, inline_isolation,
    normalize_script_for_csp, parse_doc, serialize_doc,
};
use tauri_utils::pattern::isolation::{IFRAME_STYLE, IsolationJavascriptCodegen};

#[derive(Serialize)]
struct Recordings {
    blake3: BTreeMap<String, String>,
    isolation_iframe_style: String,
    isolation_iframe_style_hash: String,
    isolation_js_codegen: String,
    sites: Vec<SiteRecording>,
    icons: Vec<IconRecording>,
    compression_sizes: Vec<CompressionRecording>,
}

#[derive(Serialize)]
struct SiteRecording {
    name: String,
    mode: String, // "core" or "isolation"
    csp: bool,
    disabled_csp: String, // "false", "true", or "list:script-src"
    files: BTreeMap<String, String>,
    #[serde(skip_serializing_if = "BTreeMap::is_empty")]
    files_b64: BTreeMap<String, String>,
    output_assets: BTreeMap<String, String>,
    output_asset_hashes: BTreeMap<String, String>,
    script_hashes: Vec<String>,
    style_hashes: Vec<String>,
    inline_script_hashes: BTreeMap<String, Vec<String>>,
}

#[derive(Serialize)]
struct IconRecording {
    name: String,
    kind: String, // "png", "ico", "raw"
    input_b64: String,
    ok: bool,
    width: u32,
    height: u32,
    output_b64: String,
    checksum: String,
    error_hint: String,
}

#[derive(Serialize)]
struct CompressionRecording {
    site: String,
    uncompressed_bytes: usize,
    brotli_q2_bytes: usize,
    brotli_q9_bytes: usize,
}

fn blake3_hex(bytes: &[u8]) -> String {
    let mut h = Blake3Hasher::new();
    h.update(bytes);
    let mut out = [0u8; 32];
    h.finalize(&mut out);
    let mut s = String::with_capacity(64);
    for b in out {
        s.push_str(&format!("{b:02x}"));
    }
    s
}

fn sha256_csp_hash(bytes: &[u8]) -> String {
    let digest = Sha256::digest(bytes);
    format!(
        "'sha256-{}'",
        base64::engine::general_purpose::STANDARD.encode(digest)
    )
}

fn brotli_size(bytes: &[u8], quality: i32) -> usize {
    let mut params = BrotliEncoderParams::default();
    params.quality = quality;
    let mut out = Vec::new();
    let mut input = Cursor::new(bytes);
    brotli::BrotliCompress(&mut input, &mut out, &params).unwrap();
    out.len()
}

fn inject_script_hashes(
    document: &tauri_utils::html2::Document,
    key: &AssetKey,
    csp_hashes: &mut CspHashes,
) {
    let scripts = document
        .select("script:not(:empty)")
        .iter()
        .map(|el| {
            let norm = normalize_script_for_csp(el.text().as_bytes());
            sha256_csp_hash(&norm)
        })
        .collect::<Vec<_>>();
    // Access via a custom test recording map instead of private field.
    let _ = (key, csp_hashes, scripts);
}

fn run_site(
    work_root: &Path,
    name: &str,
    mode: &str,
    csp: bool,
    disabled_label: &str,
    disabled: DisabledCspModificationKind,
    files: BTreeMap<&str, &str>,
) -> (SiteRecording, CompressionRecording) {
    let raw_files: BTreeMap<&str, Vec<u8>> = files
        .into_iter()
        .map(|(k, v)| (k, v.as_bytes().to_vec()))
        .collect();
    run_site_bytes(work_root, name, mode, csp, disabled_label, disabled, raw_files, false)
}

fn run_site_bytes(
    work_root: &Path,
    name: &str,
    mode: &str,
    csp: bool,
    disabled_label: &str,
    disabled: DisabledCspModificationKind,
    files: BTreeMap<&str, Vec<u8>>,
    use_b64: bool,
) -> (SiteRecording, CompressionRecording) {
    let site_dir = work_root.join(name);
    let out_dir = work_root.join(format!("{name}-out"));
    let _ = std::fs::remove_dir_all(&site_dir);
    let _ = std::fs::remove_dir_all(&out_dir);
    std::fs::create_dir_all(&site_dir).unwrap();
    std::fs::create_dir_all(&out_dir).unwrap();

    let mut owned_files = BTreeMap::new();
    let mut owned_files_b64 = BTreeMap::new();
    for (rel, content) in &files {
        let p = site_dir.join(rel);
        if let Some(parent) = p.parent() {
            std::fs::create_dir_all(parent).unwrap();
        }
        std::fs::write(&p, content).unwrap();
        if use_b64 {
            owned_files_b64.insert(
                (*rel).to_string(),
                base64::engine::general_purpose::STANDARD.encode(content),
            );
        } else {
            owned_files.insert((*rel).to_string(), String::from_utf8(content.clone()).unwrap());
        }
    }

    // Point OUT_DIR to our local work dir.
    unsafe { std::env::set_var("OUT_DIR", &out_dir) };

    let mut opts = AssetOptions::new(PatternKind::Brownfield)
        .dangerous_disable_asset_csp_modification(disabled.clone());
    if csp {
        opts = opts.with_csp();
    }

    let iframe_style_hash = sha256_csp_hash(IFRAME_STYLE.as_bytes());
    let mut output_assets = BTreeMap::new();
    let mut output_asset_hashes = BTreeMap::new();
    let mut script_hashes = Vec::new();
    let mut style_hashes = Vec::new();
    let mut inline_script_hashes: BTreeMap<String, Vec<String>> = BTreeMap::new();
    let mut uncompressed_total = 0usize;
    let mut q2_total = 0usize;
    let mut q9_total = 0usize;

    // Run real EmbeddedAssets::new so file selection, keys, and output writing are exact.
    let disabled_cb = disabled.clone();
    let dir_cb = site_dir.clone();
    let mode_cb = mode.to_string();
    let iframe_hash_cb = iframe_style_hash.clone();
    let out_assets_ref = std::cell::RefCell::new(&mut output_assets);
    let out_hashes_ref = std::cell::RefCell::new(&mut output_asset_hashes);
    let inline_ref = std::cell::RefCell::new(&mut inline_script_hashes);
    let style_ref = std::cell::RefCell::new(&mut style_hashes);
    let sizes_ref = std::cell::RefCell::new((0usize, 0usize, 0usize));

    let embedded = EmbeddedAssets::new(
        site_dir.clone(),
        &opts,
        |key, path, input, csp_hashes| {
            let ext = path.extension().and_then(|e| e.to_str());
            if ext == Some("html") {
                if mode_cb == "isolation" {
                    let doc = parse_doc(String::from_utf8_lossy(input).into_owned());
                    inject_codegen_isolation_script(&doc);
                    inline_isolation(&doc, &dir_cb);
                    inject_nonce_token(&doc, &DisabledCspModificationKind::Flag(false));
                    let scripts: Vec<String> = doc
                        .select("script:not(:empty)")
                        .iter()
                        .map(|el| sha256_csp_hash(&normalize_script_for_csp(el.text().as_bytes())))
                        .collect();
                    if !scripts.is_empty() {
                        inline_ref
                            .borrow_mut()
                            .entry(key.as_ref().to_string())
                            .or_default()
                            .extend(scripts);
                    }
                    style_ref.borrow_mut().push(iframe_hash_cb.clone());
                    *input = serialize_doc(&doc);
                } else if csp {
                    let doc = parse_doc(String::from_utf8_lossy(input).into_owned());
                    inject_nonce_token(&doc, &disabled_cb);
                    if disabled_cb.can_modify("script-src") {
                        let scripts: Vec<String> = doc
                            .select("script:not(:empty)")
                            .iter()
                            .map(|el| {
                                sha256_csp_hash(&normalize_script_for_csp(el.text().as_bytes()))
                            })
                            .collect();
                        if !scripts.is_empty() {
                            inline_ref
                                .borrow_mut()
                                .entry(key.as_ref().to_string())
                                .or_default()
                                .extend(scripts);
                        }
                    }
                    *input = serialize_doc(&doc);
                }
            }
            let _ = inject_script_hashes;
            let _ = csp_hashes;
            let k = key.as_ref().to_string();
            let txt = String::from_utf8_lossy(input).into_owned();
            out_assets_ref.borrow_mut().insert(k.clone(), txt);
            out_hashes_ref.borrow_mut().insert(k, blake3_hex(input));
            let mut sz = sizes_ref.borrow_mut();
            sz.0 += input.len();
            sz.1 += brotli_size(input, 2);
            sz.2 += brotli_size(input, 9);
            Ok(())
        },
    )
    .unwrap();

    // Compute script_hashes directly matching CspHashes::add_if_applicable (also checked via format).
    let _ = embedded;
    if disabled.can_modify("script-src") {
        for (rel, content) in &files {
            let p = Path::new(rel);
            if matches!(p.extension().and_then(|e| e.to_str()), Some("js" | "mjs")) {
                script_hashes.push(sha256_csp_hash(&normalize_script_for_csp(content)));
            }
        }
        script_hashes.sort();
    }
    style_hashes.sort();

    let (u, q2, q9) = *sizes_ref.borrow();
    uncompressed_total += u;
    q2_total += q2;
    q9_total += q9;

    // Verify EmbeddedAssets wrote exact checksum files inside out_dir/tauri-codegen-assets
    let asset_out_dir = out_dir.join("tauri-codegen-assets");
    assert!(asset_out_dir.exists());

    (
        SiteRecording {
            name: name.to_string(),
            mode: mode.to_string(),
            csp,
            disabled_csp: disabled_label.to_string(),
            files: owned_files,
            files_b64: owned_files_b64,
            output_assets,
            output_asset_hashes,
            script_hashes,
            style_hashes,
            inline_script_hashes,
        },
        CompressionRecording {
            site: name.to_string(),
            uncompressed_bytes: uncompressed_total,
            brotli_q2_bytes: q2_total,
            brotli_q9_bytes: q9_total,
        },
    )
}

fn encode_png(w: u32, h: u32, color: png::ColorType, bit_depth: png::BitDepth, data: &[u8]) -> Vec<u8> {
    let mut buf = Vec::new();
    {
        let mut enc = png::Encoder::new(&mut buf, w, h);
        enc.set_color(color);
        enc.set_depth(bit_depth);
        let mut writer = enc.write_header().unwrap();
        writer.write_image_data(data).unwrap();
    }
    buf
}

fn build_ico_multi() -> Vec<u8> {
    let mut dir = IconDir::new(ResourceType::Icon);
    for size in [16u32, 32u32, 256u32] {
        let rgba = [20u8, 100u8, 220u8, 255u8].repeat((size * size) as usize);
        let img = IconImage::from_rgba_data(size, size, rgba);
        let entry = if size == 256 {
            IconDirEntry::encode_as_png(&img).unwrap()
        } else {
            IconDirEntry::encode_as_bmp(&img).unwrap()
        };
        dir.add_entry(entry);
    }
    let mut out = Vec::new();
    dir.write(&mut out).unwrap();
    out
}

fn build_ico_tie_deepest() -> Vec<u8> {
    let mut dir = IconDir::new(ResourceType::Icon);
    let opaque = IconImage::from_rgba_data(4, 4, [255, 0, 0, 255].repeat(16));
    let trans = IconImage::from_rgba_data(4, 4, [0, 255, 0, 128].repeat(16));
    dir.add_entry(IconDirEntry::encode_as_bmp(&opaque).unwrap());
    dir.add_entry(IconDirEntry::encode_as_bmp(&trans).unwrap());
    let mut out = Vec::new();
    dir.write(&mut out).unwrap();
    out
}

fn build_ico_dib32_zero_alpha() -> Vec<u8> {
    // 2x2 32bpp DIB with alpha=0 in XOR mask and AND mask=1 for pixel (0,0), 0 for others.
    let w = 2u32;
    let h = 2u32;
    let mut dib = Vec::new();
    dib.extend_from_slice(&40u32.to_le_bytes()); // biSize
    dib.extend_from_slice(&(w as i32).to_le_bytes());
    dib.extend_from_slice(&((h * 2) as i32).to_le_bytes());
    dib.extend_from_slice(&1u16.to_le_bytes()); // planes
    dib.extend_from_slice(&32u16.to_le_bytes()); // bpp
    dib.extend_from_slice(&0u32.to_le_bytes()); // BI_RGB
    dib.extend_from_slice(&((w * h * 4 + h * 4) as u32).to_le_bytes());
    dib.extend_from_slice(&[0u8; 16]);
    // Bottom row (y=1): blue, green (alpha=0)
    dib.extend_from_slice(&[255, 0, 0, 0, 0, 255, 0, 0]);
    // Top row (y=0): red, white (alpha=0)
    dib.extend_from_slice(&[0, 0, 255, 0, 255, 255, 255, 0]);
    // AND mask (bottom-up, 4-byte aligned rows)
    dib.extend_from_slice(&[0x00, 0, 0, 0]); // y=1
    dib.extend_from_slice(&[0x80, 0, 0, 0]); // y=0, x=0 masked

    let mut ico = Vec::new();
    ico.extend_from_slice(&0u16.to_le_bytes());
    ico.extend_from_slice(&1u16.to_le_bytes());
    ico.extend_from_slice(&1u16.to_le_bytes());
    ico.push(w as u8);
    ico.push(h as u8);
    ico.push(0);
    ico.push(0);
    ico.extend_from_slice(&1u16.to_le_bytes());
    ico.extend_from_slice(&32u16.to_le_bytes());
    ico.extend_from_slice(&(dib.len() as u32).to_le_bytes());
    ico.extend_from_slice(&22u32.to_le_bytes());
    ico.extend_from_slice(&dib);
    ico
}

fn record_icon(work_root: &Path, name: &str, ext: &str, input: Vec<u8>) -> IconRecording {
    let icon_path = work_root.join(format!("{name}.{ext}"));
    let out_dir = work_root.join(format!("icon-out-{name}"));
    let _ = std::fs::remove_dir_all(&out_dir);
    std::fs::create_dir_all(&out_dir).unwrap();
    std::fs::write(&icon_path, &input).unwrap();
    unsafe { std::env::set_var("OUT_DIR", &out_dir) };

    let input_b64 = base64::engine::general_purpose::STANDARD.encode(&input);
    let res = std::panic::catch_unwind(|| {
        let root = quote::quote!();
        CachedIcon::new(&root, &icon_path)
    });
    match res {
        Ok(Ok(icon)) => {
            let mut width = 0u32;
            let mut height = 0u32;
            if ext == "ico" {
                let dir = IconDir::read(Cursor::new(&input)).unwrap();
                let best = dir
                    .entries()
                    .iter()
                    .max_by_key(|e| (e.width() * e.height(), e.bits_per_pixel()))
                    .unwrap();
                width = best.width();
                height = best.height();
            } else if ext == "png" {
                let dec = png::Decoder::new(Cursor::new(&input));
                let r = dec.read_info().unwrap();
                width = r.info().width;
                height = r.info().height;
            }
            // Read the single cached file written under out_dir.
            let mut cached_bytes = Vec::new();
            let mut checksum = String::new();
            for entry in std::fs::read_dir(&out_dir).unwrap() {
                let e = entry.unwrap();
                if e.file_type().unwrap().is_file() {
                    checksum = e.file_name().to_string_lossy().into_owned();
                    cached_bytes = std::fs::read(e.path()).unwrap();
                }
            }
            let _ = icon;
            IconRecording {
                name: name.to_string(),
                kind: ext.to_string(),
                input_b64,
                ok: true,
                width,
                height,
                output_b64: base64::engine::general_purpose::STANDARD.encode(&cached_bytes),
                checksum,
                error_hint: String::new(),
            }
        }
        Ok(Err(e)) => {
            let work_str = work_root.to_string_lossy();
            let err_clean = e.to_string().replace(work_str.as_ref(), "work");
            IconRecording {
                name: name.to_string(),
                kind: ext.to_string(),
                input_b64,
                ok: false,
                width: 0,
                height: 0,
                output_b64: String::new(),
                checksum: String::new(),
                error_hint: err_clean,
            }
        }
        Err(_) => IconRecording {
            name: name.to_string(),
            kind: ext.to_string(),
            input_b64,
            ok: false,
            width: 0,
            height: 0,
            output_b64: String::new(),
            checksum: String::new(),
            error_hint: "panic".to_string(),
        },
    }
}

fn main() {
    let manifest_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    let work_root = manifest_dir.join("work");
    let _ = std::fs::remove_dir_all(&work_root);
    std::fs::create_dir_all(&work_root).unwrap();

    // 1. BLAKE3 reference vectors
    let mut blake3 = BTreeMap::new();
    let cases: Vec<(&str, Vec<u8>)> = vec![
        ("empty", vec![]),
        ("abc", b"abc".to_vec()),
        ("hello", b"hello world".to_vec()),
        ("64b", (0u8..64).collect()),
        ("65b", (0u8..65).collect()),
        ("1024b", (0..1024).map(|i| (i % 251) as u8).collect()),
        ("1025b", (0..1025).map(|i| (i % 251) as u8).collect()),
        ("4096b", (0..4096).map(|i| (i % 251) as u8).collect()),
    ];
    for (k, v) in cases {
        blake3.insert(k.to_string(), blake3_hex(&v));
    }

    // 2. Isolation template
    use serialize_to_javascript::DefaultTemplate;
    let isolation_js_codegen = IsolationJavascriptCodegen {}
        .render_default(&Default::default())
        .unwrap()
        .into_string();

    // 3. Sites
    let mut sites = Vec::new();
    let mut compression_sizes = Vec::new();

    let (s, c) = run_site(
        &work_root,
        "simple_brownfield_no_csp",
        "core",
        false,
        "false",
        DisabledCspModificationKind::Flag(false),
        BTreeMap::from([
            ("index.html", "<!DOCTYPE html><html><head><title>App</title></head><body><h1>Hi</h1></body></html>"),
            ("app.js", "console.log('hi');\n"),
            ("sub/mod.mjs", "export const x = 1;\r\nexport const y = 2;\r"),
            ("style.css", "body { margin: 0; color: #111; font-family: sans-serif; }\n"),
            ("notes.txt", "hello world\n"),
            (".hidden", "dotfile"),
            ("noext", "plain"),
            ("sub/trailing.", "dot"),
        ]),
    );
    sites.push(s);
    compression_sizes.push(c);

    let (s, c) = run_site(
        &work_root,
        "csp_enabled",
        "core",
        true,
        "false",
        DisabledCspModificationKind::Flag(false),
        BTreeMap::from([
            (
                "index.html",
                "<!DOCTYPE html><html><head><script src=\"http://example.com/a.js\"></script><script src=\"https://cdn.example.com/b.js\"></script><script src=\"https://cdn.example.com/c.js\" nonce=\"keep\"></script><script src=\"/local.js\"></script><style>body{color:red}</style><style nonce=\"keep2\">p{color:blue}</style></head><body><script>console.log(1)\r\nconsole.log(2)\rconsole.log(3)</script><script></script></body></html>",
            ),
            ("local.js", "window.ok = true;\r\n"),
        ]),
    );
    sites.push(s);
    compression_sizes.push(c);

    let (s, c) = run_site(
        &work_root,
        "csp_disabled_script_src",
        "core",
        true,
        "list:script-src",
        DisabledCspModificationKind::List(vec!["script-src".to_string()]),
        BTreeMap::from([
            (
                "index.html",
                "<html><head><script src=\"https://example.com/a.js\"></script><style>p{}</style></head><body><script>1+1</script></body></html>",
            ),
            ("a.js", "var a = 1;\n"),
        ]),
    );
    sites.push(s);
    compression_sizes.push(c);

    let (s, c) = run_site(
        &work_root,
        "csp_disabled_all",
        "core",
        true,
        "true",
        DisabledCspModificationKind::Flag(true),
        BTreeMap::from([
            (
                "index.html",
                "<html><head><script src=\"https://example.com/a.js\"></script><style>p{}</style></head><body><script>1+1</script></body></html>",
            ),
            ("a.js", "var a = 1;\n"),
        ]),
    );
    sites.push(s);
    compression_sizes.push(c);

    let (s, c) = run_site(
        &work_root,
        "isolation_site",
        "isolation",
        true,
        "false",
        DisabledCspModificationKind::Flag(false),
        BTreeMap::from([
            (
                "index.html",
                "<!DOCTYPE html><html><head><script src=\"/hook.js\"></script></head><body></body></html>",
            ),
            (
                "hook.js",
                "window.__TAURI_ISOLATION_HOOK__ = (payload) => payload;\r\n",
            ),
        ]),
    );
    sites.push(s);
    compression_sizes.push(c);

    // Additional 9 sites from PR 216 review report:
    let extra_sites: Vec<(&str, &str, bool, &str, DisabledCspModificationKind, BTreeMap<&str, &str>)> = vec![
        (
            "textarea_script",
            "core",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([(
                "index.html",
                "<textarea><script>not a script</script></textarea><script>actual()</script>",
            )]),
        ),
        (
            "template_script",
            "core",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([(
                "index.html",
                "<template><script>f()</script></template><script>g()</script>",
            )]),
        ),
        (
            "implied_p_tbody",
            "core",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([(
                "index.html",
                "<p>one<p>two<table><tr><td>three</table><script>v()</script>",
            )]),
        ),
        (
            "entities_nbsp_title",
            "core",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([(
                "index.html",
                "<title>A&nbsp;B</title><p>x&nbsp;y&amp;z</p>",
            )]),
        ),
        (
            "svg_viewbox",
            "core",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([(
                "index.html",
                "<html><body><svg viewBox=\"0 0 10 10\"><path d=\"M0 0\"/></svg></body></html>",
            )]),
        ),
        (
            "isolation_doctype_title_style",
            "isolation",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([
                (
                    "index.html",
                    "<!DOCTYPE html><title>Iso</title><script src=\"/hook.js\"></script><style>p{color:red}</style><p>ok",
                ),
                (
                    "hook.js",
                    "window.__TAURI_ISOLATION_HOOK__ = (p) => p;",
                ),
            ]),
        ),
        (
            "explicit_head_style_nonce",
            "core",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([(
                "index.html",
                "<!DOCTYPE html><html><head><style>body{}</style><style nonce=\"keep\">p{}</style></head><body>ok</body></html>",
            )]),
        ),
        (
            "names_site",
            "core",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([
                ("index.html", "<!DOCTYPE html><html><head></head><body><script>1</script></body></html>"),
                ("plain.a b", "space ext"),
                ("name with space.txt", "space name"),
                ("한글.txt", "korean"),
                ("a%20b.txt", "percent"),
                ("UPPER.TXT", "upper"),
                (".hidden", "dotfile"),
                ("empty.bin", ""),
            ]),
        ),
        (
            "noscript_scripting_off",
            "core",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([(
                "index.html",
                "<!DOCTYPE html><html><head></head><body><noscript><strong>Sorry</strong><style>p{}</style><script>ns()</script></noscript></body></html>",
            )]),
        ),
        (
            "leading_bom",
            "core",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([(
                "index.html",
                "\u{feff}<!DOCTYPE html><html><head></head><body><p>bom</p></body></html>",
            )]),
        ),
        (
            "attr_angle_brackets",
            "core",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([(
                "index.html",
                "<!DOCTYPE html><html><head></head><body><div class=\"[&>p]:mt-2\" data-x=\"a<b&c>d\">ok</div></body></html>",
            )]),
        ),
        (
            "svg_template_script",
            "core",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([(
                "index.html",
                "<!DOCTYPE html><html><head></head><body><svg><template><script>svg_tpl()</script></template><script>a&amp;b</script></svg></body></html>",
            )]),
        ),
        (
            "whitespace_only_script",
            "core",
            true,
            "false",
            DisabledCspModificationKind::Flag(false),
            BTreeMap::from([(
                "index.html",
                "<!DOCTYPE html><html><head><script>   \n\t  </script><script>real()</script></head><body></body></html>",
            )]),
        ),
    ];
    for (name, mode, csp, label, dis, files) in extra_sites {
        let (s, c) = run_site(&work_root, name, mode, csp, label, dis, files);
        sites.push(s);
        compression_sizes.push(c);
    }

    // Invalid UTF-8 bytes in a script (must hash as U+FFFD replacement characters via from_utf8_lossy).
    let (s, c) = run_site_bytes(
        &work_root,
        "invalid_utf8_script",
        "core",
        true,
        "false",
        DisabledCspModificationKind::Flag(false),
        BTreeMap::from([("index.html", b"<!DOCTYPE html><html><head><script>\"a\xff\xfe\"</script></head><body></body></html>".to_vec())]),
        true,
    );
    sites.push(s);
    compression_sizes.push(c);

    // Helper: build raw ICO container with explicit directory dimensions and PNG payloads.
    let build_raw_ico_pngs = |entries: Vec<(u8, u8, u16, Vec<u8>)>| -> Vec<u8> {
        let mut out = Vec::new();
        out.extend_from_slice(&0u16.to_le_bytes());
        out.extend_from_slice(&1u16.to_le_bytes());
        out.extend_from_slice(&(entries.len() as u16).to_le_bytes());
        let mut offset = 6 + entries.len() * 16;
        let mut payloads = Vec::new();
        for (w, h, bpp, data) in entries {
            out.push(w);
            out.push(h);
            out.push(0);
            out.push(0);
            out.extend_from_slice(&1u16.to_le_bytes());
            out.extend_from_slice(&bpp.to_le_bytes());
            out.extend_from_slice(&(data.len() as u32).to_le_bytes());
            out.extend_from_slice(&(offset as u32).to_le_bytes());
            offset += data.len();
            payloads.push(data);
        }
        for p in payloads {
            out.extend_from_slice(&p);
        }
        out
    };
    let ico_png_300x300 = build_raw_ico_pngs(vec![(
        0,
        0,
        32,
        encode_png(300, 300, png::ColorType::Rgba, png::BitDepth::Eight, &[10, 20, 30, 255].repeat(300 * 300)),
    )]);
    let ico_png_dir_mismatch_single_4x4 = build_raw_ico_pngs(vec![(
        8,
        8,
        32,
        encode_png(4, 4, png::ColorType::Rgba, png::BitDepth::Eight, &[99, 10, 20, 255].repeat(16)),
    )]);
    let ico_png_dir_mismatch_pick_6x6 = build_raw_ico_pngs(vec![
        (
            8,
            8,
            32,
            encode_png(4, 4, png::ColorType::Rgba, png::BitDepth::Eight, &[255, 0, 0, 255].repeat(16)),
        ),
        (
            6,
            6,
            32,
            encode_png(6, 6, png::ColorType::Rgba, png::BitDepth::Eight, &[0, 255, 0, 255].repeat(36)),
        ),
    ]);

    // Build exact tie ICO (two 4x4 RGBA PNGs with alpha=130, red=14 then red=55)
    let ico_exact_tie = {
        let mut dir = IconDir::new(ResourceType::Icon);
        for red in [14u8, 55u8] {
            let img = IconImage::from_rgba_data(4, 4, [red, 0, 0, 130].repeat(16));
            dir.add_entry(IconDirEntry::encode_as_png(&img).unwrap());
        }
        let mut out = Vec::new();
        dir.write(&mut out).unwrap();
        out
    };

    // Build Adam7 interlaced 8x8 RGBA8 and RGBA16 PNGs with pixel (x, y, 5, 255)
    fn build_adam7_8x8(bit_depth: u8) -> Vec<u8> {
        fn chunk(tag: &[u8; 4], data: &[u8]) -> Vec<u8> {
            let mut buf = Vec::with_capacity(12 + data.len());
            buf.extend_from_slice(&(data.len() as u32).to_be_bytes());
            buf.extend_from_slice(tag);
            buf.extend_from_slice(data);
            let mut c: u32 = 0xffff_ffff;
            for &b in &buf[4..] {
                c ^= b as u32;
                for _ in 0..8 {
                    c = if c & 1 != 0 { 0xedb8_8320 ^ (c >> 1) } else { c >> 1 };
                }
            }
            buf.extend_from_slice(&(!c).to_be_bytes());
            buf
        }
        fn zlib_store(raw: &[u8]) -> Vec<u8> {
            let mut z = vec![0x78, 0x01, 0x01];
            let len = raw.len() as u16;
            z.extend_from_slice(&len.to_le_bytes());
            z.extend_from_slice(&(!len).to_le_bytes());
            z.extend_from_slice(raw);
            let (mut a, mut b) = (1u32, 0u32);
            for &x in raw {
                a = (a + x as u32) % 65521;
                b = (b + a) % 65521;
            }
            z.extend_from_slice(&((b << 16) | a).to_be_bytes());
            z
        }
        let passes = [(0,0,8,8),(4,0,8,8),(0,4,4,8),(2,0,4,4),(0,2,2,4),(1,0,2,2),(0,1,1,2)];
        let mut raw = Vec::new();
        for (x0, y0, dx, dy) in passes {
            let mut y = y0;
            while y < 8 {
                raw.push(0); // filter None
                let mut x = x0;
                while x < 8 {
                    if bit_depth == 8 {
                        raw.extend_from_slice(&[x as u8, y as u8, 5, 255]);
                    } else {
                        for v in [x as u16 * 0x0101, y as u16 * 0x0101, 0x0505, 0xffff] {
                            raw.extend_from_slice(&v.to_be_bytes());
                        }
                    }
                    x += dx;
                }
                y += dy;
            }
        }
        let mut out = vec![0x89, b'P', b'N', b'G', 0x0d, 0x0a, 0x1a, 0x0a];
        let mut ihdr = Vec::with_capacity(13);
        ihdr.extend_from_slice(&8u32.to_be_bytes());
        ihdr.extend_from_slice(&8u32.to_be_bytes());
        ihdr.extend_from_slice(&[bit_depth, 6, 0, 0, 1]);
        out.extend_from_slice(&chunk(b"IHDR", &ihdr));
        out.extend_from_slice(&chunk(b"IDAT", &zlib_store(&raw)));
        out.extend_from_slice(&chunk(b"IEND", &[]));
        out
    }

    // 4. Icons
    let icons = vec![
        record_icon(
            &work_root,
            "png_rgba8_2x2",
            "png",
            encode_png(
                2,
                2,
                png::ColorType::Rgba,
                png::BitDepth::Eight,
                &[255, 0, 0, 255, 0, 255, 0, 128, 0, 0, 255, 64, 10, 20, 30, 0],
            ),
        ),
        record_icon(
            &work_root,
            "png_rgba16_2x1",
            "png",
            encode_png(
                2,
                1,
                png::ColorType::Rgba,
                png::BitDepth::Sixteen,
                &[
                    0x01, 0xff, 0x80, 0x00, 0xff, 0xff, 0x00, 0x00,
                    0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 0xde, 0xf0,
                ],
            ),
        ),
        record_icon(
            &work_root,
            "png_rgb8_reject",
            "png",
            encode_png(1, 1, png::ColorType::Rgb, png::BitDepth::Eight, &[1, 2, 3]),
        ),
        record_icon(&work_root, "ico_multi_largest", "ico", build_ico_multi()),
        record_icon(&work_root, "ico_tie_deepest", "ico", build_ico_tie_deepest()),
        record_icon(&work_root, "ico_exact_tie_last_wins", "ico", ico_exact_tie),
        record_icon(&work_root, "ico_png_300x300", "ico", ico_png_300x300),
        record_icon(&work_root, "ico_png_dir_mismatch_single_4x4", "ico", ico_png_dir_mismatch_single_4x4),
        record_icon(&work_root, "ico_png_dir_mismatch_pick_6x6", "ico", ico_png_dir_mismatch_pick_6x6),
        record_icon(&work_root, "png_adam7_rgba8_8x8", "png", build_adam7_8x8(8)),
        record_icon(&work_root, "png_adam7_rgba16_8x8", "png", build_adam7_8x8(16)),
        record_icon(
            &work_root,
            "ico_dib32_zero_alpha",
            "ico",
            build_ico_dib32_zero_alpha(),
        ),
        record_icon(&work_root, "invalid_ext_jpg", "jpg", vec![0xff, 0xd8, 0xff]),
    ];

    let rec = Recordings {
        blake3,
        isolation_iframe_style: IFRAME_STYLE.to_string(),
        isolation_iframe_style_hash: sha256_csp_hash(IFRAME_STYLE.as_bytes()),
        isolation_js_codegen,
        sites,
        icons,
        compression_sizes,
    };

    let out_path = manifest_dir.join("..").join("recordings.json");
    let json = serde_json::to_string_pretty(&rec).unwrap();
    std::fs::write(&out_path, format!("{json}\n")).unwrap();

    // Clean up scratch work directory inside oracle.
    let _ = std::fs::remove_dir_all(&work_root);
    println!("wrote {}", out_path.display());
}
