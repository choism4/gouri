# Tauri 2.12.7 Window / Window Plugin Oracle

Records reference outputs from the unmodified `tauri = 2.12.7` crate with its
`test` feature (`MockRuntime`, no GUI window) into `../window_compare.jsonl`.

## Reproduce from a fresh `git archive`

```sh
cd internal/port/tauri/testdata/window_cmp
CARGO_TARGET_DIR=/path/to/your-target cargo run --offline
```

(Drop `--offline` if the crates are not yet cached locally.)

The program writes only to `../window_compare.jsonl` (below `testdata/`).

## What this comparison cannot cover

- Real OS window creation, native handles (`HWND`, `NSWindow`, `NSView`,
  `GTKWindow`, `DefaultVBox`), menus, vibrancy effects, progress bars, and
  badge counts (mocked in `MockRuntime`).
- Native `WindowBuilder` setter execution order inside `tauri-runtime-wry`
  (verified directly in Go unit tests with a recording fake runtime).
- Real WebView drag-region DOM mouse event delivery for `drag.js`.
- Platform-specific IPC commands gated to another OS at compile time
  (`set_badge_label` on macOS, `set_overlay_icon` on Windows,
  `activity_name` on Android, `scene_identifier` on iOS).
- Exact serde error wording for nested struct/enum validation failures
  (Go tests compare ok/err classification and `invalid args` / `WindowNotFound`
  prefix structure, not verbatim Rust Debug escaping).
- `set_effects` with non-null or null values invokes `window-vibrancy` against
  `MockRuntime`'s null `NSWindow` pointer on macOS (SIGSEGV); `set_effects_ok`
  and `set_effects_null` are therefore recorded as `ipc_serde_only` checks via
  `serde_json::from_value::<Option<WindowEffectsConfig>>`, while
  `set_effects_missing_effects` runs through full IPC dispatch.
