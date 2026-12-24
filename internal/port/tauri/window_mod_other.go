// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/window/mod.rs, for the systems without AppKit.

//go:build !darwin || ios

package tauri

func nsViewWindow(uintptr) uintptr { return 0 }
