# Mobile `interface/rust.rs` Replacement Plan

Status: **design note only** (`internal/port/tauricli/interface.go` defines the
shapes from `tauri-cli 2.12.6 src/interface/mod.rs`; Go build, restart, and
file-watching live in a follow-up slice).

## 1. What upstream `src/interface/rust.rs` does for Cargo

- **Project setup (`Rust::new`)**: rewrites `Cargo.toml` (waiting out its own
  watcher event), exports `IPHONEOS_DEPLOYMENT_TARGET` for iOS triples, and
  constructs `RustAppSettings` with workspace dir, `target` dir, manifest
  features, and target triple.
- **Build option shaping (`build_options` / `dev_options`)**: splits `--`
  runner args vs app args, adds `--lib` on mobile or `--bins` on desktop,
  handles `--no-default-features` and `tauri/custom-protocol`.
- **Desktop & mobile build (`build`, `out_dir`, `app_binary_path`)**: runs
  `cargo build` (or configured runner), resolves target/profile output
  directories (`get_cargo_metadata`, `get_workspace_dir`), and returns the
  compiled binary or library path.
- **Dev loop & file watcher (`dev`, `mobile_dev`, `watch`,
  `run_dev_watcher`)**: spawns the app child, builds an `ignore::gitignore`
  matcher from `.taurignore`, `TAURI_CLI_WATCHER_IGNORE_FILENAME`, and the
  built-in watcher ignore list, watches `dirs.tauri`, workspace dependency
  paths, and `additional_watch_folders` with a 1 s debounce, reloads config on
  configuration file edits, kills/waits the running `DevProcess`, and invokes
  the rebuild closure.
- **Child environment (`env`)**: splits target triple into
  `TAURI_ENV_TARGET_TRIPLE`, `TAURI_ENV_ARCH`, `TAURI_ENV_PLATFORM`, and
  `TAURI_ENV_FAMILY`.

## 2. What `go build` replaces

- **No `Cargo.toml` rewrite or `rustup` target install**: Go projects use
  `go.mod`/`go.sum` and cross-compile via `GOOS`, `GOARCH`, `CGO_ENABLED=1`,
  and scoped `CC`/`CGO_LDFLAGS` (`android.GoBuildCommand` / iOS Xcode build
  phase). `build.features` map to `-tags`, not Cargo features.
- **Output directories**: determined by explicit `OutDir` / `gen/android` /
  `gen/apple` paths (no `cargo metadata` or workspace discovery).
- **Scoped environment**: `env()` returns the `TAURI_ENV_*` map per command
  rather than mutating process-global env (`IPHONEOS_DEPLOYMENT_TARGET`, etc.).
- **Process lifecycle**: child start/stop must go through the single process
  seam (`internal/mobilecli/process.go`), never a second helper.

## 3. What `cmd/gouri/dev.go` already has that can be shared

- `snapshotWatchFiles` / `snapshotsEqual` / `isWatchedFile`: config file and
  source extension filtering (`.go`, `.html`, `.js`, `.css`, `gouri.*.conf.json`,
  skipping `.git`, `node_modules`, `build`, `*.app`, and the temporary CLI
  override file). Replacing or augmenting this with `internal/port/gitignore`
  keeps `.taurignore` parity for mobile `Watch`.
- `runDevWatch` start/stop/rebuild loop: signal context cancellation, graceful
  stop with kill fallback, and rebuild on change.
- `cmd/gouri/hooks.go`: `runBlockingHook`, `startBackgroundHook`,
  `waitForDevServer` (already uses the same 90 × 2 s retry loop and 1 s dial
  timeout), and `hookProcess` tree termination (moving into the shared seam via
  PR 273).
- `devChildEnv`: `GOURI_DEV` / `GOURI_DEV_URL` scoping pattern (extend with
  `TAURI_ENV_*` and `TAURI_DEV_HOST` for mobile targets).

## 4. Still open for the follow-up slice

- Implementing `AppInterface` (`Build`, `MobileDev`, `Watch`) for Go projects.
- Connecting `ios.DevDeps.NewInterface`, `ios.DevDeps.Coordinator`, and
  `android.DevDeps.Watch` (plus `runAndroidRun`'s `Watch`).
- Live-reload WebSocket injection in `builtin_dev_server.go` once the watcher
  exists.
- `check_mismatched_packages` (pending coordinator direction on Go vs npm
  version matching).
