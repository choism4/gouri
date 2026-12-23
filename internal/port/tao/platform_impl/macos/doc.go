// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Go translation of tao 0.37.3, src/platform_impl/macos.

// Package macos is the Go translation of tao's macOS backend.
//
// Only appkit_darwin.go and event_key_darwin.go call the operating system. Everything
// else goes through an interface and has no build tag, so the order of the native calls, the
// retain counts and the threads can be tested on every system without a window.
//
// Who retains and releases what is written down in OWNERSHIP.md.
package macos
