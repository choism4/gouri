# tauri-protocol differential generator

This directory holds the Rust harness that generated the differential fixtures committed under:

- `internal/port/httprange/testdata/http_range.jsonl.gz`
- `internal/port/tauri/protocol/testdata/protocol_{mod,tauri,isolation,asset}.jsonl.gz`
- `internal/port/tauri/ipc/testdata/format_callback.jsonl.gz`

The harness compiles the unmodified `tauri 2.12.7`, `http-range 0.1.5`, `serialize-to-javascript 0.1.2`, `percent-encoding 2.3.2`, and `serde_json 1.0.154` source files via `build.rs`-generated `#[path = ...]` mounts against minimal `tauri-utils` and runtime stubs.

## Usage

Unpack `tauri-2.12.7` from crates.io (checksum in `port/upstream.json`). Either place it at `port/reference/tauri-2.12.7` or set `TAURI_SRC_DIR` to its directory, then run from either the repository root or `port/reference/tauri-protocol/cmp`:

```sh
TAURI_SRC_DIR=/path/to/tauri-2.12.7 \
  cargo run --release --manifest-path port/reference/tauri-protocol/cmp/Cargo.toml
```

All outputs and temporary files stay strictly inside `port/reference/tauri-protocol/cmp/generated/` (never outside the repository). Temporary asset files are created under `generated/tmpfiles` with an absolute path and removed when the run completes.

## Stub limitations

- `SafePathBuf`, `scope::fs::Scope`, `MimeType::parse`, `AppManager`, `set_csp`, and `IsolationJavascriptRuntime` are minimal stubs for interfaces owned by other translation slices.
- In `tauri_utils_stub`, `IsolationJavascriptRuntime::render` must return `serialize_to_javascript::Serialized`, which has no public raw constructor outside its crate. Real Tauri leaves HTML intact and replaces only template placeholders (for example `__TEMPLATE_origin__ -> JSON.parse('"tauri://localhost"')`); the stub's outer `JSON.parse(...)` wrapper is strictly a stub artifact retained so the committed `protocol_isolation.jsonl.gz` fixture reproduces byte for byte.
