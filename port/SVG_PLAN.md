# SVG Icon Input Port Plan (`tauri-cli 2.12.6 src/icon.rs`)

Planning document only — no code changes. All versions, line counts, and function counts were measured directly from `tauri-cli 2.12.6`'s `Cargo.toml` / `Cargo.lock` and the exact published crate sources from crates.io.

## 1. What `tauri-cli 2.12.6` Uses for SVG

`tauri-cli 2.12.6/Cargo.toml` line 246 declares:

```toml
[dependencies.resvg]
version = "0.47"
```

Default features of `resvg 0.47.0` enable `text`, `system-fonts`, `memmap-fonts`, and `raster-images`. `src/icon.rs` imports `resvg::{tiny_skia, usvg}` and uses only these entry points:

- `read_source` (`src/icon.rs:174-187`):
  - `usvg::fontdb::Database::new()` + `fontdb.load_system_fonts()`
  - `usvg::Options { resources_dir, fontdb: Arc::new(fontdb), ..Default::default() }`
  - `usvg::Tree::from_data(&svg_data, &opt)`
- `rasterize_svg` (`src/icon.rs:237-274`):
  - `tree.size()`
  - `tiny_skia::Transform::from_scale(scale, scale).post_translate(-off_x * scale, -off_y * scale)`
  - `tiny_skia::Pixmap::new(size, size)`
  - `resvg::render(tree, transform, &mut pixmap.as_mut())`
  - `pixmap.pixel(x, y).unwrap().demultiply()`

### Exact crate versions in `tauri-cli 2.12.6/Cargo.lock`

| Crate | Version | Role |
|---|---|---|
| `resvg` | `0.47.0` | SVG tree renderer, clipping, masking, images, filters |
| `usvg` | `0.47.0` | SVG XML/CSS parser, simplification tree, text layout |
| `tiny-skia` | `0.12.0` | 2D CPU rasterizer, edge clipper, scan converter, shaders, blitter |
| `tiny-skia-path` | `0.12.0` | Path builder, stroker, dasher, geometry, transforms |
| `svgtypes` | `0.16.1` | SVG micro-syntaxes (path data, transform, color, length, viewBox, etc.) |
| `fontdb` | `0.23.0` | System font discovery and matching |
| `roxmltree` | `0.21.1` | XML tokenizer and read-only DOM tree |
| `simplecss` | `0.2.2` | CSS stylesheet and selector parser |
| `data-url` | `0.3.1` | `data:` URI decoding (embedded images/fonts) |
| `kurbo` | `0.13.1` | Bezier/curve geometry (used by `svgtypes`/`usvg`) |
| `rustybuzz` | `0.20.1` | OpenType text shaping (`usvg` `text` feature) |
| `ttf-parser` | `0.25.1` | TrueType/OpenType font parsing (`usvg`/`fontdb`) |
| `unicode-bidi` | `0.3.18` | Bidirectional text reordering (`usvg` `text` feature) |
| `unicode-script` | `0.5.7` | Unicode script detection (`usvg` `text` feature) |
| `unicode-vo` | `0.1.0` | Vertical orientation tables (`usvg` `text` feature) |
| `fontconfig-parser` | `0.5.7` | Linux fontconfig parsing (`fontdb` `system-fonts`) |
| `imagesize` | `0.14.0` | Embedded raster image dimensions (`usvg`) |
| `gif` / `image-webp` / `zune-jpeg` | `0.14.2` / `0.2.4` / `0.5.15` | Embedded non-PNG raster images (`resvg` `raster-images`) |

## 2. Size of the Needed Crates (Functions and Lines)

Counts exclude `#[cfg(test)]` sections and CLI-only / writer-only files (`resvg/src/main.rs`, `usvg/src/main.rs`, `usvg/src/writer.rs`, `roxmltree/src/tokenizer_tests.rs`). "Code" counts non-blank, non-`//`-comment lines.

### Split A — Parser (XML, CSS, SVG micro-syntaxes, `usvg` conversion & tree)

| Crate / module | Total lines | Code lines | Functions |
|---|---:|---:|---:|
| `roxmltree 0.21.1` (`lib.rs`, `parse.rs`, `tokenizer.rs`) | 2,630 | 1,929 | 115 |
| `simplecss 0.2.2` | 1,518 | 1,154 | 70 |
| `data-url 0.3.1` | 755 | 559 | 32 |
| `svgtypes 0.16.1` | 3,917 | 2,787 | 150 |
| `usvg 0.47.0/src/parser/` (19 files: `svgtree`, `converter`, `paint_server`, `filter`, `text`, `marker`, `image`, `use_node`, `shapes`, `style`, `mask`, `clippath`, `switch`, `units`, `options`, `mod`) | 10,097 | 8,080 | 338 |
| `usvg 0.47.0/src/tree/` (normalized scene graph) | 3,883 | 2,454 | 317 |
| **Parser subtotal** | **22,800** | **16,963** | **1,022** |

Notes: `usvg/src/main.rs` (514 lines, 13 fns) and `usvg/src/writer.rs` (1,591 lines, 50 fns) are not needed.

### Split B — Geometry (paths, transforms, stroking, dashing, curves)

| Crate / module | Total lines | Code lines | Functions |
|---|---:|---:|---:|
| `tiny-skia-path 0.12.0` (`stroker`, `path_geometry`, `path_builder`, `transform`, `path`, `scalar`, `rect`, `dash`, SIMD helpers) | 5,310 | 3,802 | 346 |
| `kurbo 0.13.1` (full crate; `svgtypes`/`usvg` use a subset: `bezpath`, `cubicbez`, `quadbez`, `arc`, `affine`, `rect`, `point`, `vec2`, `svg`) | 14,901 | 9,886 | 833 |
| **Geometry subtotal (full crates)** | **20,211** | **13,688** | **1,179** |

Note: a targeted port of only the `kurbo` types actually called by `usvg 0.47.0` and `svgtypes 0.16.1` can shrink the `kurbo` slice materially, though exact tree-shaking requires tracing call sites before coding.

### Split C — Rasterizer (`tiny-skia` + `resvg` rendering & filters)

| Crate / module | Total lines | Code lines | Functions |
|---|---:|---:|---:|
| `tiny-skia 0.12.0` (`pipeline` 3,195, `wide` 2,385, `scan` 2,284, `shaders` 1,275, `path64` 850, `painter` 679, `pixmap` 612, `edge_clipper` 569, `edge` 565, `color` 547, `mask` 404, `edge_builder` 351, `line_clipper` 308, `path_geometry` 283, `alpha_runs` 233, rest) | 15,154 | 11,361 | 758 |
| `resvg 0.47.0` core (`render`, `path`, `image`, `clip`, `mask`, `geom`, `lib`) | 843 | 671 | 31 |
| `resvg 0.47.0/src/filter/` (11 files: `mod` 1,140, `lighting` 489, `box_blur` 336, `turbulence` 304, `iir_blur` 147, `convolve_matrix` 111, `color_matrix` 110, `morphology` 73, `component_transfer` 72, `displacement_map` 64, `composite` 52) | 2,898 | 2,251 | 108 |
| **Rasterizer subtotal** | **18,895** | **14,283** | **897** |

Note: `resvg/src/main.rs` (840 lines, 24 fns) is not needed. In `tiny-skia`, `wide/` (2,385 lines, 156 fns) implements SIMD wrappers; a pure-Go port can replace it with scalar `float32`/`uint32` operations matching the exact lane arithmetic.

### Split D — Text & System Fonts (needed only for SVGs containing `<text>`)

| Crate / module | Total lines | Code lines | Functions |
|---|---:|---:|---:|
| `fontdb 0.23.0` | 1,381 | 937 | 51 |
| `usvg 0.47.0/src/text/` | 2,790 | 2,024 | 110 |
| **Measured subtotal (excluding external shaping/font crates)** | **4,171** | **2,961** | **161** |

Not measured line-by-line here: `ttf-parser 0.25.1`, `rustybuzz 0.20.1`, `unicode-bidi 0.3.18`, `unicode-script 0.5.7`, `unicode-vo 0.1.0`, and `fontconfig-parser 0.5.7` (together comparable to or larger than the entire rasterizer; `rustybuzz` is a full HarfBuzz port).

### Grand Total (excluding text shaping crates and image decoders)

| Layer | Total lines | Code lines | Functions |
|---|---:|---:|---:|
| Parser | 22,800 | 16,963 | 1,022 |
| Geometry | 20,211 | 13,688 | 1,179 |
| Rasterizer | 18,895 | 14,283 | 897 |
| Text/fonts (`fontdb` + `usvg/text` only) | 4,171 | 2,961 | 161 |
| **Total measured** | **66,077** | **48,895** | **3,259** |

Even **without** `<text>` shaping (`rustybuzz` / `ttf-parser` / `unicode-*`) or embedded JPEG/GIF/WebP decoders, an exact translation of the `resvg 0.47.0` + `usvg 0.47.0` + `tiny-skia 0.12.0` stack is roughly **~49k lines of non-comment Rust (~3,250 functions)** — larger than the rest of the `tauri-cli` port combined.

## 3. What an Exact Translation Requires

- **Decision (decided)**: SVG input is **deferred** for now (remains an open gap in `port/README.md`, `port/ledger/tauri-cli/src/icon.tsv`, and `ErrSVGUnsupported`). **When SVG is implemented, `<text>` support IS in scope**, because the goal is the exact same rendered picture as upstream `tauri-cli 2.12.6`.

1. **Pixel-exact float32 & premultiplied-alpha semantics**:
   - `tiny-skia` operates strictly on premultiplied `RGBA8` (`PremultipliedColorU8`) with fixed-point (`FDot6` / `FDot16`) edge stepping and `float32` non-fused arithmetic.
   - `rasterize_svg` in `src/icon.rs:270-274` demultiplies each pixel from `tiny_skia::Pixmap` via `demultiply()` before returning `DynamicImage::ImageRgba8`, which is then passed straight into the existing PNG/ICO/ICNS/iOS/Android pipeline.
   - Every intermediate `tiny-skia` stage (blending, gradients, patterns, anti-aliased coverage, clip/mask alpha multiplication, filter linearRGB/sRGB conversions) must match Rust's `f32`/`u8` rounding and truncation rules — tested against unmodified `resvg 0.47.0` / `tauri-cli 2.12.6` in Linux CI.
2. **Existing Go boundary**:
   - `internal/port/tauricli/icon/icon.go` already keeps `Source` as an interface with `SVGSource{Path, Fit}` and `ErrSVGUnsupported`. Adding the renderer later plugs directly into `readSource`, `fitToSquare`, and `SVGSource.resizeExact` without changing callers or the PNG pipeline.
3. **Embedded raster images and `<text>` scope**:
   - Full parity with `tauri-cli 2.12.6` default features includes: (a) `<text>` via `fontdb` + `rustybuzz` + `ttf-parser` + `unicode-bidi/script/vo` + `fontconfig-parser` (**in scope** when SVG is implemented), and (b) embedded JPEG/GIF/WebP via `zune-jpeg` / `gif` / `image-webp` (`image/jpeg` and `image/gif` exist in Go stdlib, WebP does not — decide before starting `<image>` whether to translate `image-webp` or defer it separately).
   - Non-text SVG (shapes, paths, transforms, gradients, clipPath, mask, groups, embedded PNG, filters) lands first in Slices S1–S5, with `<text>` following in Slice S6; ledger rows for `<text>` stay `missing` until Slice S6 matches upstream `tauri-cli 2.12.6`.
   - Also keep `tiny-skia`'s `wide/` SIMD abstraction scalar in pure Go (no Cgo, no external binaries).

## 4. Suggested Slice Order

1. **Slice S1 — `roxmltree` + `simplecss` + `data-url` + `svgtypes`** (~8.8k lines / ~367 fns):
   - Zero-dependency pure Go XML tokenizer/tree, CSS selector parser, `data:` URI decoder, and SVG attribute micro-syntaxes.
   - Compare parsed outputs against unmodified Rust crates on official SVG test fixtures.
2. **Slice S2 — `tiny-skia-path` + needed `kurbo` subset** (~5.3k lines `tiny-skia-path` + trimmed `kurbo` subset):
   - Path builder, transforms, rects, bezier/arc flattening, dashing, and stroker.
   - Compare flattened/stroked path coordinates bit-for-bit against Rust.
3. **Slice S3 — `tiny-skia` core rasterizer (scalar)** (~12.8k lines excluding SIMD `wide/`):
   - `pixmap`, `color`, `geom`, `fixed_point`, `alpha_runs`, `edge`, `edge_builder`, `edge_clipper`, `line_clipper`, `path64`, `scan`, `shaders` (solid/linear/radial/pattern), `pipeline` (blend modes + premultiplied compositing), `mask`, `painter`.
   - Compare rendered `Pixmap` RGBA buffers pixel-by-pixel against `tiny-skia 0.12.0`.
4. **Slice S4 — `usvg` parser + tree (non-text)** (~14k lines excluding `writer.rs`, `main.rs`, `text/`):
   - `svgtree`, `units`, `style`, `shapes`, `use_node`, `paint_server`, `clippath`, `mask`, `marker`, `image` (PNG first), `switch`, `converter`, `tree`.
   - Plug into `SVGSource` and compare non-text SVG outputs against `resvg 0.47.0` / `tauri-cli 2.12.6`.
5. **Slice S5 — `resvg` core renderer + `filter/`** (~3.7k lines / ~139 fns):
   - Core rendering (`render`, `path`, `image`, `clip`, `mask`, `geom`), then SVG filter primitives (`box_blur`, `iir_blur`, `color_matrix`, `component_transfer`, `composite`, `convolve_matrix`, `displacement_map`, `morphology`, `turbulence`, `lighting`).
   - Compare filtered SVG icons pixel-by-pixel against `tauri-cli 2.12.6` in Linux CI (including `--fit cover` and `--fit contain`, and `svg_zero_size_is_an_error`).
6. **Slice S6 — `fontdb` + `usvg/text` + shaping (`rustybuzz` / `ttf-parser` / `unicode-*`)**:
   - Required for full parity (`<text>` is in scope): port `rustybuzz 0.20.1` + `ttf-parser 0.25.1` + `fontdb 0.23.0` + `fontconfig-parser` + `unicode-bidi/script/vo` in pure Go and compare rendered `<text>` SVG icons pixel-by-pixel against unmodified `tauri-cli 2.12.6`.
7. **Slice S7 — Wire `SVGSource` in `internal/port/tauricli/icon/icon.go` and update `port/ledger/tauri-cli/src/icon.tsv`**:
   - Flip `rasterize_svg` and the 3 SVG test rows from `missing` to `translated` / `ported` only once Linux CI matches unmodified `tauri-cli 2.12.6` (including `<text>`).
   - Remove the SVG entry from `port/README.md` `## Known gaps` only when full parity is green.
