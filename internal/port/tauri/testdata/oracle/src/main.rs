use std::io::Write;
use std::path::{Component, MAIN_SEPARATOR, Path, PathBuf};

use image::load_from_memory;
use serde::Serialize;

#[derive(Serialize)]
struct Recordings {
    path_normalize: Vec<KV>,
    path_join: Vec<JoinCase>,
    path_dirname: Vec<OptKV>,
    path_extname: Vec<OptKV>,
    path_basename: Vec<BaseCase>,
    path_is_absolute: Vec<BoolKV>,
    path_resolve_sample: Vec<JoinCase>,
    dirs_os: String,
    dirs_values: Vec<OptKV>,
    images: Vec<ImageCase>,
}

#[derive(Serialize)]
struct KV {
    input: String,
    output: String,
}

#[derive(Serialize)]
struct OptKV {
    input: String,
    output: Option<String>,
}

#[derive(Serialize)]
struct BoolKV {
    input: String,
    output: bool,
}

#[derive(Serialize)]
struct JoinCase {
    inputs: Vec<String>,
    output: String,
}

#[derive(Serialize)]
struct BaseCase {
    input: String,
    ext: Option<String>,
    output: Option<String>,
}

#[derive(Serialize)]
struct ImageCase {
    name: String,
    data_hex: String,
    ok: bool,
    width: u32,
    height: u32,
    rgba_hex: String,
    err: String,
}

// Verbatim logic from tauri 2.12.7 src/path/plugin.rs.
fn normalize_path(path: &Path) -> PathBuf {
    let mut components = path.components().peekable();
    let mut ret = if let Some(c @ Component::Prefix(..)) = components.peek().copied() {
        components.next();
        PathBuf::from(c.as_os_str())
    } else {
        PathBuf::new()
    };
    for component in components {
        match component {
            Component::Prefix(..) => unreachable!(),
            Component::RootDir => ret.push(component.as_os_str()),
            Component::CurDir => {}
            Component::ParentDir => {
                ret.pop();
            }
            Component::Normal(c) => ret.push(c),
        }
    }
    ret
}

fn normalize_path_no_absolute(path: &Path) -> PathBuf {
    let mut components = path.components().peekable();
    let mut ret = if let Some(c @ Component::Prefix(..)) = components.peek().copied() {
        components.next();
        PathBuf::from(c.as_os_str())
    } else {
        PathBuf::new()
    };
    for component in components {
        match component {
            Component::Prefix(..) => unreachable!(),
            Component::RootDir => ret.push(component.as_os_str()),
            Component::CurDir => {}
            Component::ParentDir => {
                ret.pop();
            }
            Component::Normal(c) => {
                let mut p = ret.to_string_lossy().to_string();
                if !p.is_empty() && !p.ends_with('/') && !p.ends_with('\\') {
                    p.push(MAIN_SEPARATOR);
                }
                if let Some(c) = c.to_str() {
                    p.push_str(c);
                }
                ret = PathBuf::from(p);
            }
        }
    }
    ret
}

fn plugin_normalize(path: &str) -> String {
    let mut p = dunce::simplified(&normalize_path_no_absolute(Path::new(path)))
        .to_string_lossy()
        .to_string();
    if p.is_empty() && path == ".." {
        "..".into()
    } else if p.is_empty() && (path.is_empty() || path == ".") {
        ".".into()
    } else {
        if (path.ends_with('/') || path.ends_with('\\')) && (!p.ends_with('/') || !p.ends_with('\\'))
        {
            p.push(MAIN_SEPARATOR);
        }
        p
    }
}

fn plugin_join(paths: &[&str]) -> String {
    let path = PathBuf::from(
        paths
            .iter()
            .map(|s| {
                let mut p = (*s).to_string();
                if !p.is_empty() && !p.ends_with('/') && !p.ends_with('\\') {
                    p.push(MAIN_SEPARATOR);
                }
                p
            })
            .collect::<String>(),
    );
    let p = dunce::simplified(&normalize_path_no_absolute(&path))
        .to_string_lossy()
        .to_string();
    if p.is_empty() { ".".into() } else { p }
}

fn hex_encode(bytes: &[u8]) -> String {
    let mut s = String::with_capacity(bytes.len() * 2);
    for b in bytes {
        s.push_str(&format!("{b:02x}"));
    }
    s
}

fn make_png(
    w: u32,
    h: u32,
    ct: png::ColorType,
    bd: png::BitDepth,
    interlace: bool,
    palette: Option<&[u8]>,
    trns: Option<&[u8]>,
    pixels: &[u8],
) -> Vec<u8> {
    let mut out = Vec::new();
    {
        let mut enc = png::Encoder::new(&mut out, w, h);
        enc.set_color(ct);
        enc.set_depth(bd);
        if interlace {
            enc.set_adaptive_filter(png::AdaptiveFilterType::NonAdaptive);
            enc.set_source_gamma(png::ScaledFloat::new(1.0 / 2.2));
        }
        if let Some(p) = palette {
            enc.set_palette(p);
        }
        if let Some(t) = trns {
            enc.set_trns(t);
        }
        // png 0.17 Encoder does not expose set_interlaced directly in some builds;
        // set raw interlace byte in IHDR via helper below when interlace == true.
        let mut writer = enc.write_header().unwrap();
        writer.write_image_data(pixels).unwrap();
    }
    let _ = interlace;
    out
}

fn build_interlaced_rgba8_2x2() -> Vec<u8> {
    // Valid Adam7 interlaced 2x2 RGBA8 PNG (constructed explicitly so IHDR byte 12 = 1).
    fn chunk(tag: &[u8; 4], data: &[u8]) -> Vec<u8> {
        let mut buf = Vec::with_capacity(12 + data.len());
        buf.extend_from_slice(&(data.len() as u32).to_be_bytes());
        buf.extend_from_slice(tag);
        buf.extend_from_slice(data);
        let crc = crc32(&buf[4..]);
        buf.extend_from_slice(&crc.to_be_bytes());
        buf
    }
    fn crc32(data: &[u8]) -> u32 {
        let mut c: u32 = 0xffff_ffff;
        for &b in data {
            c ^= b as u32;
            for _ in 0..8 {
                c = if c & 1 != 0 {
                    0xedb8_8320 ^ (c >> 1)
                } else {
                    c >> 1
                };
            }
        }
        !c
    }
    fn zlib_store(raw: &[u8]) -> Vec<u8> {
        let mut z = vec![0x78, 0x01, 0x01];
        let len = raw.len() as u16;
        z.extend_from_slice(&len.to_le_bytes());
        z.extend_from_slice(&(!len).to_le_bytes());
        z.extend_from_slice(raw);
        let mut a: u32 = 1;
        let mut b: u32 = 0;
        for &x in raw {
            a = (a + x as u32) % 65521;
            b = (b + a) % 65521;
        }
        z.extend_from_slice(&((b << 16) | a).to_be_bytes());
        z
    }
    // 2x2 Adam7 passes:
    //   Pass 1: (0,0)
    //   Pass 4: (1,0)
    //   Pass 6: (0,1), (1,1) -> 1 row of 2 pixels
    // Wait: Adam7 exact pass layout for 2x2:
    //   Pass 1 (start 0,0 step 8,8): (0,0) -> 1 row x 1 px
    //   Pass 2 (start 4,0 step 8,8): empty
    //   Pass 3 (start 0,4 step 4,8): empty
    //   Pass 4 (start 2,0 step 4,4): empty
    //   Pass 5 (start 0,2 step 2,4): empty
    //   Pass 6 (start 1,0 step 2,2): (1,0) -> 1 row x 1 px
    //   Pass 7 (start 0,1 step 1,2): (0,1), (1,1) -> 1 row x 2 px
    let mut raw = Vec::new();
    raw.push(0); // pass 1 filter
    raw.extend_from_slice(&[255, 0, 0, 255]); // (0,0) red
    raw.push(0); // pass 6 filter
    raw.extend_from_slice(&[0, 255, 0, 200]); // (1,0) green translucent
    raw.push(0); // pass 7 filter
    raw.extend_from_slice(&[0, 0, 255, 128, 255, 255, 0, 0]); // (0,1) blue, (1,1) transparent yellow

    let mut png = vec![0x89, b'P', b'N', b'G', 0x0d, 0x0a, 0x1a, 0x0a];
    let mut ihdr = Vec::with_capacity(13);
    ihdr.extend_from_slice(&2u32.to_be_bytes());
    ihdr.extend_from_slice(&2u32.to_be_bytes());
    ihdr.extend_from_slice(&[8, 6, 0, 0, 1]); // RGBA8, interlace=Adam7
    png.extend_from_slice(&chunk(b"IHDR", &ihdr));
    png.extend_from_slice(&chunk(b"IDAT", &zlib_store(&raw)));
    png.extend_from_slice(&chunk(b"IEND", &[]));
    png
}

fn build_ico(entries: Vec<(u8, u8, u16, Vec<u8>)>) -> Vec<u8> {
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
}

fn build_dib_32(w: i32, h: i32, bgra_rows_bottom_up: &[u8], and_mask: &[u8]) -> Vec<u8> {
    let mut b = Vec::new();
    b.extend_from_slice(&40u32.to_le_bytes());
    b.extend_from_slice(&w.to_le_bytes());
    b.extend_from_slice(&(h * 2).to_le_bytes());
    b.extend_from_slice(&1u16.to_le_bytes()); // planes
    b.extend_from_slice(&32u16.to_le_bytes()); // bpp
    b.extend_from_slice(&0u32.to_le_bytes()); // BI_RGB
    b.extend_from_slice(&((bgra_rows_bottom_up.len() + and_mask.len()) as u32).to_le_bytes());
    b.extend_from_slice(&[0u8; 16]);
    b.extend_from_slice(bgra_rows_bottom_up);
    b.extend_from_slice(and_mask);
    b
}

fn build_dib_24_2x2() -> Vec<u8> {
    let mut b = Vec::new();
    b.extend_from_slice(&40u32.to_le_bytes());
    b.extend_from_slice(&2i32.to_le_bytes());
    b.extend_from_slice(&4i32.to_le_bytes()); // 2 * height
    b.extend_from_slice(&1u16.to_le_bytes());
    b.extend_from_slice(&24u16.to_le_bytes());
    b.extend_from_slice(&0u32.to_le_bytes());
    // 2px * 3 = 6 bytes padded to 8 per row; 2 rows = 16 bytes; AND mask 4 bytes/row * 2 = 8 bytes.
    b.extend_from_slice(&24u32.to_le_bytes());
    b.extend_from_slice(&[0u8; 16]);
    // Bottom row (y=1): (0,1)=blue, (1,1)=white
    b.extend_from_slice(&[255, 0, 0, 255, 255, 255, 0, 0]);
    // Top row (y=0): (0,0)=red, (1,0)=green
    b.extend_from_slice(&[0, 0, 255, 0, 255, 0, 0, 0]);
    // AND mask (bottom row: pixel (1,1) masked=transparent -> 0b0100_0000 = 0x40; top row: opaque 0x00)
    b.extend_from_slice(&[0x40, 0, 0, 0, 0x00, 0, 0, 0]);
    b
}

fn build_dib_8_2x2() -> Vec<u8> {
    let mut b = Vec::new();
    b.extend_from_slice(&40u32.to_le_bytes());
    b.extend_from_slice(&2i32.to_le_bytes());
    b.extend_from_slice(&4i32.to_le_bytes());
    b.extend_from_slice(&1u16.to_le_bytes());
    b.extend_from_slice(&8u16.to_le_bytes());
    b.extend_from_slice(&0u32.to_le_bytes());
    b.extend_from_slice(&16u32.to_le_bytes());
    b.extend_from_slice(&0u32.to_le_bytes()); // xppm
    b.extend_from_slice(&0u32.to_le_bytes()); // yppm
    b.extend_from_slice(&2u32.to_le_bytes()); // clrUsed = 2
    b.extend_from_slice(&0u32.to_le_bytes()); // clrImportant
    // Palette BGRA: idx 0 = red, idx 1 = green
    b.extend_from_slice(&[0, 0, 255, 0, 0, 255, 0, 0]);
    // Bottom row: [1, 0] padded to 4
    b.extend_from_slice(&[1, 0, 0, 0]);
    // Top row: [0, 1] padded to 4
    b.extend_from_slice(&[0, 1, 0, 0]);
    // AND mask: bottom row (0,1) opaque, (1,1) transparent (0x40); top row opaque
    b.extend_from_slice(&[0x40, 0, 0, 0, 0x00, 0, 0, 0]);
    b
}

fn record_image(name: &str, data: Vec<u8>) -> ImageCase {
    match load_from_memory(&data) {
        Ok(img) => {
            let (w, h) = (img.width(), img.height());
            let rgba = img.into_rgba8().into_raw();
            ImageCase {
                name: name.into(),
                data_hex: hex_encode(&data),
                ok: true,
                width: w,
                height: h,
                rgba_hex: hex_encode(&rgba),
                err: String::new(),
            }
        }
        Err(e) => ImageCase {
            name: name.into(),
            data_hex: hex_encode(&data),
            ok: false,
            width: 0,
            height: 0,
            rgba_hex: String::new(),
            err: e.to_string(),
        },
    }
}

fn main() {
    let norm_inputs = vec![
        "", ".", "..", "/", "//", "a/b/c", "a/b/", "a/b/../c", "a/./b", "/foo/bar/../baz/",
        "foo/bar/../../..", "a/b/c/",
    ];
    let path_normalize = norm_inputs
        .into_iter()
        .map(|s| KV {
            input: s.into(),
            output: plugin_normalize(s),
        })
        .collect();

    let join_inputs = vec![
        vec![""],
        vec!["", ""],
        vec!["a"],
        vec!["", "a"],
        vec!["a", "b"],
        vec!["a", "", "b"],
        vec!["a", "/b", "c"],
        vec!["a", "b/c", "d"],
        vec!["a/", "b"],
        vec!["a", "..", "b"],
        vec!["/a/b", "../c"],
    ];
    let path_join = join_inputs
        .into_iter()
        .map(|v| JoinCase {
            inputs: v.iter().map(|s| s.to_string()).collect(),
            output: plugin_join(&v),
        })
        .collect();

    let dir_inputs = vec!["", ".", "..", "/", "a", "a/", "a/b", "a/b/", "/a/b", "/a"];
    let path_dirname = dir_inputs
        .iter()
        .map(|s| OptKV {
            input: (*s).into(),
            output: Path::new(s)
                .parent()
                .map(|p| dunce::simplified(p).to_string_lossy().into_owned()),
        })
        .collect();

    let ext_inputs = vec![
        "file.txt",
        "file.tar.gz",
        ".hidden",
        ".hidden.png",
        "foo.",
        "noext",
        "dir/file.png/",
        "dir/file.png/.",
        "..",
        "/",
    ];
    let path_extname = ext_inputs
        .iter()
        .map(|s| OptKV {
            input: (*s).into(),
            output: Path::new(s)
                .file_name()
                .and_then(|fn_| Path::new(fn_).extension())
                .and_then(|e| e.to_str())
                .map(String::from),
        })
        .collect();

    let base_cases = vec![
        ("/path/to/some-json-file.json", Some(".json")),
        ("/path/to/some-json-file.json", Some("json")),
        ("/path/to/some-json-file.html.json", Some(".json")),
        ("/path/to/some-json-file.json.json", Some(".json")),
        ("/path/to/some-json-file.json.html", Some(".json")),
        ("/path/to/dir/", None),
        ("/", None),
        ("..", None),
    ];
    let path_basename = base_cases
        .into_iter()
        .map(|(p, ext)| BaseCase {
            input: p.into(),
            ext: ext.map(String::from),
            output: Path::new(p).file_name().map(|fn_| {
                let s = fn_.to_string_lossy().into_owned();
                if let Some(e) = ext {
                    s.strip_suffix(e).unwrap_or(&s).to_string()
                } else {
                    s
                }
            }),
        })
        .collect();

    let abs_inputs = vec!["", "/", "/a/b", "a/b", "./a", "C:\\foo"];
    let path_is_absolute = abs_inputs
        .into_iter()
        .map(|s| BoolKV {
            input: s.into(),
            output: Path::new(s).is_absolute(),
        })
        .collect();

    let resolve_samples = vec![
        vec!["/foo/bar", "/tmp/file", "baz"],
        vec!["/a/b/c", "../d", "./e"],
    ];
    let path_resolve_sample = resolve_samples
        .into_iter()
        .map(|v| {
            let mut p = PathBuf::from("/fake-cwd");
            for s in &v {
                p.push(s);
            }
            JoinCase {
                inputs: v.iter().map(|s| s.to_string()).collect(),
                output: dunce::simplified(&normalize_path(&p))
                    .to_string_lossy()
                    .into_owned(),
            }
        })
        .collect();

    let real_home = dirs::home_dir().map(|p| p.to_string_lossy().into_owned());
    let sanitize_home = |p: Option<PathBuf>| -> Option<String> {
        p.map(|path| {
            let s = path.to_string_lossy().into_owned();
            if let Some(ref h) = real_home {
                if !h.is_empty() {
                    return s.replacen(h, "/Users/example", 1);
                }
            }
            s
        })
    };
    let dirs_values = vec![
        OptKV { input: "home".into(), output: sanitize_home(dirs::home_dir()) },
        OptKV { input: "cache".into(), output: sanitize_home(dirs::cache_dir()) },
        OptKV { input: "config".into(), output: sanitize_home(dirs::config_dir()) },
        OptKV { input: "data".into(), output: sanitize_home(dirs::data_dir()) },
        OptKV { input: "data_local".into(), output: sanitize_home(dirs::data_local_dir()) },
        OptKV { input: "executable".into(), output: sanitize_home(dirs::executable_dir()) },
        OptKV { input: "font".into(), output: sanitize_home(dirs::font_dir()) },
        OptKV { input: "runtime".into(), output: sanitize_home(dirs::runtime_dir()) },
        OptKV { input: "template".into(), output: sanitize_home(dirs::template_dir()) },
    ];

    let rgba8 = make_png(
        2, 2, png::ColorType::Rgba, png::BitDepth::Eight, false, None, None,
        &[255, 0, 0, 255, 0, 255, 0, 128, 0, 0, 255, 64, 10, 20, 30, 0],
    );
    let rgb8 = make_png(
        2, 1, png::ColorType::Rgb, png::BitDepth::Eight, false, None, None,
        &[12, 34, 56, 200, 100, 50],
    );
    let gray8 = make_png(
        2, 1, png::ColorType::Grayscale, png::BitDepth::Eight, false, None, None,
        &[0, 180],
    );
    let gray_alpha8 = make_png(
        2, 1, png::ColorType::GrayscaleAlpha, png::BitDepth::Eight, false, None, None,
        &[100, 128, 250, 255],
    );
    let pal_opaque = make_png(
        2, 2, png::ColorType::Indexed, png::BitDepth::Eight, false,
        Some(&[255, 0, 0, 0, 255, 0, 0, 0, 255]), None,
        &[0, 1, 2, 0],
    );
    let pal_trns = make_png(
        2, 2, png::ColorType::Indexed, png::BitDepth::Eight, false,
        Some(&[255, 0, 0, 0, 255, 0, 0, 0, 255]),
        Some(&[255, 128, 0]),
        &[0, 1, 2, 1],
    );
    // 16-bit PNGs with non-0x0101 values to expose rounding vs truncation!
    let rgba16_px: Vec<u8> = [
        0x1280u16, 0x7f80, 0x80ff, 0xfe80,
        0x0080, 0x01ff, 0xab55, 0x40c0,
    ].iter().flat_map(|v| v.to_be_bytes()).collect();
    let rgba16 = make_png(
        2, 1, png::ColorType::Rgba, png::BitDepth::Sixteen, false, None, None, &rgba16_px,
    );
    let gray16_px: Vec<u8> = [0x0080u16, 0x80c0]
        .iter().flat_map(|v| v.to_be_bytes()).collect();
    let gray16 = make_png(
        2, 1, png::ColorType::Grayscale, png::BitDepth::Sixteen, false, None, None, &gray16_px,
    );
    let interlaced = build_interlaced_rgba8_2x2();
    let ico_png = build_ico(vec![(2, 2, 32, rgba8.clone())]);
    // 32bpp BGRA with nonzero alpha
    let ico_32_alpha = build_ico(vec![(
        2, 2, 32,
        build_dib_32(2, 2, &[255, 0, 0, 128, 0, 255, 0, 255, 0, 0, 255, 200, 10, 20, 30, 0], &[0, 0, 0, 0, 0, 0, 0, 0]),
    )]);
    // 32bpp BGRA with ALL alpha == 0 + AND mask
    let ico_32_mask = build_ico(vec![(
        2, 2, 32,
        build_dib_32(2, 2, &[255, 0, 0, 0, 0, 255, 0, 0, 0, 0, 255, 0, 10, 20, 30, 0], &[0x40, 0, 0, 0, 0x00, 0, 0, 0]),
    )]);
    let ico_24 = build_ico(vec![(2, 2, 24, build_dib_24_2x2())]);
    let ico_8 = build_ico(vec![(2, 2, 8, build_dib_8_2x2())]);
    let ico_multi = build_ico(vec![
        (1, 1, 32, make_png(1, 1, png::ColorType::Rgba, png::BitDepth::Eight, false, None, None, &[1, 2, 3, 255])),
        (2, 2, 32, rgba8.clone()),
    ]);
    let jpeg_header = vec![0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, b'J', b'F', b'I', b'F', 0x00, 0x01];
    let gif_header = b"GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;".to_vec();

    // New PR 205 review cases:
    // 1. 32bpp DIB with alpha=255 AND mask bit=1 (must become transparent in image 0.25.10!)
    let ico_32_opaque_mask = build_ico(vec![(
        1, 1, 32,
        build_dib_32(1, 1, &[0x10, 0x20, 0x30, 0xff], &[0x80, 0, 0, 0]),
    )]);
    // 2. Entry choice: 8x8@32bpp vs 16x16@24bpp (image 0.25.10 chooses higher bit depth: 8x8@32!)
    let ico_depth_over_size = build_ico(vec![
        (16, 16, 24, build_dib_32(16, 16, &vec![0u8; 16 * 16 * 4], &vec![0u8; 16 * 4])),
        (8, 8, 32, build_dib_32(8, 8, &[255u8, 0, 0, 255].repeat(64), &vec![0u8; 8 * 4])),
    ]);
    // 3. 2bpp palette DIB (4 pixels per byte, MSB-first)
    let mut dib2 = Vec::new();
    dib2.extend_from_slice(&40u32.to_le_bytes());
    dib2.extend_from_slice(&4i32.to_le_bytes());
    dib2.extend_from_slice(&2i32.to_le_bytes()); // 2*h
    dib2.extend_from_slice(&1u16.to_le_bytes());
    dib2.extend_from_slice(&2u16.to_le_bytes());
    dib2.extend_from_slice(&0u32.to_le_bytes());
    dib2.extend_from_slice(&8u32.to_le_bytes());
    dib2.extend_from_slice(&[0u8; 8]);
    dib2.extend_from_slice(&4u32.to_le_bytes());
    dib2.extend_from_slice(&0u32.to_le_bytes());
    // 4-color palette BGRA: red, green, blue, white
    dib2.extend_from_slice(&[0, 0, 255, 0, 0, 255, 0, 0, 255, 0, 0, 0, 255, 255, 255, 0]);
    // 1 row: indices 0,1,2,3 -> 0b00_01_10_11 = 0x1b, padded to 4 bytes
    dib2.extend_from_slice(&[0x1b, 0, 0, 0]);
    // AND mask: pixel 3 transparent (0x10)
    dib2.extend_from_slice(&[0x10, 0, 0, 0]);
    let ico_2bpp = build_ico(vec![(4, 1, 2, dib2)]);
    // 4. 16bpp RGB555 DIB
    let mut dib16 = Vec::new();
    dib16.extend_from_slice(&40u32.to_le_bytes());
    dib16.extend_from_slice(&2i32.to_le_bytes());
    dib16.extend_from_slice(&2i32.to_le_bytes());
    dib16.extend_from_slice(&1u16.to_le_bytes());
    dib16.extend_from_slice(&16u16.to_le_bytes());
    dib16.extend_from_slice(&0u32.to_le_bytes());
    dib16.extend_from_slice(&8u32.to_le_bytes());
    dib16.extend_from_slice(&[0u8; 16]);
    // Pixel 0: pure red (31<<10 = 0x7c00), Pixel 1: mid green (16<<5 = 0x0200)
    dib16.extend_from_slice(&0x7c00u16.to_le_bytes());
    dib16.extend_from_slice(&0x0200u16.to_le_bytes());
    dib16.extend_from_slice(&[0x00, 0, 0, 0]); // AND mask
    let ico_16bpp = build_ico(vec![(2, 1, 16, dib16)]);
    // 5. ICO top-down (negative biHeight)
    let mut dib_td = build_dib_32(1, 2, &[0, 0, 255, 255, 255, 0, 0, 255], &[0, 0, 0, 0, 0, 0, 0, 0]);
    dib_td[8..12].copy_from_slice(&(-4i32).to_le_bytes());
    let ico_top_down = build_ico(vec![(1, 2, 32, dib_td)]);
    // 6. ICO width=0 (means 256)
    let ico_width_zero = build_ico(vec![(
        0, 1, 32,
        build_dib_32(256, 1, &[1, 2, 3, 255].repeat(256), &vec![0u8; 32]),
    )]);
    // 7. ICO embedded RGB8 PNG (must be rejected)
    let ico_reject_rgb_png = build_ico(vec![(2, 1, 24, make_png(2, 1, png::ColorType::Rgb, png::BitDepth::Eight, false, None, None, &[1, 2, 3, 4, 5, 6]))]);
    // 8. ICO dimension mismatch (entry 2x2, PNG 1x1)
    let ico_reject_dim_mismatch = build_ico(vec![(2, 2, 32, make_png(1, 1, png::ColorType::Rgba, png::BitDepth::Eight, false, None, None, &[1, 2, 3, 255]))]);
    // 9. ICO short pixel data
    let ico_reject_short_data = build_ico(vec![(2, 2, 32, build_dib_32(2, 2, &[1, 2, 3, 4], &[]))]);
    // 10. 16-bit RGB PNG (non-0x0101 values exposing rounding)
    let rgb16_px: Vec<u8> = [0x01ffu16, 0x7f80, 0x80ff, 0x0080, 0xfe80, 0xab55]
        .iter().flat_map(|v| v.to_be_bytes()).collect();
    let png_rgb16 = make_png(2, 1, png::ColorType::Rgb, png::BitDepth::Sixteen, false, None, None, &rgb16_px);
    // 11. PNG with bad CRC in ancillary tEXt chunk (accepted by Rust png crate)
    let mut png_bad_anc_crc = {
        let mut out = Vec::new();
        let mut enc = png::Encoder::new(&mut out, 1, 1);
        enc.set_color(png::ColorType::Rgba);
        enc.set_depth(png::BitDepth::Eight);
        enc.add_text_chunk("k".into(), "v".into()).unwrap();
        let mut w = enc.write_header().unwrap();
        w.write_image_data(&[10, 20, 30, 255]).unwrap();
        drop(w);
        out
    };
    if let Some(pos) = png_bad_anc_crc.windows(4).position(|w| w == b"tEXt") {
        let len = u32::from_be_bytes(png_bad_anc_crc[pos-4..pos].try_into().unwrap()) as usize;
        png_bad_anc_crc[pos + 4 + len] ^= 0xff;
    }
    // 12. Review reproducer: 1x2 32-bit BI_RGB top-down (biHeight=-4) with first AND bit set (expects alpha [255, 0]).
    let make_repro = |height: i32| -> Vec<u8> {
        let mut b = vec![0u8; 78];
        b[2] = 1; b[4] = 1; b[6] = 1; b[7] = 2; b[10] = 1; b[12] = 32;
        b[14] = 56; b[18] = 22; b[22] = 40; b[26] = 1;
        b[30..34].copy_from_slice(&height.to_le_bytes());
        b[34] = 1; b[36] = 32;
        b[65] = 255; b[69] = 255; b[70] = 128;
        b
    };
    let ico_top_down_mask_bottom = make_repro(-4);
    let ico_reject_unhalved_height = make_repro(2);
    // 13. 16-bit BI_BITFIELDS 5-6-5 with RGB masks (0xF800, 0x07E0, 0x001F).
    let mut dib16_565 = Vec::new();
    dib16_565.extend_from_slice(&40u32.to_le_bytes());
    dib16_565.extend_from_slice(&2i32.to_le_bytes());
    dib16_565.extend_from_slice(&2i32.to_le_bytes());
    dib16_565.extend_from_slice(&1u16.to_le_bytes());
    dib16_565.extend_from_slice(&16u16.to_le_bytes());
    dib16_565.extend_from_slice(&3u32.to_le_bytes()); // BI_BITFIELDS
    dib16_565.extend_from_slice(&8u32.to_le_bytes());
    dib16_565.extend_from_slice(&[0u8; 16]);
    dib16_565.extend_from_slice(&0xF800u32.to_le_bytes()); // R mask
    dib16_565.extend_from_slice(&0x07E0u32.to_le_bytes()); // G mask
    dib16_565.extend_from_slice(&0x001Fu32.to_le_bytes()); // B mask
    // Pixel 0: max red + mid green (31<<11 | 32<<5 = 0xFC00), Pixel 1: max green (63<<5 = 0x07E0)
    dib16_565.extend_from_slice(&0xFC00u16.to_le_bytes());
    dib16_565.extend_from_slice(&0x07E0u16.to_le_bytes());
    dib16_565.extend_from_slice(&[0u8; 4]); // AND mask
    let ico_dib16_bitfields_565 = build_ico(vec![(2, 1, 16, dib16_565)]);

    let mut images = vec![
        record_image("png_rgba8", rgba8),
        record_image("png_rgb8", rgb8),
        record_image("png_gray8", gray8),
        record_image("png_gray_alpha8", gray_alpha8),
        record_image("png_palette_opaque", pal_opaque),
        record_image("png_palette_trns", pal_trns),
        record_image("png_rgba16", rgba16),
        record_image("png_rgb16", png_rgb16),
        record_image("png_gray16", gray16),
        record_image("png_interlaced_rgba8", interlaced),
        record_image("png_bad_ancillary_crc", png_bad_anc_crc),
        record_image("ico_png_2x2", ico_png),
        record_image("ico_dib32_alpha", ico_32_alpha),
        record_image("ico_dib32_zero_alpha_mask", ico_32_mask),
        record_image("ico_dib32_opaque_mask", ico_32_opaque_mask),
        record_image("ico_depth_over_size", ico_depth_over_size),
        record_image("ico_dib24_mask", ico_24),
        record_image("ico_dib16_rgb555", ico_16bpp),
        record_image("ico_dib16_bitfields_565", ico_dib16_bitfields_565),
        record_image("ico_dib8_palette_mask", ico_8),
        record_image("ico_dib2_palette_mask", ico_2bpp),
        record_image("ico_top_down", ico_top_down),
        record_image("ico_top_down_mask_bottom", ico_top_down_mask_bottom),
        record_image("ico_width_zero_256", ico_width_zero),
        record_image("ico_multi_select_largest", ico_multi),
        record_image("ico_reject_rgb_png", ico_reject_rgb_png),
        record_image("ico_reject_dim_mismatch", ico_reject_dim_mismatch),
        record_image("ico_reject_short_data", ico_reject_short_data),
        record_image("ico_reject_unhalved_height", ico_reject_unhalved_height),
        record_image("reject_jpeg", jpeg_header),
        record_image("reject_gif", gif_header),
    ];

    // Helper: build 1x1 ICO with BI_BITFIELDS and configurable header size, bpp, masks, extra 12B skip, pixel.
    let build_bf_ico = |hdr_size: u32, bpp: u16, r: u32, g: u32, b: u32, a: u32, extra_12: bool, px: u32| -> Vec<u8> {
        let mut dib = vec![0u8; hdr_size as usize];
        dib[0..4].copy_from_slice(&hdr_size.to_le_bytes());
        dib[4..8].copy_from_slice(&1i32.to_le_bytes());
        dib[8..12].copy_from_slice(&2i32.to_le_bytes()); // 2*h
        dib[12..14].copy_from_slice(&1u16.to_le_bytes());
        dib[14..16].copy_from_slice(&bpp.to_le_bytes());
        dib[16..20].copy_from_slice(&3u32.to_le_bytes()); // BI_BITFIELDS
        if hdr_size >= 52 {
            dib[40..44].copy_from_slice(&r.to_le_bytes());
            dib[44..48].copy_from_slice(&g.to_le_bytes());
            dib[48..52].copy_from_slice(&b.to_le_bytes());
        } else {
            dib.extend_from_slice(&r.to_le_bytes());
            dib.extend_from_slice(&g.to_le_bytes());
            dib.extend_from_slice(&b.to_le_bytes());
        }
        if hdr_size >= 56 {
            dib[52..56].copy_from_slice(&a.to_le_bytes());
        }
        if extra_12 && hdr_size >= 108 {
            dib.extend_from_slice(&r.to_le_bytes());
            dib.extend_from_slice(&g.to_le_bytes());
            dib.extend_from_slice(&b.to_le_bytes());
        }
        if bpp == 16 {
            dib.extend_from_slice(&(px as u16).to_le_bytes());
            dib.extend_from_slice(&[0u8; 2]); // row pad to 4 bytes
        } else {
            dib.extend_from_slice(&px.to_le_bytes());
        }
        dib.extend_from_slice(&[0u8; 4]); // AND mask
        build_ico(vec![(1, 1, bpp, dib)])
    };

    // Exact review-pr205-65460aa.md reproducers:
    images.push(record_image("ico_bf_review_10bit", build_bf_ico(40, 32, 0x00003ff0, 0x000ffc00, 0x03ff0000, 0, false, 0x3ff80403)));
    images.push(record_image("ico_bf_review_gap", build_bf_ico(40, 32, 0x000000ff, 0x0000f0f0, 0x00ff0000, 0, false, 0xff102030)));
    images.push(record_image("ico_bf_review_zero", build_bf_ico(40, 32, 0x000000ff, 0x00000000, 0x00ff0000, 0, false, 0xff102030)));
    images.push(record_image("ico_bf_review_v5_with_12", build_bf_ico(124, 32, 0x00ff0000, 0x0000ff00, 0x000000ff, 0, true, 0xff102030)));
    images.push(record_image("ico_bf_review_v5_no_12", build_bf_ico(124, 32, 0x00ff0000, 0x0000ff00, 0x000000ff, 0, false, 0xff102030)));

    // Every valid BI_BITFIELDS header size (40, 52, 56, 108, 124) x {16, 32}bpp (including distinct R/G/B/A masks).
    for hdr in [40u32, 52, 56, 108, 124] {
        let extra = hdr == 108 || hdr == 124;
        let a32 = if hdr >= 56 { 0xff000000 } else { 0 };
        let a16 = if hdr >= 56 { 0x8000 } else { 0 };
        images.push(record_image(
            &format!("ico_bf_hdr{hdr}_32_rgba"),
            build_bf_ico(hdr, 32, 0x00ff0000, 0x0000ff00, 0x000000ff, a32, extra, 0x80112233),
        ));
        images.push(record_image(
            &format!("ico_bf_hdr{hdr}_16_rgba"),
            build_bf_ico(hdr, 16, 0x7c00, 0x03e0, 0x001f, a16, extra, 0x8000 | (19 << 10) | (7 << 5) | 25),
        ));
    }

    // Comprehensive mask width/shift sweep: 16bpp (len 1..=16) and 32bpp (len 1..=32) at every shift!
    // Testing R, G, B, and A masks cleanly with distinct non-trivial pixels.
    let make_mask = |len: u32, shift: u32| -> u32 {
        if len == 32 {
            u32::MAX
        } else {
            ((1u32 << len) - 1) << shift
        }
    };
    for bpp in [16u16, 32u16] {
        let max_len = bpp as u32;
        for len in 1..=max_len {
            let max_shift = max_len - len;
            for shift in 0..=max_shift {
                let m = make_mask(len, shift);
                // Put varying bit pattern inside pixel so top-8-bit extraction vs rounding is strictly tested.
                let px: u32 = if bpp == 16 { 0x5aa5 } else { 0x9b5a3cd7 };
                images.push(record_image(
                    &format!("ico_bf_{bpp}_len{len}_sh{shift}"),
                    build_bf_ico(40, bpp, m, 0x1, 0x1, 0, false, px),
                ));
            }
        }
        // Out-of-bounds mask (shift+len > bpp)
        let oob_mask = make_mask(4, max_len - 2);
        images.push(record_image(
            &format!("ico_bf_{bpp}_oob"),
            build_bf_ico(40, bpp, oob_mask, 0x1, 0x1, 0, false, 0xabcd),
        ));
        // Gap mask in R, G, B, A
        images.push(record_image(
            &format!("ico_bf_{bpp}_gap_r"),
            build_bf_ico(56, bpp, 0x05, 0x02, 0x04, 0, false, 0x0f),
        ));
        images.push(record_image(
            &format!("ico_bf_{bpp}_gap_a"),
            build_bf_ico(56, bpp, 0x01, 0x02, 0x04, 0x50, false, 0xff),
        ));
        // Zero masks for G, B, and A (R=0 already covered by review; include G=0, B=0, A=0 explicitly)
        images.push(record_image(
            &format!("ico_bf_{bpp}_zero_g"),
            build_bf_ico(56, bpp, 0x01, 0, 0x04, 0x08, false, 0xff),
        ));
        images.push(record_image(
            &format!("ico_bf_{bpp}_zero_b"),
            build_bf_ico(56, bpp, 0x01, 0x02, 0, 0x08, false, 0xff),
        ));
        images.push(record_image(
            &format!("ico_bf_{bpp}_zero_a"),
            build_bf_ico(56, bpp, 0x01, 0x02, 0x04, 0, false, 0xff),
        ));
        // Overlapping masks (allowed by image 0.25.10)
        images.push(record_image(
            &format!("ico_bf_{bpp}_overlap"),
            build_bf_ico(56, bpp, 0x00ff, 0x0ff0, 0x03c0, 0x00f0, false, 0x0abc),
        ));
    }

    // Also include invalid header sizes and palette clrUsed edge cases.
    for bad_hdr in [8u32, 16, 36, 44, 64, 100, 140] {
        let mut dib = vec![0u8; bad_hdr.max(4) as usize];
        dib[0..4].copy_from_slice(&bad_hdr.to_le_bytes());
        if bad_hdr >= 16 {
            dib[4..8].copy_from_slice(&1i32.to_le_bytes());
            dib[8..12].copy_from_slice(&2i32.to_le_bytes());
            dib[12..14].copy_from_slice(&1u16.to_le_bytes());
            dib[14..16].copy_from_slice(&32u16.to_le_bytes());
        }
        dib.extend_from_slice(&[0u8; 8]);
        images.push(record_image(&format!("ico_hdr_invalid_{bad_hdr}"), build_ico(vec![(1, 1, 32, dib)])));
    }
    // Core header (12 bytes) 24bpp
    {
        let mut dib = Vec::new();
        dib.extend_from_slice(&12u32.to_le_bytes());
        dib.extend_from_slice(&1u16.to_le_bytes());
        dib.extend_from_slice(&2u16.to_le_bytes());
        dib.extend_from_slice(&1u16.to_le_bytes());
        dib.extend_from_slice(&24u16.to_le_bytes());
        dib.extend_from_slice(&[0x33, 0x22, 0x11, 0x00]); // BGR + pad
        dib.extend_from_slice(&[0x00, 0, 0, 0]); // AND mask
        images.push(record_image("ico_hdr_core12_24bpp", build_ico(vec![(1, 1, 24, dib)])));
    }
    // Palette clrUsed smaller than index -> opaque black in Rust
    {
        let mut dib = vec![0u8; 40];
        dib[0..4].copy_from_slice(&40u32.to_le_bytes());
        dib[4..8].copy_from_slice(&2i32.to_le_bytes());
        dib[8..12].copy_from_slice(&2i32.to_le_bytes());
        dib[12..14].copy_from_slice(&1u16.to_le_bytes());
        dib[14..16].copy_from_slice(&8u16.to_le_bytes());
        dib[32..36].copy_from_slice(&1u32.to_le_bytes()); // clrUsed=1
        dib.extend_from_slice(&[0, 0, 255, 0]); // idx 0 = red
        dib.extend_from_slice(&[0, 2, 0, 0]); // px0=0 (red), px1=2 (outside clrUsed -> opaque black!)
        dib.extend_from_slice(&[0, 0, 0, 0]); // AND mask
        images.push(record_image("ico_pal_clrused_oob_idx", build_ico(vec![(2, 1, 8, dib)])));
    }
    // Palette clrUsed > 1<<bpp -> rejected by Rust
    {
        let mut dib = vec![0u8; 40];
        dib[0..4].copy_from_slice(&40u32.to_le_bytes());
        dib[4..8].copy_from_slice(&1i32.to_le_bytes());
        dib[8..12].copy_from_slice(&2i32.to_le_bytes());
        dib[12..14].copy_from_slice(&1u16.to_le_bytes());
        dib[14..16].copy_from_slice(&4u16.to_le_bytes());
        dib[32..36].copy_from_slice(&17u32.to_le_bytes()); // > 16!
        dib.extend_from_slice(&vec![0u8; 17 * 4 + 8]);
        images.push(record_image("ico_pal_clrused_exceeded", build_ico(vec![(1, 1, 4, dib)])));
    }

    let rec = Recordings {
        path_normalize,
        path_join,
        path_dirname,
        path_extname,
        path_basename,
        path_is_absolute,
        path_resolve_sample,
        dirs_os: std::env::consts::OS.into(),
        dirs_values,
        images,
    };

    let out_path = Path::new("../recordings.json");
    let mut f = std::fs::File::create(out_path).unwrap();
    f.write_all(serde_json::to_string_pretty(&rec).unwrap().as_bytes())
        .unwrap();
    f.write_all(b"\n").unwrap();
    println!("wrote {}", out_path.display());
}
