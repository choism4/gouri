// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/window/mod.rs, the part of ns_window that asks AppKit.

//go:build darwin && !ios

package tauri

import (
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func nsViewWindow(view uintptr) uintptr {
	return objc.SendUintptr(pureobjc.ID(view), objc.Sel("window"))
}
