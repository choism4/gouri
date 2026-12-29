//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/core"
)

// WithAppMenu installs a Tauri menu at Builder::menu time. Unlike a Go
// menu, its items use the native IDs and accelerators as written. Replacing
// it through the guest API must return the same resource tree.
func WithAppMenu(id string, items []core.MenuItem, useDefault bool) Option {
	return func(a *App) {
		a.menuItems = nil
		if useDefault {
			a.set.menu = tauri.DefaultMenu
			return
		}
		specs := cloneMenu(items)
		a.set.menu = func(h *tauri.AppHandle) (*tauri.Menu, error) {
			var m *tauri.Menu
			var err error
			if id == "" {
				m, err = tauri.NewMenu(h)
			} else {
				m, err = tauri.NewMenuWithID(h, id)
			}
			if err != nil {
				return nil, err
			}
			if err = appendNativeItems(h, m, specs); err != nil {
				m.Close()
				return nil, err
			}
			return m, nil
		}
	}
}

func appendNativeItems(h *tauri.AppHandle, dst interface{ Append(tauri.IsMenuItem) error }, items []core.MenuItem) error {
	for _, s := range items {
		item, err := makeNativeItem(h, s)
		if err != nil {
			return err
		}
		// Append keeps its own handle, including for a shared submenu.
		err = dst.Append(item)
		item.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func makeNativeItem(h *tauri.AppHandle, s core.MenuItem) (tauri.IsMenuItem, error) {
	if s.Submenu != nil {
		var sub *tauri.Submenu
		var err error
		if s.ID == "" {
			sub, err = tauri.NewSubmenu(h, s.Label, s.IsEnabled())
		} else {
			sub, err = tauri.NewSubmenuWithID(h, s.ID, s.Label, s.IsEnabled())
		}
		if err != nil {
			return nil, err
		}
		if err = appendNativeItems(h, sub, s.Submenu); err != nil {
			sub.Close()
			return nil, err
		}
		return sub, nil
	}
	if s.Role != "" {
		var label *string
		if s.Label != "" {
			label = &s.Label
		}
		return tauri.NewPredefinedMenuItem(h, s.Role, label)
	}
	var key *string
	if s.Accelerator != "" {
		key = &s.Accelerator
	}
	if s.Checked != nil {
		if s.ID == "" {
			return tauri.NewCheckMenuItem(h, s.Label, s.IsEnabled(), *s.Checked, key)
		}
		return tauri.NewCheckMenuItemWithID(h, s.ID, s.Label, s.IsEnabled(), *s.Checked, key)
	}
	if s.ID == "" {
		return tauri.NewMenuItem(h, s.Label, s.IsEnabled(), key)
	}
	return tauri.NewMenuItemWithID(h, s.ID, s.Label, s.IsEnabled(), key)
}

// WithOnMenuEvent registers an app-wide listener on the native builder.
func WithOnMenuEvent(fn func(*tauri.AppHandle, tauri.MenuEvent)) Option {
	return func(a *App) {
		if fn != nil {
			a.set.menuEvents = append(a.set.menuEvents, fn)
		}
	}
}
