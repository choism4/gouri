// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/mod.rs, the parts for Windows.

package tauri

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/muda/platform_impl/windows"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

type windowsMenus struct{ *windows.Backend }

func newMenuSystem(h *AppHandle) (menuSystem, error) {
	return windowsMenus{windows.NewBackend(windows.System, func(f func()) { _ = h.RunOnMainThread(f) })}, nil
}

func (windowsMenus) targetOS() muda.TargetOS { return muda.TargetOSWindows }

func (windowsMenus) rawWindow(w *Window) (rt.RawWindow, error) {
	owner, ok := any(w).(interface{ HWND() (uintptr, error) })
	if !ok {
		return rt.RawWindow{}, MissingSliceError{"window/mod.rs hwnd"}
	}
	hwnd, err := owner.HWND()
	return rt.RawWindow{HWND: hwnd}, err
}

func (s windowsMenus) popup(menu muda.ContextMenu, w *Window, position dpi.Position) error {
	raw, err := s.rawWindow(w)
	if err != nil {
		if _, missing := err.(MissingSliceError); missing {
			return err
		}
		return nil // as upstream
	}
	// ShowContextMenuForHwnd has no error for a menu that is open or being changed.
	if err := menu.WithPlatform(func(muda.PlatformContainer) {}); err != nil {
		return err
	}
	windows.ShowContextMenuForHwnd(menu, windows.HWND(raw.HWND), position)
	return nil
}

func (windowsMenus) initForWindow(menu *muda.Menu, w rt.RawWindow, theme muda.MenuTheme) error {
	return windows.InitForHwndWithTheme(menu, windows.HWND(w.HWND), theme)
}

func (s windowsMenus) with(w *Window, f func(windows.HWND) error) error {
	raw, err := s.rawWindow(w)
	if err != nil {
		return err
	}
	return f(windows.HWND(raw.HWND))
}

func (s windowsMenus) removeForWindow(menu *muda.Menu, w *Window) error {
	return s.with(w, func(h windows.HWND) error { return windows.RemoveForHwnd(menu, h) })
}

func (s windowsMenus) hideForWindow(menu *muda.Menu, w *Window) error {
	return s.with(w, func(h windows.HWND) error { return windows.HideForHwnd(menu, h) })
}

func (s windowsMenus) showForWindow(menu *muda.Menu, w *Window) error {
	return s.with(w, func(h windows.HWND) error { return windows.ShowForHwnd(menu, h) })
}

func (s windowsMenus) isVisibleOnWindow(menu *muda.Menu, w *Window) (visible bool) {
	_ = s.with(w, func(h windows.HWND) error {
		visible = windows.IsVisibleOnHwnd(menu, h)
		return nil
	})
	return visible
}

func (s windowsMenus) setThemeForWindow(menu *muda.Menu, w *Window, theme muda.MenuTheme) error {
	return s.with(w, func(h windows.HWND) error { return windows.SetThemeForHwnd(menu, h, theme) })
}

func (windowsMenus) haccel(menu *muda.Menu) uintptr { return uintptr(windows.Haccel(menu)) }
func (windowsMenus) hpopupmenu(menu muda.ContextMenu) uintptr {
	return uintptr(windows.Hpopupmenu(menu))
}
