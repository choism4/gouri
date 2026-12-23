# IPC authority recording

From the repository root, use a macOS host with Cargo, a current stable Rust
toolchain and the command line tools. The recorder uses no GUI. The lock file
pins the published tauri 2.12.7, tauri-utils 2.10.4, urlpattern 0.6.0 and url
2.5.9. Only dynamic ACL support is enabled on tauri. Cargo verifies the
crate archives against their lock checksums.

Run the following in a shell. The subshell confines the build, Cargo cache,
temporary files and output to the scratch directory. It needs registry access
on the first run. Set TMPDIR to an appropriate build volume first.

```sh
set -eu
src=internal/port/tauri/ipc/testdata/oracle
work=$(mktemp -d)
git archive HEAD:"$src" Cargo.toml Cargo.lock record.rs | tar -x -C "$work"
(
  cd "$work"
  export TMPDIR="$PWD" CARGO_HOME="$PWD/cargo" CARGO_TARGET_DIR="$PWD/target"
  export CARGO_PROFILE_DEV_DEBUG=0 CARGO_INCREMENTAL=0 CARGO_BUILD_JOBS=2
  echo "$CARGO_TARGET_DIR"
  cargo run --locked --bin record
  test "$CARGO_TARGET_DIR" = "$PWD/target"
  rm -r "$CARGO_TARGET_DIR"
)
cmp "$work/answers.json" "$src/answers.json"
CGO_ENABLED=0 go test -count=1 -run TestAuthorityRecording ./internal/port/tauri/ipc
```

The fixed xorshift seed generates 80 groups of eight capabilities. Each group
has 200 queries. A row contains indices into commands, window labels, webview
labels and addresses, followed by the ordered scope IDs returned by
RuntimeAuthority::resolve_access or null for refusal. The first address is a
sentinel for Origin::Local. A failed URL parse has no origin and records null
without calling resolve_access. The full resolved scope maps are recorded
before constructing the authority, since the typed caches are private.

The test compares the maps, the grant or refusal and the IDs for each query.
It cannot exercise the private protocol, webview locality classification,
debug messages, runtime changes or cache invalidation. Separate Go tests
cover these with synthetic requests and a headless view.
