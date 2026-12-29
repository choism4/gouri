// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// The GTK child layout of tauri-runtime-wry 2.13, window/linux.rs.
type gtkWebviewHost interface {
	addWebviewContainer(*tao.Window, func(dpi.LogicalSizeF32)) *gtkWebviewRoom
}

type gtkWebviewRoom struct {
	widget      any
	size        dpi.LogicalSizeF32
	otherHeight func() int32
	release     func()
}

func (w *sharedWindow) webviewRoom(scale float64) dpi.LogicalSizeF32 {
	r := w.gtkRoom
	if r != nil && r.size.Width > 1 && r.size.Height > 1 {
		return r.size
	}
	size := orZero(w.InnerSize().ToLogicalF32(scale))
	if r != nil {
		// Before GTK's first allocation only the menu contributes to
		// the minimum height of the box.
		size.Height = max(1, size.Height-float32(r.otherHeight()))
	}
	return size
}
