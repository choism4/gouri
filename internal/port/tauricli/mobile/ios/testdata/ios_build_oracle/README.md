# iOS Build Rust Oracle

Records deterministic outputs from the unmodified crates and rules pinned by
`tauri-cli 2.12.6` and `tauri-macos-sign 2.4.3`:

- `base64 0.22` (whitespace stripping & decode acceptance/rejection)
- `CertificateFormat::detect` (PKCS#12 vs PEM sequence detection)
- `regex 1` (Apple developer common name capture regex)
- `plist 1` (XML parsing & shallow dictionary merge matching `src/helpers/plist.rs`)
- `ExportMethod` names and the Xcode 15.4 version threshold rules

## Regenerating

Run from this directory (writes only below this directory):

```sh
CARGO_HOME=./.cargo-home CARGO_TARGET_DIR=./.target cargo run --offline > recordings.json
```

(On first run without cached crates, omit `--offline`.)

Remove `./.cargo-home` and `./.target` directly by path when cleaning up; do not run `cargo clean`.

## Scope / Limitations

`tauri-cli 2.12.6` exposes `ios::build::run`, `run_build`, `create_ipa`,
`auth_credentials_from_env`, `xcode_script::command`, `validate_lib`, and
`tauri-macos-sign`'s keychain/provisioning helpers as private functions or
macOS-only integrations coupled to `xcodebuild`, `security`, `codesign`, and
the login keychain. Those orchestration paths are covered by headless Go unit
tests using fakes (never touching the login keychain), real loopback WebSocket
options server tests, and real ZIP/Mach-O archive tests on macOS and Windows.
