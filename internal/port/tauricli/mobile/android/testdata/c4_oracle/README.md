# Slice C4 Rust Oracle

Records deterministic outputs from unmodified crates pinned by `tauri-cli 2.12.6`:
- `sublime_fuzzy 0.7` (`best_match`)
- `url 2` (`Url::parse`, `host`, `port_or_known_default`, `set_ip_host`)
- `serde_json 1`

## Regenerating

Run from this directory (writes only below this directory):

```sh
CARGO_HOME=./.cargo-home CARGO_TARGET_DIR=./.target cargo run --offline > recordings.json
```

(On first run without cached crates, omit `--offline`.)

Delete `./.cargo-home` and `./.target` afterwards when cleaning up caches.

## Scope / Limitations

`tauri-cli 2.12.6` exposes `dev`, `run`, `android_studio_script`, `device_prompt`, and
`write_options`/`fetch_options` as private functions inside a CLI crate coupled to
`adb`, emulators, Android Studio, and interactive terminals. Those orchestration flows
are covered by headless Go unit tests, real loopback WebSocket JSON-RPC tests, and
real subprocess interruption tests on macOS and Windows.
