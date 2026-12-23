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
	"github.com/choism4/gouri/internal/port/sys/gobject"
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

// gtkPointer is the number of a GObject of the runtime, 0 for none.
func gtkPointer(v any) uintptr {
	p, _ := v.(uintptr)
	return p
}

// withWindow gives back the references of its own that the runtime hands out.
func (gtkMenus) withWindow(w *Window, f func(rt.RawWindow) error) error {
	owner, ok := any(w).(interface {
		GTKWindow() (any, error)
		DefaultVBox() (any, error)
	})
	if !ok {
		return MissingSliceError{"window/mod.rs gtk_window"}
	}
	g, err := gobject.Load()
	if err != nil {
		return err
	}
	var raw rt.RawWindow
	defer func() {
		for _, v := range []any{raw.DefaultVBox, raw.GTKWindow} {
			if p := gtkPointer(v); p != 0 {
				g.Unref(p)
			}
		}
	}()
	if raw.GTKWindow, err = owner.GTKWindow(); err != nil {
		return err
	}
	if raw.DefaultVBox, err = owner.DefaultVBox(); err != nil {
		return err
	}
	return f(raw)
}

func (s gtkMenus) popup(menu muda.ContextMenu, w *Window, position dpi.Position) error {
	var found bool
	err := s.with(w, func(p uintptr) (err error) {
		found = true
		_, err = gtk.ShowContext(menu, p, position)
		return err
	})
	return popupError(found, err)
}

func (gtkMenus) initForWindow(menu *muda.Menu, w rt.RawWindow, _ muda.MenuTheme) error {
	return gtk.InitForWindow(menu, gtkPointer(w.GTKWindow), gtkPointer(w.DefaultVBox))
}

func (s gtkMenus) with(w *Window, f func(uintptr) error) error {
	return s.withWindow(w, func(raw rt.RawWindow) error { return f(gtkPointer(raw.GTKWindow)) })
}

func (s gtkMenus) removeForWindow(menu *muda.Menu, w *Window) error {
	return s.with(w, func(p uintptr) error { return gtk.RemoveForWindow(menu, p) })
}

func (s gtkMenus) hideForWindow(menu *muda.Menu, w *Window) error {
	return s.with(w, func(p uintptr) error { return gtk.SetVisible(menu, p, false) })
}

func (s gtkMenus) showForWindow(menu *muda.Menu, w *Window) error {
	return s.with(w, func(p uintptr) error { return gtk.SetVisible(menu, p, true) })
}

func (s gtkMenus) isVisibleOnWindow(menu *muda.Menu, w *Window) (visible bool) {
	_ = s.with(w, func(p uintptr) error {
		visible = gtk.Visible(menu, p)
		return nil
	})
	return visible
}

// Only Windows has these.
func (gtkMenus) setThemeForWindow(*muda.Menu, *Window, muda.MenuTheme) error { return nil }
func (gtkMenus) haccel(*muda.Menu) uintptr                                   { return 0 }
func (gtkMenus) hpopupmenu(muda.ContextMenu) uintptr                         { return 0 }
