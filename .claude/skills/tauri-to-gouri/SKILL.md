---
name: tauri-to-gouri
description: Deterministic, vendor-neutral playbook for migrating Tauri v2 projects (src-tauri/) to Pure Go (CGO_ENABLED=0) Gouri apps via @gouri-apps/tauri-compat, the Ponytail Decision Ladder (zero stubs), Rung 2 cdylib bridging, and end-to-end WKWebView verification.
argument-hint: "<path-to-tauri-app> [--in-place] [--dest <path>]"
---

# Tauri-to-Gouri Migration Playbook

> **Mission:** Autonomously migrate an existing Tauri v2 desktop application (`src-tauri/` + web frontend) into a complete, verified Pure Go (`CGO_ENABLED=0`) Gouri application in a single run without rewriting frontend `src/` files. **Completeness is strictly required over any wall-clock target.**

Execute **Step 0 -> Stage 1 -> Stage 2 -> Stage 3 -> Stage 4** end-to-end from a single prompt with zero human intervention, enforce the **Ponytail Decision Ladder** on every command, and do not finish until every hard gate, populated-data E2E self-heal loop, and live `.app` launch verification pass.

---

## Autonomous 4-Stage Pipeline & Non-Negotiable Covenants

| Stage | Autonomous Objective | Hard Exit Criteria |
| --- | --- | --- |
| **Step 0: Clean Workspace** | Clone/copy `<path>` into `<parent>/<name>-gouri` (`feat/gouri-migration`), run `gouri migrate ./src-tauri --out ./gouri-backend --pkg main --json` | Original repo untouched; `src/` has `0`-line diff; scaffold compiles (`CGO_ENABLED=0`) |
| **Stage 1: Auto Triage & Aliases** | Scan `#[tauri::command]` count, Rust LOC, `Cargo.lock`, native/FFI crates; wire `./.gouri/tauri-compat` aliases in `package.json`, `vite.config.ts`, `tsconfig.json` | `PONYTAIL_PLAN.json` emitted; triage route chosen (`Pure Go` vs mandatory `Rung 2 cdylib`) |
| **Stage 2: Full Backend Port / Rung 2 Bridge** | Port via Rungs 0/1/3 OR build & wire the Rung 2 `cdylib` + `purego.Dlopen` bridge in the **same run**; enforce `serde` / null-slice / `null` parity | `not_yet_ported = 0`; `TODO(gouri-migrate) = 0`; `TestDifferential`, `go vet`, `tsc`, `vite build` exit `0` |
| **Stage 3: Populated-Data E2E Self-Heal** | Launch built `.app` `WKWebView`, verify cold-start auth parity AND populated real-data screens across all primary views, inspect screenshots, loop until clean | `0` broken `<img>`, `0` broken `<video>`/`<audio>` + verified `currentTime` advance, `0` JS/console errors/warnings, `0` error boundaries/toasts |
| **Stage 4: Live Bundle & Report** | Run `gouri build` (inside-out signing + `codesign --verify --deep --strict`, optional `--dmg` / `--notarize`), verify `Contents/Frameworks/` symlinks, `Resources/`, `AppIcon.icns`, `--smoke-test`, live `.app` PID + window screenshot, emit `MIGRATION_REPORT.md` | Standalone signed `.app` launches with live PID & healthy window; zero deferred release/updater/framework items; `MIGRATION_REPORT.md` emitted |

### Non-Negotiable Completion Covenants

1. **No Partial-Port Escape Hatch:** **NEVER** stop at a bootable shell with remaining `not_yet_ported` stubs or claim a "partial pass". For large or native backends (`CMD_COUNT > 40` or `RUST_LOC > 10000` or `NATIVE_CRATES > 0`), building and wiring the **Rung 2 `cdylib` + `purego.Dlopen` bridge is MANDATORY in the SAME run** — completeness strictly overrides any wall-clock target.
2. **Zero Hollow Stubs (`not_yet_ported = 0`):** Leave **zero** `not_yet_ported`, `TODO(gouri-migrate)`, or `"not implemented:"` placeholders across active commands. Never fake native cores with hollow in-memory mocks or speculative bulk Go rewrites.
3. **Zero Frontend `src/` Rewrites:** Route `@tauri-apps/api/*` and `@tauri-apps/plugin-*` through `./.gouri/tauri-compat` via `package.json`, `vite.config.ts`, and `tsconfig.json` aliases only (`git diff --name-only src/` must stay empty). Note that `pkg/ipc/bridge.js` automatically defines `window.__TAURI_INTERNALS__` (`invoke`, `transformCallback`, `convertFileSrc`, `metadata`) and attaches `windowLabel` to every IPC message. On Linux, `convertFileSrc` returns a `http://127.0.0.1:<port>/<token>/<scheme>/…` URL for audio/video files instead of `asset://localhost/…`, because WebKitGTK cannot play media from a custom scheme; `<video>`/`<audio>`/`<source>` src values that point at `asset://localhost/` or `gouri://localhost/` are rewritten the same way. Code that inspects the returned string (for example `startsWith('asset://')`) must not assume the scheme on Linux.
4. **Strict Zero-Cgo (`CGO_ENABLED=0`):** Never use `import "C"`. Use Go stdlib, `purego`, `os/exec`, and Gouri `pkg/*`.
5. **100% Vendor-Neutral Coordination:** Never hardcode vendor-, model-, or harness-specific tooling. Coordinate workers via POSIX Bash, `git worktree`, `gouri-backend/PONYTAIL_PLAN.json`, and disjoint domain files.
6. **No Fake Auth / Cold-Start Entry Parity:** Never seed `auth_*`, `get_session`, `get_cached_identity`, `get_me`, or `get_current_user` with dummy users or tokens. Clean launch must return the exact unauthenticated state (`null` / unauthenticated) so real OAuth, login gates, Keychain, and loopback callbacks run identically. Preserve `tauri.conf.json` `visible` flags and custom `NSMenu` parity via `darwin.WithMenu(...)` / `app.SetMenu(...)` when the original app defines menus.
7. **No Feature-Disabling Stubs or Release Deferrals:** Never return fake `available: false`, `supported: false`, `enabled: false`, empty capability maps, or `"not available yet"` for features enabled in `src-tauri/`. Port availability logic, execution pipelines, auto-updater verification/swap, native frameworks, and signing/packaging config in the **same run** so zero release-critical items are deferred.

---

## Step 0: Non-Destructive Workspace & Deterministic Scaffold

Never edit `<target-path>` unless `--in-place` is explicitly passed (`--dest <path>` overrides `DEST_DIR`).

```sh
TARGET_ARG="${TARGET_ARG:-.}"
TARGET_ABS="$(cd "$TARGET_ARG" && pwd)"
BASE_NAME="$(basename "$TARGET_ABS")"
PARENT_DIR="$(dirname "$TARGET_ABS")"
DEST_DIR="${DEST_DIR:-${PARENT_DIR}/${BASE_NAME}-gouri}"
[ -e "$DEST_DIR" ] && DEST_DIR="${DEST_DIR}-$(date +%Y%m%d-%H%M%S)"
if [ -d "${TARGET_ABS}/.git" ]; then
  git clone --depth 1 "file://${TARGET_ABS}" "$DEST_DIR"
  git -C "$DEST_DIR" remote rename origin upstream
  git -C "$DEST_DIR" checkout -b feat/gouri-migration
else
  cp -R "$TARGET_ABS" "$DEST_DIR"
  git -C "$DEST_DIR" init && git -C "$DEST_DIR" checkout -b feat/gouri-migration
fi
cd "$DEST_DIR"

export PATH="${HOME}/.local/bin:${PATH}"
command -v gouri >/dev/null 2>&1 || { echo "ERROR: gouri CLI missing; run scripts/install_local.sh" >&2; exit 1; }
gouri migrate ./src-tauri --out ./gouri-backend --pkg main --json
```

`gouri migrate` emits `gouri-backend/{main.go,go.mod,gouri.conf.json,backend_migrated.go,backend_migrated_test.go}` and `.gouri/tauri-compat/`. If the repo has a non-Go `vendor/` folder, keep `go.mod` isolated in `./gouri-backend` or pass `GOFLAGS=-mod=mod`.

---

## Stage 1: Quantitative Triage, Config & Frontend Aliases

### 1.1 Baseline Snapshot & Architecture Triage

```sh
export MIGRATION_START_EPOCH="$(date +%s)"
CARGO_PKG_COUNT="$(grep -c '^\[\[package\]\]' src-tauri/Cargo.lock 2>/dev/null || echo 0)"
CMD_COUNT="$(grep -rnE '#\[tauri::command\]' src-tauri/src 2>/dev/null | wc -l | tr -d ' ')"
RUST_LOC="$(find src-tauri/src -name '*.rs' -exec cat {} + 2>/dev/null | wc -l | tr -d ' ')"
NATIVE_CRATES="$(grep -inE '(^|[^[:alnum:]_-])(cc|bindgen|cxx|cxx-build|pkg-config|cmake)[[:space:]]*=|cc::Build|bindgen::Builder|cxx_build::|pkg_config::|cmake::Config|ffmpeg|gstreamer|wgpu|metal|vulkan|opencv|ort|candle|sqlite|rusqlite|openssl|webkit|coreaudio|coremedia|avfoundation|extern[[:space:]]+"C"' src-tauri/Cargo.toml src-tauri/build.rs 2>/dev/null | grep -ivE '^[[:space:]]*(#|//)|tauri-build|tauri_build|\[build-dependencies\]' | wc -l | tr -d ' ')"
TAURI_TARGET_KB="$(du -sk src-tauri/target 2>/dev/null | awk '{print $1}' || echo 0)"
echo "Triage: commands=${CMD_COUNT}, rust_loc=${RUST_LOC}, cargo_pkgs=${CARGO_PKG_COUNT}, native_signals=${NATIVE_CRATES}"
grep -rnE '@tauri-apps/' src/ package.json vite.config.* tsconfig.json 2>/dev/null || true
grep -rnE "invoke(<[^>]+>)?\(['\"][^'\"]+['\"]" src/ 2>/dev/null || true
```

**Triage Decision Rule:**
- **Pure Go (`Rung 1` / `Rung 3`):** `CMD_COUNT <= 40` AND `RUST_LOC <= 10000` AND `NATIVE_CRATES == 0`.
- **Rung 2 `cdylib` + `purego.Dlopen` Bridge (MANDATORY):** `CMD_COUNT > 40` OR `RUST_LOC > 10000` OR `NATIVE_CRATES > 0`.

### 1.2 Config (`gouri.conf.json`), Release Metadata & Frontend Aliases

Verify `gouri-backend/gouri.conf.json` preserves:
- Config sources: `tauri.conf.json`, `tauri.conf.json5` or `Tauri.toml`, looked up in that order like tauri-cli. Kebab-case and other serde alias keys (`before-dev-command`, `frontend-dist`, ...) are accepted in every format. `tauri.{macos,windows,linux}.conf.json(5)` / `Tauri.{macos,windows,linux}.toml` overlays become `gouri.{macos,windows,linux}.conf.json` RFC 7396 merge patches that `gouri dev`/`gouri build` and the generated `main.go` (`//go:embed gouri*.conf.json` + `core.ParseConfigFS`) apply for the target OS. Every Tauri key that is not translated is listed in the migrate warnings; resolve each one (Gouri rejects unknown `gouri.conf.json` keys instead of ignoring them).
- Paths: relative paths (Tauri resolves them against `src-tauri/`) are rebased onto `gouri-backend/`; `bundle.resources` list entries keep Tauri's `Resources/` layout (`..` becomes `_up_`).
- Core & windows: `productName`, `version`, `identifier`, `build.{devUrl,frontendDist,beforeDevCommand,beforeBuildCommand,beforeBundleCommand}` (`frontendDist` may be a directory or a file list; hooks keep Tauri's default working directory, the frontend root), `app.windows[]` (`label`, `title`, `width`, `height`, `minWidth`, `minHeight`, `resizable`, `visible`, `titleBarStyle`, `hiddenTitle`, `userAgent`, `disableIpc`, `url`), and `app.security.csp` containing `gouri:` across `default-src`/`img-src`/`media-src`/`connect-src`.
- WebView hooks & per-window/per-origin IPC capabilities: wire `WithUserAgent`, `WithOnNavigation`, `WithOnPageLoad`, `WithOnDownload`, and `WithIPCPolicy` alongside per-window `DisableIPC: true` when isolating untrusted/external auth windows.
- Capabilities: `gouri migrate` copies `src-tauri/capabilities/` (subfolders and `.toml` included, `.json5` with the cargo feature `config-json5`), `app.security.capabilities` and `AppManifest::commands`; the generated `main.go` loads them with `ipc.LoadCapabilities` and installs the policy with `router.SetPolicy` and `WithIPCPolicy`. Keep both calls when you replace `main.go`. Without a capability, core and plugin commands are refused: add `src-tauri/capabilities/default.json` with the permissions the frontend uses and migrate again. Never answer a refused command with `ipc.AllowAll()`.
- Own pages: only `gouri://localhost` (with `app.useTauriOrigin`, which `gouri migrate` sets, `tauri://localhost`, on Windows `http://tauri.localhost`) and, during development, the exact `devUrl` count as the application's own. If the application serves its interface from its own HTTP server, name it with `gourirt.WithLocalOrigins("http://127.0.0.1:<port>")`. Do not list `http://localhost:*` in `AllowedOrigins`.
- Bundle & release cutover (auto-imported by `gouri migrate` from `tauri.conf.json` + `src-tauri/Info.plist`):
  - `bundle.resources` (files, directories, globs -> `Contents/Resources/` on macOS, next to the executable on Windows/Linux)
  - `bundle.externalBin` sidecars (`<path>-<target-triple>[.exe]` -> `Contents/MacOS/<name>` or next to the executable, signed inside-out on macOS)
  - `bundle.macOS.frameworks` (`.dylib`s, versioned symlinks, `.framework` bundles -> `Contents/Frameworks/` preserving symlinks)
  - `bundle.macOS.signingIdentity`, `bundle.macOS.entitlements`, `bundle.macOS.hardenedRuntime`
  - `bundle.macOS.infoPlist` (including `CFBundleURLTypes` imported from `plugins.deep-link`)
- Installers: `bundle.active`, `bundle.category`, `bundle.targets` (`"all"` or a list of `app`, `dmg`, `deb`, `rpm`, `appimage`, `nsis`, `msi`), `publisher`, `homepage`, `copyright`, `shortDescription`, `longDescription`, `license`, `linux.deb.{depends,recommends,provides,conflicts,replaces,files,section,priority,changelog,desktopTemplate,preInstallScript,postInstallScript,preRemoveScript,postRemoveScript}`, every `linux.rpm` key (`depends`, `recommends`, `provides`, `conflicts`, `obsoletes`, `release`, `epoch`, `files`, `desktopTemplate`, the four scriptlets and `compression`), `linux.appimage.{bundleMediaFramework,files}`, `licenseFile`, `windows.{webviewInstallMode,minimumWebview2Version,allowDowngrades}`, every `windows.wix` option (`upgradeCode`, `version`, `language` as a string, list or map with `localePath`, `template`, `fragmentPaths`, the `*Refs`, `enableElevatedUpdateTask`, `bannerPath`, `dialogImagePath`, `fipsCompliant`) and every `windows.nsis` option (`installMode` `currentUser`, `perMachine` or `both`, `languages`, `customLanguageFiles`, `displayLanguageSelector`, `template`, `installerHooks`, images and icons, `compression`, `startMenuFolder`, `installerTarget`) are carried over, with paths rebased. `gouri build` then writes the installers `tauri build` does for the host OS (`--bundles deb,rpm,appimage` overrides, `--no-bundle` skips): `.dmg` via hdiutil; a pure-Go `.deb` (binary in `/usr/bin`, resources in `/usr/lib/<productName>`, where `resolve_resource` looks); a pure-Go `.rpm` with the same layout (RPM v4, gzip by default; `zstd`, `xz` and `bzip2` compression run those tools, and `TAURI_SIGNING_RPM_KEY` / `TAURI_SIGNING_RPM_KEY_PASSPHRASE` sign it with `gpg`); an `.AppImage` that carries the build host's GTK 3 and WebKitGTK (and GStreamer with `bundleMediaFramework`) like tauri-bundler's, so it runs without them installed on distributions with the build host's glibc or newer, so build it on the oldest release you target, as with Tauri (needs `mksquashfs` and the WebKitGTK and GTK 3 libraries on the build host; the type2 runtime is downloaded and pinned by SHA-256, or set `GOURI_APPIMAGE_RUNTIME`); an NSIS `-setup.exe` rendered from tauri-bundler's own installer template, so it has the same pages, install modes, languages, hooks and `/P /UPDATE /R /ARGS` switches (needs `makensis`; the `nsis_tauri_utils` plugin is downloaded and pinned by SHA-256, or set `GOURI_NSIS_TAURI_UTILS`; `fixedRuntime` copies the configured WebView2 folder alongside the app); and WiX v3 per-machine `.msi` installers rendered from tauri-bundler's own `main.wxs`, one per `wix.language` (`<App>_<version>_<arch>_<lang>.msi`), linked with light's ICE validation on.
- Check `build.cargoPackageName` and `build.cargoBinaryName` against Cargo's package and selected executable. An explicit `mainBinaryName` overrides the executable. Preserve `build.cargoTrayIcon` when setup creates the tray dynamically.
- Check `build.tauriCliVersion` against the CLI that built the original RPM. Check inherited Cargo descriptions, homepage and license. Verify `app.windowIconData` on Linux and macOS and restore any window position tracking with `runtime.WithOnWindowMoved`. Review retained plugin options against actual registrations.
- Compare the packaged result with the original. `gouri build --no-bundle` skips installers and updater artifacts. Use `--no-sign` for a local unsigned build only. Check the signed build separately before distribution.
- Updater artifacts: `bundle.createUpdaterArtifacts` is carried over; `gouri build` then signs `<App>.app.tar.gz` on macOS and the installers themselves on Windows and Linux (`v1Compatible` adds `.nsis.zip`, `.msi.zip` and `.AppImage.tar.gz`) with the key in `TAURI_SIGNING_PRIVATE_KEY` (+ `_PASSWORD`), exactly like `tauri build`, and `--updater-base-url <url>` writes `latest.json`. Existing `tauri signer` keys work unchanged; `gouri signer generate|sign` is the drop-in CLI.
- Updater. `gouri migrate` passes `plugins.updater.{pubkey,endpoints}` to `updater.WithConfig` for Minisign Ed25519 signature verification (`"Ed"` / `"ED"`). On macOS, `updater.NewBundleInstaller(bundlePath, false)` swaps the `.app` bundle atomically with rollback and leaves relaunch to the application.

`gouri build` runs `beforeBuildCommand` (with `TAURI_ENV_*` set), fails if `frontendDist` is missing or contains `node_modules`/`src-tauri`, rejects the `com.tauri.dev` placeholder identifier, accepts `--config <json|file>` merge patches, auto-syncs `../dist`, marks the program as a production build that ignores `devUrl`, `GOURI_DEV` and `GOURI_DEV_URL` (use `gouri dev` for the development server), adds `@executable_path/../Frameworks` rpath when frameworks are present, signs nested frameworks inside-out before the outer `.app`, and verifies via `codesign --verify --deep --strict`.

Wire `./.gouri/tauri-compat` in `package.json`, `vite.config.ts` (specific subpaths **before** root `@tauri-apps/api`), and `tsconfig.json`:

```ts
// vite.config.ts (resolve.alias)
const tauriCompatRoot = path.resolve(__dirname, '.gouri/tauri-compat');
// Map subpaths before root '@tauri-apps/api':
// '@tauri-apps/api/core': path.join(tauriCompatRoot, 'core.js'),
// '@tauri-apps/api/event': path.join(tauriCompatRoot, 'event.js'),
// '@tauri-apps/api/window': path.join(tauriCompatRoot, 'window.js'),
// '@tauri-apps/api/webviewWindow': path.join(tauriCompatRoot, 'webviewWindow.js'),
// '@tauri-apps/api/webview': path.join(tauriCompatRoot, 'webview.js'),
// '@tauri-apps/api/app': path.join(tauriCompatRoot, 'app.js'),
// '@tauri-apps/api/path': path.join(tauriCompatRoot, 'path.js'),
// '@tauri-apps/api/tray': path.join(tauriCompatRoot, 'tray.js'),
// '@tauri-apps/api/menu': path.join(tauriCompatRoot, 'menu.js'),
// '@tauri-apps/api': path.join(tauriCompatRoot, 'index.js'),
// '@tauri-apps/plugin-dialog' | 'plugin-fs' | 'plugin-clipboard-manager' | 'plugin-clipboard' | 'plugin-shell' | 'plugin-process' | 'plugin-updater' | 'plugin-notification' | 'plugin-os' | 'plugin-global-shortcut' | 'plugin-autostart' | 'plugin-window-state' | 'plugin-deep-link' | 'plugin-sql'
```

**Leave out the translated plugins.** `gouri migrate` prints which official plugins of `Cargo.toml` it added to `main.go` with `gourirt.WithTauriPlugins` (`autostart`, `cli`, `clipboard-manager`, `deep-link`, `dialog`, `fs`, `global-shortcut`, `http`, `log`, `notification`, `opener`, `os`, `positioner`, `process`, `shell`, `sql`, `store`, `updater`, `upload`, `websocket`, `window-state`, and `persisted-scope` and `single-instance`, which have no page side). Keep their original npm packages and do not alias them: `@tauri-apps/plugin-dialog` then reaches Tauri's own code in Go, with all of its functions. An alias would lead to the plugin of `pkg/plugin` instead. Write the callback of `tauriplugin.SingleInstance` and `tauriplugin.Localhost(port)` by hand, and carry the options of a Rust `Builder` over to `tauriplugin`. Rust code that calls `app.store(…)`, `app.global_shortcut()`, `window.move_window(…)`, `app.autolaunch()`, `app.deep_link()`, `app.updater()` or `DbInstances` becomes `tauriplugin.OpenStore`, `RegisterShortcut`, `MoveWindow`, `SetAutostart`, `OnOpenURLs`, `CheckUpdate` with its neighbours, and `OpenSQL`. The plugins that it lists as "other plugins" are in `main.go` as well, but come from `pkg/plugin`: alias their packages to `tauri-compat` as above. That is `sql` of an application that has it for MySQL or PostgreSQL only: it needs a driver of `database/sql`. For SQLite, `tauriplugin.SQL()` needs none; carry the migrations over to `tauriplugin.SQLMigrations` with the same versions and the very same text, because the database remembers a checksum of it.

Mirror the exact same subpaths to `./.gouri/tauri-compat/*.d.ts` in `tsconfig.json` `compilerOptions.paths` and `file:./.gouri/tauri-compat` in `package.json`.

---

## Stage 2: Ponytail Decision Ladder, Rung 2 `cdylib` Embedding & Parity

Classify every command in `gouri-backend/PONYTAIL_PLAN.json` (`pruned_rung0` + `shards`):

| Rung | Strategy | When It Applies | Action Required |
| --- | --- | --- | --- |
| **Rung 0** | **Delete / Skip** | Dead commands never called by `src/`, `#[cfg(test)]`, or standard WebKit APIs | Omit from bindings (`pruned_rung0`) |
| **Rung 1** | **OS / Stdlib / `pkg/plugin`** | `dialog`, `fs`, `clipboard`, `shell`, `process`, `updater`, `window`, `app`, `path` | Use `pkg/plugin`, Go stdlib, or `purego` macOS frameworks |
| **Rung 2** | **Wrap Existing (`purego.Dlopen` / CLI)** | `FFmpeg`/`SQLite`/CLIs OR `CMD_COUNT > 40` / `RUST_LOC > 10000` / `NATIVE_CRATES > 0` | **MANDATORY in same run:** build C-ABI `cdylib` + `purego.Dlopen` bridge |
| **Rung 3** | **Pure Go + 1 Test** | Small/medium custom logic not solved by Rungs 0–2 | Write minimal `CGO_ENABLED=0` Go + 1 focused test |

### 2.1 Rung 2 Tauri v2 `AppHandle<Wry>` `cdylib` Embedding Recipe

> **Do NOT abort because `#[tauri::command]` functions take `tauri::AppHandle<Wry>`, `tauri::State<T>`, or `tauri::Window<Wry>` — you do NOT need to refactor the app commands away from Tauri.**

Execute this exact 5-step generic embedding technique:

1. **Vendor Exact `tauri` & `tao` Crates + Enable `cdylib`:**
   Locate the locked `tauri` and `tao` versions via `cargo metadata --format-version=1` (from `$CARGO_HOME/registry/src/...`), copy them into `src-tauri/vendor/tauri` and `src-tauri/vendor/tao`, add `[patch.crates-io]` overrides in `src-tauri/Cargo.toml` pointing to `vendor/tauri` and `vendor/tao`, and add `"cdylib"` to `[lib] crate-type = ["staticlib", "cdylib", "rlib"]`.
2. **Add Minimal `gouri_hook.rs` in Vendored `tauri`:**
   Add `src-tauri/vendor/tauri/src/gouri_hook.rs` (wired in `lib.rs`) providing:
   - `set_active(bool)` / `is_active() -> bool`
   - `set_emit_hook(cb)` (`extern "C" fn(*const c_char, *const c_char, *const c_char)`) for `(target_label, event, payload_json)`
   - `set_window_query_hook(cb)` (`extern "C" fn(*const c_char, u32) -> usize`) for native queries (`op=1`: `WindowNSView`, `op=2`: `WindowIsVisible`)
   - `dispatch_main_async(cb, ctx)` calling macOS GCD `_dispatch_main_q` + `dispatch_async_f` so `run_on_main_thread` executes on Gouri's live Cocoa main runloop.
3. **Guard `tao` `EventLoop::new()` on macOS:**
   In vendored `tao` (`platform_impl/macos/event_loop.rs`), check `std::env::var_os("GOURI_BRIDGE").is_some()` (or hook flag): skip `setup_control_flow_observers` and `[NSApp setDelegate:]` so Gouri owns `NSApplicationDelegate` and `[NSApp run]`. Set `GOURI_BRIDGE=1` before calling `bridge_init`.
4. **Hook Vendored `tauri` (`app.rs`, `manager/mod.rs`, `window/mod.rs`, `webview/mod.rs`):**
   - `app.rs`: expose `pub fn run_gouri_setup(&mut self)` to run the app's `setup` closure (populating `tauri::State<T>`, async tasks, watchers) **without** entering `tao`'s event loop, and skip Tauri native menu creation (`set_menu` / `Menu::default`) so Gouri owns `NSMenu` via `app.SetMenu(...)` (preventing `mpmc::recv` main-thread deadlock).
   - `manager/mod.rs`, `window/mod.rs`, `webview/mod.rs`: when `gouri_hook::is_active()`, route `emit` / `emit_to` through `gouri_hook`; emit ordered `__gouri_window_op` events (`{"op":"create"|"show"|"hide"|"focus"|"close"|"set_title"|"maximize"|"unmaximize", "label":..., ...}`) for window mutations; route `is_visible` and `raw_window_handle::HasWindowHandle` (`NSView` via `app.WindowNSView(label)`) through `window_query_hook`; and dispatch `run_on_main_thread` via GCD `dispatch_main_async`.
5. **Export C-ABI Dispatcher & Load via Zero-Cgo `purego.Dlopen`:**
   Export 5 C-ABI symbols from `src-tauri/src/lib.rs` (or `gouri_bridge.rs`) invoking the app's real `generate_handler![]` via `Webview::on_message` / `InvokeRequest` (passing `window_label` from Go):
   - `bridge_set_emit_callback(cb)`
   - `bridge_set_window_query_callback(cb)`
   - `bridge_init(config_json) -> i32` (creates Tokio runtime, builds `tauri::Builder`, calls `app.run_gouri_setup()`, stores `AppHandle<Wry>` + `invoke_handler` in `OnceLock`)
   - `bridge_invoke_window(window_label, cmd, args_json) -> *mut c_char` (runs `InvokeRequest` + returns `{"ok":true,"data":...}` or `{"ok":false,"error":"..."}`)
   - `bridge_free(ptr)`
   Compile with `cargo build --release --manifest-path src-tauri/Cargo.toml`, copy the compiled `.dylib` (plus any sibling native `.dylib`/`.framework` dependencies, preserving versioned `.dylib` symlinks in `Contents/Frameworks/`—do not dereference—so `dyld` loads a single instance of each native library) into `gouri-backend/frameworks/` and list them under `bundle.macOS.frameworks` in `gouri.conf.json` so `gouri build` bundles them into `Contents/Frameworks/` and signs them inside-out. Load from Zero-Cgo Go via `core.ResolveFramework` + `purego.Dlopen`:

```go
// gouri-backend/bridge_darwin.go (CGO_ENABLED=0)
type NativeBridge struct {
	handle        uintptr
	setEmitFn     func(cb uintptr)
	setWinQueryFn func(cb uintptr)
	initFn        func(configJSON *byte) int32
	invokeWinFn   func(label *byte, cmd *byte, argsJSON *byte) *byte
	freeFn        func(ptr *byte)
	emitCbToken   uintptr
	queryCbToken  uintptr
}

func OpenNativeBridge(libName string, app *darwin.App, winOps chan<- windowOp) (*NativeBridge, error) {
	libPath, err := core.ResolveFramework(libName)
	if err != nil {
		return nil, err
	}
	h, err := purego.Dlopen(libPath, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	b := &NativeBridge{handle: h}
	purego.RegisterLibFunc(&b.setEmitFn, h, "bridge_set_emit_callback")
	purego.RegisterLibFunc(&b.setWinQueryFn, h, "bridge_set_window_query_callback")
	purego.RegisterLibFunc(&b.initFn, h, "bridge_init")
	purego.RegisterLibFunc(&b.invokeWinFn, h, "bridge_invoke_window")
	purego.RegisterLibFunc(&b.freeFn, h, "bridge_free")

	b.queryCbToken = purego.NewCallback(func(labelPtr uintptr, op uint32) uintptr {
		label := readCString(labelPtr)
		switch op {
		case 1:
			return app.WindowNSView(label)
		case 2:
			if app.WindowIsVisible(label) {
				return 1
			}
		}
		return 0
	})
	b.setWinQueryFn(b.queryCbToken)

	b.emitCbToken = purego.NewCallback(func(targetPtr, eventPtr, payloadPtr uintptr) uintptr {
		target, event, payload := readCString(targetPtr), readCString(eventPtr), readCString(payloadPtr)
		if event == "__gouri_window_op" {
			var op windowOp
			if json.Unmarshal([]byte(payload), &op) == nil {
				winOps <- op // processed sequentially on a dedicated goroutine
			}
			return 0
		}
		var v any
		if payload != "" {
			_ = json.Unmarshal([]byte(payload), &v)
		}
		if target != "" && target != "*" {
			_ = app.EmitTo(target, event, v)
		} else {
			_ = app.Emit(event, v)
		}
		return 0
	})
	b.setEmitFn(b.emitCbToken)
	return b, nil
}
```

In your Go IPC router / catch-all handler, read `label := ipc.WindowLabelFromContext(ctx)` and call `bridge_invoke_window(label, cmd, argsJSON)`. Wire `app.SetMenu(...)` in `main.go` to match the original Rust menu tree (`core.DefaultMenu` or custom `[]core.MenuItem` + `darwin.WithMenuHandler`), and set `os.Setenv("GOURI_BRIDGE", "1")` before calling `bridge_init`.

> **Unix Signal Stack Safety (`purego.Dlopen`):** When loading an external native library via `purego.Dlopen` on Unix, any asynchronous process signal handler installed by the library or its dependencies (such as `SIGCHLD`, `SIGPIPE`, or `SIGUSR1`) must set `SA_ONSTACK` in `sa_flags`. Because Go goroutines run on small dynamically grown stacks, receiving an asynchronous signal on a non-`SA_ONSTACK` handler can cause the Go runtime to abort (`non-Go code set up signal handler without SA_ONSTACK flag`). Ensure embedded native libraries register signal handlers with `SA_ONSTACK` or avoid replacing process-wide signal handlers.

### 2.2 Pure Go Shard Porting (`Rung 1` / `Rung 3` Path)

For `CMD_COUNT <= 40 && RUST_LOC <= 10000 && NATIVE_CRATES == 0` (or standalone Rung 1/3 commands):
- Partition `gouri-backend/PONYTAIL_PLAN.json` into disjoint `gouri-backend/domain_<shard>.go` + `_test.go` pairs (using `git worktree` if running parallel workers), exporting `Register<Shard>Handlers(r *ipc.Router, state *AppState)`.
- **Wire & Serialization Parity:**
  - Keep the generated app's `RegisterMigratedCommands` bindings. Compare them with `generate_handler!` and the frontend, including `rename` and `rename_all`. Review conditionals and unresolved registrations. Test missing, null, wrong-case and out-of-range arguments against the Rust app. Use `ipc.WindowLabelFromContext(ctx)` for window-scoped commands.
  - Initialize a non-optional `Vec<T>` as a non-nil `[]T` so an empty vector encodes as `[]`. For a plain `Option<Vec<T>>` use `*[]T` and preserve `None` as JSON `null`. Only omit the key when Serde specifies a matching skip rule. Verify absent, null, empty and populated values in the response the frontend reads.
  - **Built-in `pkg/plugin` Coverage:** `dialog` (`open`, `save`, `ask`, `message`, `confirm`), `fs` (`readTextFile`, `writeTextFile`, `copyFile`, `exists`, `watch`), `clipboard` (`writeText`, `readText`), `shell` (`open`, `execute`, `spawn`), `opener` (`openUrl`, `openPath`, `revealItemInDir`), `event` (`emit`, `emitTo` via Go IPC broadcast), `notification` (`notify`, `isPermissionGranted`, `requestPermission`), `os` (`platform`, `arch`, `version`, `locale`, `hostname`), `process` (`relaunch`, `exit`), `updater` (`check`, `download`, `install`, `download_and_install` + Go `AddPending` with Minisign Ed25519 verification), `window` (sync `onCloseRequested` `preventDefault()`, `destroy`, `tauri://destroyed`, `MenuItem.Checked`), `single_instance` (`RegisterAndAcquire`), `app`, `path`. Bind custom `plugin:<name>|<cmd>` explicitly via `r.Bind(...)`.

---

## Stage 3 & Stage 4: Mandatory Gates, Populated-Data E2E Self-Heal & Launch

### 3.1 Gates 1–3 (Zero Stubs, `go test`, Frontend Build)

```sh
# Gate 1: Zero stubs / placeholders
test "$(grep -rnE 'not_yet_ported|TODO\(gouri-migrate\)|"not implemented:' ./gouri-backend 2>/dev/null | wc -l | tr -d ' ')" -eq 0

# Gate 2: Zero-Cgo vet, unit tests & headless TestDifferential (valid + error cases, non-null []T, provider parity)
(cd ./gouri-backend && CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 go test -v -run TestDifferential ./... && CGO_ENABLED=0 go test ./...)

# Gate 3: Frontend typecheck + production bundle + zero src/ diff
npx tsc --noEmit && npx vite build
test -z "$(git diff --name-only src/)"
```

### 3.2 Stage 3 (Layer B): Populated-Data Autonomous E2E Self-Heal Loop

1. **Cold-Start Entry Parity:** Launch with clean credential state (`gouri dev --dir ./gouri-backend --smoke-test` + `.app` launch) and verify unauthenticated entry state, launcher/hidden `visible` flags, and custom `NSMenu`.
2. **Populated Real-Data E2E Journey (Real `WKWebView` + Real Built Bundle):** **NEVER** stop at an empty initial/login screen or blank document. Open an existing real populated document/dataset (copied into an isolated scratch dir), traverse **every primary populated screen**, execute core domain actions, inspect visual screenshots of every primary screen, and loop `diagnose -> fix -> gouri build -> relaunch -> re-verify` until every assertion below is `0`:
   - **Auth-Gated Apps in Stage 3 E2E (Zero Human Input):** Never pause to ask the user to log in, never fake auth inside the app binary, and never copy/rotate production tokens. For auth-gated apps, verify cold-start login parity first in a clean isolated profile, then—strictly inside an isolated E2E test harness—spin up an ephemeral `http://127.0.0.1` mock API server implementing the app auth/session endpoints and point the isolated test profile server URL to it so the unmodified app binary completes its real login flow and renders all populated post-login UI screens autonomously.

```js
// Inject in WKWebView before navigation; await window.__GOURI_CUJ_PROBE__.collectAsync() on every primary screen
(() => {
  const s = (window.__GOURI_CUJ_PROBE__ = window.__GOURI_CUJ_PROBE__ || { jsErrors: [], consoleErrors: [], consoleWarnings: [] });
  if (!s.installed) {
    s.installed = true;
    window.addEventListener('error', (e) => s.jsErrors.push(e.message || String(e.error || 'error')));
    window.addEventListener('unhandledrejection', (e) => s.jsErrors.push(String(e.reason || 'unhandledrejection')));
    const ce = console.error.bind(console);
    console.error = (...a) => { s.consoleErrors.push(a.map(String).join(' ')); ce(...a); };
    const cw = console.warn.bind(console);
    console.warn = (...a) => { s.consoleWarnings.push(a.map(String).join(' ')); cw(...a); };
  }
  s.collectAsync = async (sampleMs = 350) => {
    const vis = (el) => { const st = getComputedStyle(el), r = el.getBoundingClientRect(); return st.display !== 'none' && st.visibility !== 'hidden' && r.width > 0 && r.height > 0; };
    const ren = (el) => { const st = getComputedStyle(el); return st.display !== 'none' && st.visibility !== 'hidden' && el.getClientRects().length > 0; };
    const errorBoundaries = [...document.querySelectorAll('[data-error-boundary], .error-boundary, [data-testid*="error-boundary"]')].filter(vis).length;
    const errorToasts = [...document.querySelectorAll('[role="alert"], [data-sonner-toast][data-type="error"], .toast-error, .error-banner')].filter((e) => vis(e) && e.textContent.trim()).length;
    const brokenImages = [...document.querySelectorAll('img')].filter((i) => ren(i) && !(i.complete && i.naturalWidth > 0)).length;
    const media = [...document.querySelectorAll('video, audio')].filter(ren);
    const brokenMedia = media.filter((m) => !(m.readyState >= 2 && m.error === null)).length;
    let stalledMedia = 0;
    for (const m of media) {
      if (m.readyState >= 2 && m.error === null && (!Number.isFinite(m.duration) || m.duration > 0.05)) {
        const t0 = m.currentTime || 0, paused = m.paused;
        if (paused) { try { await m.play(); } catch (_) {} }
        await new Promise((r) => setTimeout(r, sampleMs));
        const t1 = m.currentTime || 0;
        if (paused) { try { m.pause(); } catch (_) {} }
        if (!(t1 > t0)) stalledMedia++;
      }
    }
    return { uncaughtJsErrors: s.jsErrors.length, consoleErrors: s.consoleErrors.length, consoleWarnings: s.consoleWarnings.length, errorBoundaries, errorToasts, brokenImages, brokenMedia, stalledMedia };
  };
})();
```

3. **Critical-Path Latency Hook:** Measure `delta_ms` (P50 / P95 / P99), throughput, jitter (`stddev`), and dropped ops (`0%` target) on 1–2 primary streaming/IPC critical paths.

### 3.3 Security & Lead-Maintainer Self-Audit Gate

Before shipping a migrated app, run a self-audit against these non-negotiable security and runtime invariants:
1. **CSP & Origin Enforcement:** Verify `gouri.conf.json` sets `app.security.csp` and confirm HTML responses from the custom protocol handler include `Content-Security-Policy` headers alongside `ipc.IPCPolicy` / per-window `disableIpc` isolation for untrusted content.
2. **Scheme & Path Safety:** Audit all external URL/path launchers (`plugin:opener|*` and `plugin:shell|open`) so only explicitly allowlisted schemes (`http://`, `https://`, `mailto:`) are accepted by default (never silently allowing `file://`), and enforce canonical directory containment for filesystem paths.
3. **Real Lifecycle & Error Propagation:** Confirm updater `download`/`install` propagate errors (never swallowing failures into synthetic progress success), JS `onCloseRequested` `preventDefault()` cancels native close without deadlocking, and multi-window `emit`/`emitTo` traverse Go IPC so events and policy enforcement span all windows.
4. **Static Hygiene & Zero Cgo:** Confirm zero Cgo imports (`import "C"` must never appear), zero external dependencies beyond `ebitengine/purego`, zero hardcoded secrets or local paths, and passing `CGO_ENABLED=0 go vet ./...`.

### 3.4 Stage 4: Final App Bundle Live Launch Verification & `MIGRATION_REPORT.md`

```sh
BUNDLE_OUT="$(mktemp -d)"
gouri build --dir ./gouri-backend --out "${BUNDLE_OUT}" --json
# For signed release distribution (Developer ID + Hardened Runtime + DMG + Apple notarization):
# gouri build --dir ./gouri-backend --out "${BUNDLE_OUT}" --hardened-runtime --dmg --notarize --notary-profile "<profile>" --json
APP_BUNDLE="$(find "${BUNDLE_OUT}" -maxdepth 1 -name '*.app' | head -n 1)"
test -d "${APP_BUNDLE}/Contents/MacOS"
codesign --verify --deep --strict "${APP_BUNDLE}"
ls -la "${APP_BUNDLE}/Contents/Frameworks" "${APP_BUNDLE}/Contents/Resources" 2>/dev/null || true
(cd ./gouri-backend && CGO_ENABLED=0 go vet ./...)
test -z "$(git diff --name-only src/)"
gouri dev --dir ./gouri-backend --smoke-test

open -n "${APP_BUNDLE}"
sleep 2
APP_EXE_NAME="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleExecutable' "${APP_BUNDLE}/Contents/Info.plist")"
APP_PID="$(pgrep -n -x "${APP_EXE_NAME}" || true)"
test -n "${APP_PID}" && kill -0 "${APP_PID}"
screencapture -x "${BUNDLE_OUT}/window_verify.png"
```

Emit `MIGRATION_REPORT.md` recording measured metrics only (never fabricated):
- Target app, migration path (`Pure Go` or `Rung 2 cdylib + purego.Dlopen`), `not_yet_ported = 0`, `src/` diff = `0`
- Dependency count (`Cargo.lock` vs `go list -m all`), clean & 1-line incremental build medians, `target/` vs shared `GOCACHE` (`N=1` & `N=10` worktree savings)
- Ponytail Rung breakdown, Gates 1–3, Layer A `TestDifferential`, Layer B populated-data E2E results (screenshots + zero-tolerance counts), cold-start auth/menu parity, critical-path P50/P95/P99 latency, and verified live `.app` PID.

---

## Optional Self-Improving Skill PR Gate

Only if a migration uncovered a **generic** Rust/Tauri -> Go/Gouri pattern and all gates pass: strip all app/domain/vendor/local-path details, keep `skills/tauri-to-gouri/SKILL.md` and `.claude/skills/tauri-to-gouri/SKILL.md` byte-identical, pass `bash scripts/lint_skill_pr.sh`, and ask `Open an upstream PR to gouri SKILL.md with this verified pattern? [y/N]` before any push.
