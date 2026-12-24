// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/tray/mod.rs, for Linux.

//go:build linux && !android

package tauri

import (
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/trayicon/platform_impl/gtk"
)

type gtkTray struct{ *gtk.Backend }

// newTraySystem loads the library of the indicator on the main thread.
func newTraySystem(h *AppHandle) (traySystem, error) {
	var failed error
	b, err := runMainThread(h, func() (b *gtk.Backend) {
		b, failed = gtk.Load()
		return b
	})
	if err == nil {
		err = failed
	}
	if err != nil {
		return nil, err
	}
	return gtkTray{b}, nil
}

func (gtkTray) targetOS() muda.TargetOS { return muda.TargetOSLinux }
