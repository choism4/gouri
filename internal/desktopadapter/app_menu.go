//go:build (darwin && !ios) || windows || (linux && !android)

package desktopadapter

import (
	"slices"

	"github.com/choism4/gouri/internal/desktopmonitor"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/core"
)

// CloneMenuItems snapshots deferred menu edits, including optional flags
// and the distinction between a leaf and an empty submenu.
func CloneMenuItems(items []core.MenuItem) []core.MenuItem {
	items = slices.Clone(items)
	for i := range items {
		items[i].Submenu = CloneMenuItems(items[i].Submenu)
		for _, p := range []**bool{&items[i].Enabled, &items[i].Checked} {
			if *p != nil {
				v := **p
				*p = &v
			}
		}
	}
	return items
}

// BuildAppMenu builds a native Tauri tree. The caller owns the result.
func BuildAppMenu(h *tauri.AppHandle, menu core.AppMenu) (*tauri.Menu, error) {
	if menu.Default {
		return tauri.DefaultMenu(h)
	}
	var m *tauri.Menu
	var err error
	if menu.ID == "" {
		m, err = tauri.NewMenu(h)
	} else {
		m, err = tauri.NewMenuWithID(h, menu.ID)
	}
	if err != nil {
		return nil, err
	}
	if err = appendNativeItems(h, m, menu.Items); err != nil {
		m.Close()
		return nil, err
	}
	return m, nil
}

func appendNativeItems(h *tauri.AppHandle, dst interface{ Append(tauri.IsMenuItem) error }, items []core.MenuItem) error {
	for _, s := range items {
		item, err := BuildMenuItem(h, s)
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

// BuildMenuItem constructs one item or submenu. The caller owns the result.
func BuildMenuItem(h *tauri.AppHandle, s core.MenuItem) (tauri.IsMenuItem, error) {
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

// Menu installs a window-specific menu when the new window is built.
// A later app-wide replacement leaves it alone.
func (b *WebviewWindowBuilder) Menu(menu core.AppMenu) *WebviewWindowBuilder {
	menu.Items = CloneMenuItems(menu.Items)
	b.edits = append(b.edits, func(h *tauri.AppHandle, w *tauri.WebviewWindowBuilder) (*tauri.WebviewWindowBuilder, error) {
		bar, err := BuildAppMenu(h, menu)
		if err != nil {
			return nil, err
		}
		defer bar.Close()
		return w.Menu(bar), nil
	})
	return b
}

// A native window and a webview window share the same menu operations.
// Name the embedded display adapter separately so Window remains the
// original *tauri.Window even for a window without webviews.
type monitoredWindow = desktopmonitor.Window
type ManagedWindow struct{ monitoredWindow }

func WrapWindow(w *tauri.Window) ManagedWindow {
	return ManagedWindow{monitoredWindow{Window: w}}
}

// SetMenu replaces the menu on this window without changing the app menu.
func (w *ManagedWebviewWindow) SetMenu(menu core.AppMenu) error {
	return WrapWindow(w.Window).SetMenu(menu)
}

func (w ManagedWindow) SetMenu(menu core.AppMenu) error {
	bar, err := BuildAppMenu(w.AppHandle(), menu)
	if err != nil {
		return err
	}
	defer bar.Close()
	old, err := w.Window.SetMenu(bar)
	if old != nil {
		old.Close()
	}
	return err
}

// RemoveMenu removes this window's menu, releasing the previous handle.
func (w *ManagedWebviewWindow) RemoveMenu() error {
	return WrapWindow(w.Window).RemoveMenu()
}

func (w ManagedWindow) RemoveMenu() error {
	old, err := w.Window.RemoveMenu()
	if old != nil {
		old.Close()
	}
	return err
}

// Window menu listeners are keyed by label in Tauri. Forward the window
// supplied on dispatch, which may be a new window with the same label.
func WindowMenuListener(fn func(core.MenuWindow, string)) func(*tauri.Window, tauri.MenuEvent) {
	return func(w *tauri.Window, e tauri.MenuEvent) { fn(w, e.ID) }
}

// OnMenuEvent sets the listener for this window's label at build time.
func (b *WebviewWindowBuilder) OnMenuEvent(fn func(core.MenuWindow, string)) *WebviewWindowBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.OnMenuEvent(WindowMenuListener(fn))
	})
}

// OnMenuEvent replaces the listener for this window's label.
func (w *ManagedWebviewWindow) OnMenuEvent(fn func(core.MenuWindow, string)) {
	WrapWindow(w.Window).OnMenuEvent(fn)
}

func (w ManagedWindow) OnMenuEvent(fn func(core.MenuWindow, string)) {
	if fn != nil {
		w.Window.OnMenuEvent(WindowMenuListener(fn))
	}
}
