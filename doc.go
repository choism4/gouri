// Package gouri provides a standalone, Pure Go (CGO_ENABLED=0) desktop
// application runtime and Tauri v2-compatible framework for macOS, Windows,
// and Linux.
//
// Gouri drives each operating system's native WebView directly from Go with
// zero Cgo and no Rust, Xcode, MSVC, MinGW, or gcc build toolchain:
//
//   - macOS: AppKit and WKWebView via github.com/ebitengine/purego ([github.com/choism4/gouri/pkg/runtime/darwin])
//   - Windows: Win32 and Microsoft Edge WebView2 via pure-Go syscall COM vtables ([github.com/choism4/gouri/pkg/runtime/windows])
//   - Linux: GTK3 and WebKitGTK (4.1/4.0) via github.com/ebitengine/purego ([github.com/choism4/gouri/pkg/runtime/linux])
//
// # Key Capabilities
//
//   - Zero-Cgo cross-compilation and a single shared GOCACHE across parallel worktrees.
//   - Raw binary streaming over the gouri:// custom URL scheme with RFC 7233 HTTP 206 Range support, avoiding JSON/base64 overhead.
//   - Per-window and per-origin fail-closed IPC capability isolation (DisableIPC + IPCPolicy) and automatic Content-Security-Policy (CSP) delivery.
//   - Built-in Zero-Cgo Tauri v2-compatible desktop plugins (window, event, opener, fs + watch, dialog, clipboard, shell, path, app, process, os, tray, menu, global-shortcut, autostart, window-state, deep-link, notification, single-instance, sql, store, http, upload, log, and Minisign Ed25519 updater).
//   - Agent-native --smoke-test verification that boots a real native WebView, exercises JSON IPC, gouri:// binary streaming, and plugins, and exits cleanly.
//   - Automated Tauri v2 migration tooling (gouri migrate) and @gouri-apps/tauri-compat frontend shim.
//
// # Package Layout
//
// Application code imports subpackages under pkg/ rather than this root package:
//
//   - [github.com/choism4/gouri/cmd/gouri]: CLI (init, dev --smoke-test, verify, generate bindings, doctor, build, migrate, signer, skill)
//   - [github.com/choism4/gouri/pkg/gouri]: High-level 20-line Go-first API (New, Handle/HandleValue, Stream, built-in `gouri verify` probe)
//   - [github.com/choism4/gouri/pkg/core]: Locked application, window, WebView hook, menu, and gouri.conf.json contracts
//   - [github.com/choism4/gouri/pkg/runtime]: Platform-neutral App factory (NewApp, NewSlimApp) and main-thread dispatcher
//   - [github.com/choism4/gouri/pkg/ipc]: Command Router, generic Handle[Args, Resp] binding, BindStruct reflection, IPCPolicy ACLs, Channel[T], BinaryRegistry, and .d.ts generation
//   - [github.com/choism4/gouri/pkg/protocol]: gouri:// custom scheme router, FSAssetProvider, DevProxyProvider, auto-CSP, and HTTP 206 Range streaming
//   - [github.com/choism4/gouri/pkg/plugin]: Built-in Zero-Cgo desktop plugins and Tauri v2 plugin subpackages
//   - [github.com/choism4/gouri/pkg/migrate]: Tauri v2 config, capability, and Rust #[tauri::command] scanner and Go codegen
//   - [github.com/choism4/gouri/pkg/minisign]: Pure Go Minisign Ed25519 key and signature support compatible with tauri signer
//
// # Quick Start
//
// Install the CLI without Cgo:
//
//	CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@latest
//	gouri init my-app
//	gouri dev --dir ./my-app --smoke-test
//	gouri build --dir ./my-app
//
// Documentation, benchmarks, and migration guides are published at
// https://choism4.github.io/gouri/ and https://github.com/choism4/gouri.
package gouri
