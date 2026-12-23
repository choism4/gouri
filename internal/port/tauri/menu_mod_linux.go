// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/mod.rs, the parts for Linux.

//go:build linux && !android

package tauri

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/muda/platform_impl/gtk"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

type gtkMenus struct{ *gtk.Backend }

// newMenuSystem loads GTK on the main thread, which has initialized it.
func newMenuSystem(h *AppHandle) (menuSystem, error) {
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
	return gtkMenus{b}, nil
}

func (gtkMenus) targetOS() muda.TargetOS { return muda.TargetOSLinux }

// gtkPointer is the number of a GObject that the runtime lends while it makes a window, 0 for none.
func gtkPointer(v any) uintptr {
	p, _ := v.(uintptr)
	return p
}

func (gtkMenus) withWindow(w *Window, f func(rt.RawWindow) error) error {
	return lendGTKBox(w, func(window, box uintptr) error { return f(rt.RawWindow{GTKWindow: window, DefaultVBox: box}) })
}

func (gtkMenus) popup(menu muda.ContextMenu, w *Window, position dpi.Position) error {
	return lendGTKWindow(w, true, func(p uintptr) error {
		_, err := gtk.ShowContext(menu, p, position)
		return err
	})
}

func (gtkMenus) initForWindow(menu *muda.Menu, w rt.RawWindow, _ muda.MenuTheme) error {
	return gtk.InitForWindow(menu, gtkPointer(w.GTKWindow), gtkPointer(w.DefaultVBox))
}

func (gtkMenus) removeForWindow(menu *muda.Menu, w *Window) error {
	return lendGTKWindow(w, false, func(p uintptr) error { return gtk.RemoveForWindow(menu, p) })
}

func (gtkMenus) hideForWindow(menu *muda.Menu, w *Window) error {
	return lendGTKWindow(w, false, func(p uintptr) error { return gtk.SetVisible(menu, p, false) })
}

func (gtkMenus) showForWindow(menu *muda.Menu, w *Window) error {
	return lendGTKWindow(w, false, func(p uintptr) error { return gtk.SetVisible(menu, p, true) })
}

func (gtkMenus) isVisibleOnWindow(menu *muda.Menu, w *Window) (visible bool) {
	_ = lendGTKWindow(w, false, func(p uintptr) error {
		visible = gtk.Visible(menu, p)
		return nil
	})
	return visible
}

// Only Windows has these.
func (gtkMenus) setThemeForWindow(*muda.Menu, *Window, muda.MenuTheme) error { return nil }
func (gtkMenus) haccel(*muda.Menu) uintptr                                   { return 0 }
func (gtkMenus) hpopupmenu(muda.ContextMenu) uintptr                         { return 0 }
