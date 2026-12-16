# Tauri v2 API Compatibility

> Draft — statuses are conservative. **Partial [VERIFY]** means a built-in
> implementation exists but full Tauri v2 API parity (every function, option,
> event, and error shape) has not been audited yet. Do not read "Implemented"
> as "bug-for-bug identical" until the conformance audit lands.
> Last reviewed against gouri `v0.4.1` (2026-12-16).

Gouri ships a Tauri v2 compatibility layer (`@gouri-apps/tauri-compat`) so an
existing Tauri v2 frontend can keep its `@tauri-apps/*` imports — via build
aliases — while the Rust backend is replaced by a Pure Go backend generated
by `gouri migrate`. Migrated showcases report **0 lines changed in the
frontend `src/`**. This page tracks how far that compatibility actually goes.

## Status key

| Status | Meaning |
|---|---|
| Implemented | Built-in gouri equivalent exists and is exercised by migrated apps/tests |
| Partial [VERIFY] | Built-in equivalent exists; parity depth not yet fully audited |
| Not yet | No built-in equivalent; migration will warn and you must replace or stub it |

## Core API (`@tauri-apps/api`)

| Tauri v2 area | gouri status | Notes |
|---|---|---|
| `core.invoke` (commands) | Implemented | Go bindings generated from Rust `#[tauri::command]` signatures by `gouri migrate`; IPC router with per-window/per-origin capability policy (`DisableIPC`, `IPCPolicy`) |
| `core.Channel` | Implemented | Typed `ipc.Channel<T>` streaming |
| `core.Resource` | Partial [VERIFY] | Resource model exists in compat layer; audit full lifecycle semantics |
| `event` (emit/listen, emitTo) | Implemented | Cross-window `event.emit()` / `emitTo()` broadcast |
| `window` / `webviewWindow` | Partial [VERIFY] | Declarative `WindowOptions` (vibrancy, decorations, theme, always-on-top, transparency, user agent, …), `onCloseRequested` preventDefault, drag-drop events; audit remaining window APIs per OS |
| `webview` | Partial [VERIFY] | `OnNavigation`, `OnPageLoad`, `OnDownload`, per-window user agent on all 3 OSes; audit zoom/find/print etc. |
| `app` | Partial [VERIFY] | Identifier, show/hide, dock visibility, multiple-window support [VERIFY depth] |
| `menu` / `tray` | Partial [VERIFY] | Native menus with checked/enabled state, tray companion; audit full menu API (submenus, predefined items, accelerators) per OS |
| `path` | Partial [VERIFY] | Built-in path plugin; audit coverage of every Tauri path helper |
| `image` | Partial [VERIFY] | Image API present in compat layer; audit format/perf parity |
| `dpi` | Partial [VERIFY] | Logical/physical size & position types; audit scale-factor behavior per OS |

## Official plugins (`@tauri-apps/plugin-*`)

| Plugin | gouri status | Notes |
|---|---|---|
| `plugin-opener` | Implemented | `openUrl`/`openPath`/`revealItemInDir` with scheme validation |
| `plugin-fs` | Partial [VERIFY] | Scoped fs, recursive/debounced/immediate watch; audit full fs API surface |
| `plugin-dialog` | Partial [VERIFY] | Built-in dialog plugin; audit message/ask/confirm/open/save option parity per OS |
| `plugin-clipboard-manager` | Partial [VERIFY] | Real 3-OS clipboard (NSPasteboard / Win32 / Wayland+X11 tools); audit image/secret variants |
| `plugin-shell` | Partial [VERIFY] | `open` + command execution [VERIFY scope/permission model parity] |
| `plugin-notification` | Partial [VERIFY] | macOS native, Windows toast, Linux freedesktop; audit scheduling/channels/actions depth |
| `plugin-global-shortcut` | Partial [VERIFY] | Built-in; audit Wayland limitations explicitly |
| `plugin-autostart` | Partial [VERIFY] | Built-in; audit per-OS registration mechanism |
| `plugin-window-state` | Partial [VERIFY] | Built-in; audit saved-state coverage |
| `plugin-deep-link` | Partial [VERIFY] | Built-in incl. unregister; audit scheme registration per OS/installer |
| `plugin-single-instance` | Partial [VERIFY] | Built-in; audit argv/cwd forwarding semantics |
| `plugin-updater` | Implemented | Minisign (Ed25519) signed updates; signatures are **mandatory** unless explicitly opted out via an unsafe API; keys interchangeable with `tauri signer` [VERIFY endpoint/`latest.json` format parity details] |
| `plugin-store` | Partial [VERIFY] | Built-in store; audit atomicity/options parity |
| `plugin-sql` | Partial [VERIFY] | Zero-Cgo over Go `database/sql`; [VERIFY which database drivers are bundled vs bring-your-own] |
| `plugin-http` | Partial [VERIFY] | Fetch-compatible client with URLPattern scopes; audit streaming/redirect/cookie behavior |
| `plugin-websocket` | Partial [VERIFY] | Built-in client; audit binary/close semantics |
| `plugin-upload` | Partial [VERIFY] | Upload/download with progress; audit resume/cancel behavior |
| `plugin-log` | Partial [VERIFY] | Built-in log plugin; audit targets/levels parity |
| `plugin-os` | Partial [VERIFY] | Built-in; audit field coverage |
| `plugin-process` | Partial [VERIFY] | Exit/relaunch; audit per-OS relaunch behavior |
| `plugin-cli` | Partial [VERIFY] | `getMatches`-compatible; audit schema coverage |
| `plugin-notification` (mobile channels etc.) | Not yet | Mobile-only surfaces wait for mobile targets |
| Other official plugins (e.g. `plugin-biometric`, `plugin-barcode-scanner`, `plugin-nfc`, `plugin-haptics`) | Not yet | Mostly mobile-oriented; no gouri equivalent today |
| Community plugins (Rust crates) | Not yet | Rust plugin code does not run in gouri; the JS API may be shimmed only if a Go equivalent is written. This is the biggest ecosystem gap vs Tauri today. |

## Configuration compatibility

- `gouri migrate` reads `tauri.conf.json` / `tauri.conf.json5` plus
  per-platform `tauri.<platform>.conf.json` overlays and generates
  `gouri.conf.json`, Go bindings, and a bootable backend.
- **Unimplemented keys are not silently dropped:** `gouri migrate` prints a
  warning for every Tauri config key gouri does not implement, so you see
  exactly what needs manual attention before you ship. [VERIFY: publish the
  full list of recognized vs warned keys, and whether warnings can be
  treated as errors in CI.]
- Capabilities/permissions: Tauri capability files are scanned during
  migration and mapped to gouri's per-window/per-origin `IPCPolicy`
  [VERIFY: document the exact mapping and any permission scopes that have
  no equivalent].
- `beforeDevCommand` / `beforeBuildCommand` and `devUrl` waiting are
  honored by `gouri dev` / `gouri build`; `--config` merge patches are
  supported.

## Known incompatibilities (read before migrating)

1. **Rust backend code does not carry over.** Commands are re-implemented in
   Go (bindings are generated; bodies are yours to port, or an agent skill —
   `/tauri-to-gouri` — can drive the port). Domain logic in Rust crates must
   be rewritten in Go or kept behind a separate native library you load
   yourself; the latter is a hybrid architecture, not Pure Go, and should
   be described as such.
2. **Community Rust plugins don't run.** Only the built-in plugins above
   have Go equivalents. Anything else needs a Go reimplementation.
3. **Mobile targets don't exist yet.** iOS/Android Tauri apps cannot migrate
   to gouri today.
4. **Error shapes and edge semantics may differ.** Where Tauri returns
   specific error strings/codes, gouri's compat layer aims to match, but
   this has not been exhaustively audited [VERIFY per plugin].
5. **Binary payloads:** gouri streams raw bytes over the `gouri://` scheme
   (HTTP 206 Range, no JSON/base64). Code that assumed Tauri's IPC payload
   encoding for large data should be re-checked [VERIFY exact compat
   behavior for `invoke` with binary args/returns].
6. **Bundler/installer parity is in progress.** DMG, `.deb`, AppImage, NSIS,
   and WiX/MSI targets exist or are landing; option-for-option parity with
   `tauri-bundler` is not yet claimed [VERIFY per-target status before
   publishing].
7. **npm packages:** `@gouri-apps/api` and `@gouri-apps/tauri-compat` are
   currently consumed from the repo/generated `.gouri/tauri-compat`
   directory; public npm publication is pending [VERIFY — update this line
   the moment packages are published, with version-sync policy].

## How migration surfaces gaps

`gouri migrate ./your-tauri-app` will:

1. Scan config, capabilities, and Rust command signatures.
2. Generate the Go backend and compat shims.
3. **Warn on every unimplemented config key** (above).
4. Leave you a bootable app you can verify immediately with
   `gouri dev --dir ./gouri-backend --smoke-test` — a real WebView boot +
   IPC check, structured JSON result, non-zero exit on failure.

If a warning names something your app depends on, that is a real gap, not a
formality — check this page, then file an issue with the warning text.
