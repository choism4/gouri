# tauri IPC comparison oracle

This directory holds the Rust harness that generated the differential fixtures
committed under `internal/port/tauri/ipc/testdata/`:

- `ipc_mod.jsonl.gz`
- `ipc_command.jsonl.gz`
- `ipc_channel.jsonl.gz`
- `ipc_capability_builder.jsonl.gz`

The harness compiles the unmodified `tauri 2.12.7` source files
`src/ipc/{mod,command,channel,capability_builder,format_callback}.rs` (copied
verbatim into `OUT_DIR/ipc_mount` during build so sibling module declarations
resolve to minimal stubs without modifying the unpacked crate).

## Usage

Unpack `tauri-2.12.7` from crates.io and verify its SHA-256 checksum matches
`port/upstream.json` (`30fbfbb9dc9a2697b0e96d909ddc295fb18d2d82a58ed542ab8d9eba2edbe6da`).
Either place it at `internal/port/tauri/ipc/testdata/cmp/tauri-2.12.7` or pass
`TAURI_SRC_DIR`, then run from either the repository root or this directory:

```sh
TAURI_SRC_DIR=/path/to/tauri-2.12.7 \
  cargo run --release --manifest-path internal/port/tauri/ipc/testdata/cmp/Cargo.toml
```

All generated files are written strictly under
`internal/port/tauri/ipc/testdata/cmp/generated/fixtures/`. Nothing is written
or deleted outside this directory.

## What this comparison does not cover

- `src/ipc/authority.rs` and `src/ipc/protocol.rs` are stubbed out (translated
  separately).
- `tauri_utils::acl::capability::CapabilityFile::from_str` and identifier
  validation are stubbed here; full `tauri-utils 2.10.4` ACL tests live in
  `internal/port/tauriutils/acl`.
- `InvokeResolver::respond_async` / `respond_async_serialized` use a no-op
  `async_runtime::spawn` stub; async task completion ordering is covered by Go
  unit tests calling `ReturnTask` / `RespondAsync`.
- `plugin()` in `channel.rs` is omitted because the plugin builder is not in
  this slice.
- Concurrent multi-thread sends, sends after `Close`, and webview teardown races
  are tested directly in Go unit tests with `-race` (Rust enforces send-after-drop
  and `Drop::drop(&mut self)` exclusivity at compile time).
