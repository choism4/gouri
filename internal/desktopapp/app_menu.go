//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"errors"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/core"
)

// WithAppMenu installs a Tauri menu at Builder::menu time. Unlike a Go
// menu, its items use the native IDs and accelerators as written. Replacing
// it through the guest API must return the same resource tree.
func WithAppMenu(menu core.AppMenu) Option {
	return func(a *App) {
		a.menuItems = nil
		spec := menu
		spec.Items = desktopadapter.CloneMenuItems(menu.Items)
		a.set.menu = func(h *tauri.AppHandle) (*tauri.Menu, error) {
			return desktopadapter.BuildAppMenu(h, spec)
		}
	}
}

// SetNativeAppMenu installs a menu on the running app. The manager retains
// its own references to the root and its children, just as for a JS menu.
func (a *App) SetNativeAppMenu(menu core.AppMenu) error {
	h, _ := a.TauriHandle().(*tauri.AppHandle)
	if h == nil {
		return errors.New("app menu: application is not running")
	}
	bar, err := desktopadapter.BuildAppMenu(h, menu)
	if err != nil {
		return err
	}
	defer bar.Close()
	old, err := h.SetMenu(bar)
	if old != nil {
		old.Close()
	}
	return err
}

// WithOnMenuEvent registers an app-wide listener on the native builder.
func WithOnMenuEvent(fn func(*tauri.AppHandle, tauri.MenuEvent)) Option {
	return func(a *App) {
		if fn != nil {
			a.set.menuEvents = append(a.set.menuEvents, fn)
		}
	}
}

// WithOnTrayIconEvent registers an app-wide tray listener on the native builder.
func WithOnTrayIconEvent(fn func(*tauri.AppHandle, tauri.TrayIconEvent)) Option {
	return func(a *App) {
		if fn != nil {
			a.set.trayEvents = append(a.set.trayEvents, fn)
		}
	}
}
