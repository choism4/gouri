# tauri-protocol differential generator

This directory holds the Rust harness that generated the differential fixtures committed under:

- `internal/port/httprange/testdata/http_range.jsonl.gz`
- `internal/port/tauri/protocol/testdata/protocol_{mod,tauri,isolation,asset}.jsonl.gz`
- `internal/port/tauri/ipc/testdata/format_callback.jsonl.gz`

The harness compiles the unmodified `tauri 2.12.7`, `http-range 0.1.5`, `serialize-to-javascript 0.1.2`, `percent-encoding 2.3.2`, and `serde_json 1.0.154` source files via `#[path = ...]` against minimal `tauri-utils` and runtime stubs.

## Usage

Unpack the pinned crates from crates.io (checksums in `port/upstream.json` and `tauri 2.12.7/Cargo.lock`), then pass their paths via environment variables or place them next to `cmp/`:

```sh
cargo run --release --manifest-path port/reference/tauri-protocol/cmp/Cargo.toml
```

## Stub limitations

- `SafePathBuf`, `scope::fs::Scope`, `MimeType::parse`, `AppManager`, `set_csp`, and `IsolationJavascriptRuntime` are minimal stubs for interfaces owned by other translation slices.
- In `tauri_utils_stub`, `IsolationJavascriptRuntime::render` must return `serialize_to_javascript::Serialized`, which has no public raw constructor outside its crate. Real Tauri leaves HTML intact and replaces only template placeholders (for example `__TEMPLATE_origin__ -> JSON.parse('"tauri://localhost"')`); the stub's outer `JSON.parse(...)` wrapper is strictly a stub artifact.
