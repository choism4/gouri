// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime 2.12.4, src/lib.rs (crate documentation) and src/window.rs,
// src/webview.rs (module documentation).

// Package tauriruntime is the contract between tauri and the runtime below it: tauri is written
// against the interfaces here, and a runtime (upstream: tauri-runtime-wry) implements them.
//
// The rules that Rust expresses in types, and that hold for every implementation, are in
// port/ARCHITECTURE.md under "The runtime contract". In short:
//
//   - A Runtime belongs to the thread that made it. RuntimeHandle, EventLoopProxy, WindowDispatch
//     and WebviewDispatch may be used from every goroutine, and copying one is Clone.
//   - On the main thread a command runs before it returns, nested in whatever is running there.
//     From elsewhere a command is queued, and a getter waits for the answer.
//   - A window is gone once its close is approved or Destroy has its turn, a webview once Close has
//     its turn. WindowEventDestroyed comes later and is the last event.
//   - After the loop has ended every call that can fail does, and none hangs or crashes.
//   - The runtime owns windows and webviews. What is pending belongs to whoever holds it, until
//     Take or Close.
//
// Upstream is a crate with the modules dpi, monitor, webview and window. They refer to each other,
// which Go packages cannot, so here they are files of one package. A type that was told apart by
// its module or enum has that as a prefix (WindowEventResized, RunEventReady).
//
// Nothing public uses this package yet.
package tauriruntime
