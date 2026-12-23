// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/x11/mod.rs.

// Package x11 translates tao's Linux X11 connection and FFI abstractions.
package x11

// DefaultLoader returns the platform X11 library loader (purego on Linux;
// returns descriptive OpenError on non-Linux targets).
func DefaultLoader() Loader {
	return defaultLoader()
}
