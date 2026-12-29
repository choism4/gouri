//go:build (darwin && !ios) || windows || (linux && !android)

package desktopadapter

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/choism4/gouri/internal/desktopmonitor"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/pkg/core"
)

// CloneMenuItems snapshots deferred menu edits, including optional flags
// and the distinction between a leaf and an empty submenu.
func CloneMenuItems(items []core.MenuItem) []core.MenuItem {
	items = slices.Clone(items)
	for i := range items {
		items[i].Submenu = CloneMenuItems(items[i].Submenu)
		if icon := items[i].Icon; icon != nil {
			v := *icon
			items[i].Icon = &v
		}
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
		sub, err := BuildSubmenu(h, s, nil)
		if err != nil {
			return nil, err
		}
		return sub, nil
	}
	if s.Role != "" {
		if s.Handler != nil || s.Icon != nil {
			return nil, errors.New("menu: expected a normal, check or icon item")
		}
		var label *string
		if s.Label != "" {
			label = &s.Label
		}
		return tauri.NewPredefinedMenuItem(h, s.Role, label)
	}
	if s.Icon != nil {
		return BuildIconMenuItem(h, s, nil)
	}
	if s.Checked != nil {
		return buildActionItem(h, s, tauri.NewCheckMenuItemBuilder(s.Label).Checked(*s.Checked))
	}
	return buildActionItem(h, s, tauri.NewMenuItemBuilder(s.Label))
}

// ParseNativeIcon uses the same variant names as Tauri menu IPC.
func ParseNativeIcon(name string) (tauri.NativeIcon, error) {
	data, _ := json.Marshal(name)
	var icon tauri.NativeIcon
	err := icon.UnmarshalJSON(data)
	return icon, err
}

func menuImages(h *tauri.AppHandle, spec *core.MenuItemIcon, icon *image.Image) (*image.Image, *tauri.NativeIcon, error) {
	if icon != nil || spec == nil {
		return icon, nil, nil
	}
	if spec.DefaultWindowIcon {
		if spec.Native != "" {
			return nil, nil, errors.New("menu: cannot use both default and native icons")
		}
		if img := h.DefaultWindowIcon(); img != nil {
			i := image.New(img.RGBA, img.Width, img.Height)
			return &i, nil, nil
		}
		if !spec.AllowMissing {
			return nil, nil, errors.New("menu: missing default window icon")
		}
	}
	if spec.Native != "" {
		native, err := ParseNativeIcon(spec.Native)
		if err != nil {
			return nil, nil, err
		}
		return nil, &native, nil
	}
	return nil, nil, nil
}

// BuildSubmenu retains the child items in the new submenu. An explicit
// image can come from a webview's resources.
func BuildSubmenu(h *tauri.AppHandle, s core.MenuItem, icon *image.Image) (*tauri.Submenu, error) {
	if s.Handler != nil || s.Checked != nil || s.Role != "" {
		return nil, errors.New("menu: expected a submenu without an action, check state or role")
	}
	custom, native, err := menuImages(h, s.Icon, icon)
	if err != nil {
		return nil, err
	}
	b := tauri.NewSubmenuBuilder(h, s.Label).Enabled(s.IsEnabled())
	if s.ID != "" {
		b.ID(s.ID)
	}
	if custom != nil {
		b.SubmenuIcon(*custom)
	} else if native != nil {
		b.SubmenuNativeIcon(*native)
	}
	sub, err := b.Build()
	if err != nil {
		return nil, err
	}
	if err = appendNativeItems(h, sub, s.Submenu); err != nil {
		sub.Close()
		return nil, err
	}
	return sub, nil
}

// BuildIconMenuItem also supports an explicit image from a webview.
func BuildIconMenuItem(h *tauri.AppHandle, s core.MenuItem, icon *image.Image) (*tauri.IconMenuItem, error) {
	if s.Checked != nil || s.Role != "" || s.Submenu != nil {
		return nil, errors.New("menu: icon item cannot be a check item, predefined item or submenu")
	}
	custom, native, err := menuImages(h, s.Icon, icon)
	if err != nil {
		return nil, err
	}
	b := tauri.NewIconMenuItemBuilder(s.Label)
	if custom != nil {
		b = b.Icon(*custom)
	} else if native != nil {
		b = b.NativeIcon(*native)
	}
	return buildActionItem(h, s, b)
}

// Attach the handler before returning the owned item. Appending the item
// retains the registration even after appendNativeItems drops its handle.
func buildActionItem[T core.ActivatedMenuItem, B interface {
	Enabled(bool) B
	ID(string) B
	Accelerator(string) B
	Handler(func(T, tauri.MenuEvent)) B
	Build(tauri.Manager) (T, error)
}](h *tauri.AppHandle, s core.MenuItem, b B) (T, error) {
	b = b.Enabled(s.IsEnabled())
	if s.ID != "" {
		b = b.ID(s.ID)
	}
	if s.Accelerator != "" {
		b = b.Accelerator(s.Accelerator)
	}
	if fn := s.Handler; fn != nil {
		b = b.Handler(func(item T, event tauri.MenuEvent) { fn(item, event.ID) })
	}
	return b.Build(h)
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
