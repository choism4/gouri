# Tauri 2.12.7 Command-Registration Oracle

Records reference IPC answers from the unmodified `tauri = 2.12.7` crate
(`default-features = false`, `features = ["test", "image-png", "image-ico", "devtools"]`)
using its built-in `MockRuntime` into `../commands_recordings.json`.

## Reproduce from a fresh `git archive`

```sh
cd internal/port/tauri/testdata/commands_oracle
CARGO_TARGET_DIR=/path/to/your-cargo-target cargo run --locked
```

(Pass `--offline` if crates are already cached locally. Do not run `cargo clean`
when sharing a Cargo cache directory.)

The program writes only to `../commands_recordings.json` (below `testdata/`).

## What this comparison cannot cover

- `MockRuntime::request_exit`, `MockRuntime::set_theme`,
  `MockRuntime::fetch_data_store_identifiers`, and
  `MockRuntime::remove_data_store` are `unimplemented!()` / `todo!()` in
  `tauri 2.12.7`'s mock runtime; valid calls to `plugin:app|exit`,
  `plugin:app|set_app_theme` (including `null`),
  `plugin:app|fetch_data_store_identifiers`, and `plugin:app|remove_data_store`
  are therefore not executed against the mock runtime (their argument-error
  paths are recorded).
- `tauri::plugin::Builder::js_init_script` keeps the script private inside
  `PluginStore`, so plugin init scripts (`path/init.js`, `webview/scripts/print.js`,
  `webview/scripts/toggle-devtools.js`) are compared byte-for-byte directly
  against the upstream template files in Go tests.
- Platform-gated branches for operating systems other than the recording host
  (e.g. non-macOS `app_show`/`app_hide`/`set_dock_visibility`, non-Apple data
  store commands, mobile omission of desktop `webview` commands, and Android
  `register_android_plugin` setup hooks).
- Real native window/webview creation (`create_webview_window` with a fresh
  label is not invoked beyond duplicate-label and arg-error checks because
  native behavior differs from `MockRuntime`).
- `plugin:webview|reparent` onto the caller's own `WebviewWindow` deadlocks
  inside `tauri 2.12.7` `MockRuntime` when called synchronously via
  `get_ipc_response` (argument-error, unknown-window no-op, and
  unknown-webview cases are recorded).
- `tauri::utils::platform::bundle_type()` binary-patched static variable
  (always `null` in unpatched builds).
