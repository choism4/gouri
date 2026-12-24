// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Go translation of wry 0.57.4, src/webkitgtk.

// Package webkitgtk is the Go translation of wry's WebKitGTK backend, for Linux.
//
// Only internal/port/sys/webkitgtk calls the operating system. Everything here goes through the interface
// in native.go and has no build tag, so the order of the native calls, the references and the threads can be
// tested on every system without a window.
//
// Load has to succeed first, on the thread of GTK. Who holds what is written down in OWNERSHIP.md. The
// runtime does not use this package yet.
package webkitgtk
