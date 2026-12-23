# Tauri Utils 2.10.4 Color Decoder Oracle

Records reference outputs and error texts from the unmodified
`tauri-utils = 2.10.4` crate for every `InnerColor` / `Color` form
(hex string, RGB/RGBA array, RGB/RGBA object, duplicate keys, unknown fields,
invalid inputs) through both `backgroundColor` and `windowEffects.color` into
`../color_compare.jsonl`.

## Reproduce from a fresh `git archive`

```sh
cd internal/port/tauriutils/testdata/color_cmp
CARGO_TARGET_DIR=/path/to/your-target cargo run --offline
```

(Drop `--offline` if crates are not yet cached locally.)

The program writes only to `../color_compare.jsonl` (below `testdata/`).
