# Tauri 2.12.7 Path / Image Oracle

Records reference outputs from the unmodified upstream crates (`dirs = 7.0.0`,
`dunce = 1.0.5`, `image = 0.25.10` with `default-features = false` and
`features = ["png", "ico"]`, `png = 0.17.16`) into `../recordings.json`.

## Reproduce from a fresh `git archive`

```sh
cd internal/port/tauri/testdata/oracle
HOME=/Users/example cargo run --release
```

(Pass `--offline` if crates are already cached locally, and set
`CARGO_TARGET_DIR` if you want build artifacts outside this directory.)

The program writes only to `../recordings.json` (below `testdata/`).

## What this comparison cannot cover

- Windows Known Folder API calls (`SHGetKnownFolderPath`) on macOS/Linux hosts
  (tested via native Windows test execution and synthetic `OSEnv` fakes).
- Linux `xdg-user-dirs` file parsing with live desktop sessions (covered via
  synthetic `ParseXDGUserDirs` tests matching `dirs-sys 0.5.0`).
- Windows `Image::from_icon_resource` / `LoadImageW` / GDI bitmap extraction
  (marked `missing` in the port ledger; headless slice).
- `tauri-utils` `platform.rs::bundle_type()` binary-patched static variable.
- Interactive window, tray, and webview script injection.
