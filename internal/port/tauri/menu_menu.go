// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/menu.rs.

package tauri

import (
	"errors"
	"log/slog"
	"slices"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

const (
	// WindowSubmenuID is the menu ID of the window sub menu, which is the "Window" menu on macOS.
	WindowSubmenuID = "__tauri_window_menu__"
	// HelpSubmenuID is the menu ID of the help sub menu, which is the "Help" menu on macOS.
	HelpSubmenuID = "__tauri_help_menu__"
)

// nativeMenuList is what muda.Menu and muda.Submenu have in common.
type nativeMenuList interface {
	nativeMenuObject
	muda.ContextMenu
	Append(muda.IsMenuItem) error
	Prepend(muda.IsMenuItem) error
	Insert(muda.IsMenuItem, int) error
	Remove(muda.IsMenuItem) error
	RemoveAt(int) (muda.MenuItemKind, error)
}

// menuList has the methods that menu.rs and submenu.rs both have.
type menuList[N nativeMenuList] struct{ menuHandle[N] }

// HPopupMenu returns the HMENU for this context menu, and errors.ErrUnsupported except on Windows.
func (m *menuList[N]) HPopupMenu() (popup uintptr, err error) {
	err = doMain(&m.menuHandle, func(i *menuInner[N]) error {
		system, ok := i.system.(windowMenuSystem)
		if !ok || i.system.targetOS() != muda.TargetOSWindows {
			return errors.ErrUnsupported
		}
		popup = system.hpopupmenu(i.native)
		return nil
	})
	return popup, err
}

// Popup shows this menu as a context menu at the cursor position. It returns when the menu is gone.
func (m *menuList[N]) Popup(w *Window) error { return m.popupInner(w, nil) }

// PopupAt shows this menu as a context menu at a position relative to the window's top-left corner.
func (m *menuList[N]) PopupAt(w *Window, position dpi.Position) error {
	return m.popupInner(w, position)
}

func (m *menuList[N]) popupInner(w *Window, position dpi.Position) error {
	return doMain(&m.menuHandle, func(i *menuInner[N]) error { return i.system.popup(i.native, w, position) })
}

func (m *menuList[N]) innerContextOwned() (muda.ContextMenu, error) {
	var hold menuHandle[N]
	if m == nil || !m.retain(&hold) {
		return nil, menuError(muda.ErrClosed)
	}
	defer hold.Close()
	return ownedContextMenu{hold.inner.native.CloneContextMenu(), hold.inner.app}, nil
}

// ownedContextMenu is another owner of a native menu. It can be the last one, so Close does it on the main
// thread.
type ownedContextMenu struct {
	muda.ContextMenu
	app *AppHandle
}

func (m ownedContextMenu) Close() { _ = m.app.RunOnMainThread(m.ContextMenu.Close) }

// add calls native with the item and keeps it at position, the end for -1.
func (m *menuList[N]) add(item IsMenuItem, position int, native func(N, muda.IsMenuItem) error) error {
	kind, err := kindOf(item)
	if err != nil {
		return err
	}
	added := false
	err = doMain(&m.menuHandle, func(i *menuInner[N]) error {
		// Upstream panics here in Vec::insert, when muda has the item already. This list can be shorter than
		// that of muda, see Remove.
		if position > len(i.items) {
			return muda.ErrInvalidPosition
		}
		if err := native(i.native, kind.innerMuda()); err != nil {
			return err
		}
		added = true
		i.mu.Lock()
		defer i.mu.Unlock()
		if position < 0 {
			i.items = append(i.items, kind)
		} else {
			i.items = slices.Insert(i.items, position, kind)
		}
		return nil
	})
	if !added {
		kind.Close()
	}
	return err
}

// Append adds a menu item to the end of this menu.
func (m *menuList[N]) Append(item IsMenuItem) error { return m.add(item, -1, N.Append) }

// AppendItems adds menu items to the end of this menu. It stops at the first error.
func (m *menuList[N]) AppendItems(items ...IsMenuItem) error {
	for _, item := range items {
		if err := m.Append(item); err != nil {
			return err
		}
	}
	return nil
}

// Prepend adds a menu item to the beginning of this menu.
func (m *menuList[N]) Prepend(item IsMenuItem) error { return m.add(item, 0, N.Prepend) }

// PrependItems adds menu items to the beginning of this menu. It stops at the first error.
func (m *menuList[N]) PrependItems(items ...IsMenuItem) error { return m.InsertItems(items, 0) }

// Insert inserts a menu item at the specified position. A position past the end is
// muda.ErrInvalidPosition, where upstream panics.
func (m *menuList[N]) Insert(item IsMenuItem, position int) error {
	if position < 0 {
		return menuError(muda.ErrInvalidPosition)
	}
	return m.add(item, position, func(n N, i muda.IsMenuItem) error { return n.Insert(i, position) })
}

// InsertItems inserts menu items at the specified position. It stops at the first error.
func (m *menuList[N]) InsertItems(items []IsMenuItem, position int) error {
	for i, item := range items {
		if err := m.Insert(item, position+i); err != nil {
			return err
		}
	}
	return nil
}

// Remove removes a menu item. As upstream it forgets every item with the same id, although muda only
// removes this one.
func (m *menuList[N]) Remove(item IsMenuItem) error {
	kind, err := kindOf(item)
	if err != nil {
		return err
	}
	defer kind.Close()
	var gone []MenuItemKind
	err = doMain(&m.menuHandle, func(i *menuInner[N]) error {
		if err := i.native.Remove(kind.innerMuda()); err != nil {
			return err
		}
		i.mu.Lock()
		defer i.mu.Unlock()
		var kept []MenuItemKind
		for _, item := range i.items {
			if item.ID() == kind.ID() {
				gone = append(gone, item)
			} else {
				kept = append(kept, item)
			}
		}
		i.items = kept
		return nil
	})
	for _, item := range gone {
		item.Close()
	}
	return err
}

// RemoveAt removes the menu item at the specified position and returns it. It is false if there is none.
func (m *menuList[N]) RemoveAt(position int) (removed MenuItemKind, ok bool, err error) {
	if position < 0 {
		return MenuItemKind{}, false, nil
	}
	err = doMain(&m.menuHandle, func(i *menuInner[N]) error {
		if position >= len(i.items) {
			items := i.native.Items()
			for _, item := range items {
				item.Close()
			}
			if position < len(items) {
				// Upstream panics in Vec::remove, when muda has removed the item already.
				return muda.ErrInvalidPosition
			}
			return nil
		}
		native, err := i.native.RemoveAt(position)
		if err != nil || native == nil {
			return err
		}
		native.Close()
		i.mu.Lock()
		defer i.mu.Unlock()
		removed, ok = i.items[position], true
		i.items = slices.Delete(i.items, position, position+1)
		return nil
	})
	return removed, ok, err
}

// Get retrieves the menu item matching the given identifier. It is false if there is none.
func (m *menuList[N]) Get(id string) (MenuItemKind, bool) {
	items, _ := m.Items()
	var found MenuItemKind
	ok := false
	for _, item := range items {
		if !ok && item.ID() == id {
			found, ok = item, true
		} else {
			item.Close()
		}
	}
	return found, ok
}

// Items returns a list of menu items that has been added to this menu.
func (m *menuList[N]) Items() ([]MenuItemKind, error) {
	var hold menuHandle[N]
	if m == nil || !m.retain(&hold) {
		return nil, menuError(muda.ErrClosed)
	}
	defer hold.Close()
	hold.inner.mu.Lock()
	defer hold.inner.mu.Unlock()
	items := make([]MenuItemKind, len(hold.inner.items))
	for i, item := range hold.inner.items {
		items[i] = item.Clone()
	}
	return items, nil
}

// NewMenu creates a new menu.
func NewMenu(manager Manager) (*Menu, error) { return newMenu(manager, nil) }

// NewMenuWithID creates a new menu with the specified id.
func NewMenuWithID(manager Manager, id string) (*Menu, error) { return newMenu(manager, &id) }

func newMenu(manager Manager, id *string) (*Menu, error) {
	m := new(Menu)
	err := newOnMain(&m.menuHandle, manager, func(system menuSystem) (*muda.Menu, error) {
		if id == nil {
			return muda.NewMenu(system)
		}
		return muda.NewMenuWithID(system, muda.NewMenuId(*id))
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// withItems appends items to a new menu and closes the menu if that fails.
func withItems[M interface {
	comparable
	AppendItems(...IsMenuItem) error
	Close()
}](m M, err error, items []IsMenuItem) (M, error) {
	var none M
	if err != nil {
		return none, err
	}
	if err := m.AppendItems(items...); err != nil {
		m.Close()
		return none, err
	}
	return m, nil
}

// NewMenuWithItems creates a new menu with given items. It calls NewMenu and Menu.AppendItems internally.
func NewMenuWithItems(manager Manager, items ...IsMenuItem) (*Menu, error) {
	m, err := NewMenu(manager)
	return withItems(m, err, items)
}

// NewMenuWithIDAndItems creates a new menu with the specified id and given items.
func NewMenuWithIDAndItems(manager Manager, id string, items ...IsMenuItem) (*Menu, error) {
	m, err := NewMenuWithID(manager, id)
	return withItems(m, err, items)
}

// menuOwner collects what one function makes, and its first error.
type menuOwner struct {
	made []IsMenuItem
	err  error
}

func (o *menuOwner) close() {
	for _, item := range slices.Backward(o.made) {
		item.Close()
	}
}

// ownItem keeps a new item until close.
func ownItem[I IsMenuItem](o *menuOwner, item I, err error) IsMenuItem {
	if err != nil {
		o.err = err
		return nil
	}
	o.made = append(o.made, item)
	return item
}

// DefaultMenu creates a menu filled with default menu items and submenus.
func DefaultMenu(h *AppHandle) (*Menu, error) {
	system, err := menuSystemOf(h)
	if err != nil {
		return nil, err
	}
	macos := system.targetOS() == muda.TargetOSMacOS
	linux := !macos && system.targetOS() != muda.TargetOSWindows

	info, bundle := h.PackageInfo(), &h.Config().Bundle
	version := info.Version
	about := &AboutMetadata{Name: &info.Name, Version: &version, Copyright: bundle.Copyright}
	if bundle.Publisher != nil {
		about.Authors = []string{*bundle.Publisher}
	}

	var o menuOwner
	defer o.close()
	item := func(create func(Manager, *string) (*PredefinedMenuItem, error)) IsMenuItem {
		if o.err != nil {
			return nil
		}
		i, err := create(h, nil)
		return ownItem(&o, i, err)
	}
	separator := func() IsMenuItem {
		return item(func(m Manager, _ *string) (*PredefinedMenuItem, error) { return NewSeparator(m) })
	}
	aboutItem := func() IsMenuItem {
		return item(func(m Manager, text *string) (*PredefinedMenuItem, error) { return NewAbout(m, text, about) })
	}
	submenu := func(id *string, text string, items ...IsMenuItem) IsMenuItem {
		if o.err != nil {
			return nil
		}
		s, err := newSubmenu(h, id, text, true, nil, nil)
		s, err = withItems(s, err, items)
		return ownItem(&o, s, err)
	}

	windowID, helpID := WindowSubmenuID, HelpSubmenuID
	windowItems := []IsMenuItem{item(NewMinimize), item(NewMaximize)}
	if macos {
		windowItems = append(windowItems, separator())
	}
	windowMenu := submenu(&windowID, "Window", append(windowItems, item(NewCloseWindow))...)
	var helpItems []IsMenuItem
	if !macos {
		helpItems = append(helpItems, aboutItem())
	}
	helpMenu := submenu(&helpID, "Help", helpItems...)

	var items []IsMenuItem
	if macos {
		items = append(items, submenu(nil, info.Name, aboutItem(), separator(), item(NewServices), separator(),
			item(NewHide), item(NewHideOthers), separator(), item(NewQuit)))
	}
	if !linux {
		file := []IsMenuItem{item(NewCloseWindow)}
		if !macos {
			file = append(file, item(NewQuit))
		}
		items = append(items, submenu(nil, "File", file...))
	}
	items = append(items, submenu(nil, "Edit", item(NewUndo), item(NewRedo), separator(), item(NewCut),
		item(NewCopy), item(NewPaste), item(NewSelectAll)))
	if macos {
		items = append(items, submenu(nil, "View", item(NewFullscreen)))
	}
	items = append(items, windowMenu, helpMenu)
	if o.err != nil {
		return nil, o.err
	}
	return NewMenuWithItems(h, items...)
}

// SetAsAppMenu sets the application menu to this menu and returns the one before. See AppHandle.SetMenu.
func (m *Menu) SetAsAppMenu() (*Menu, error) {
	hold := m.Clone()
	if hold == nil {
		return nil, menuError(muda.ErrClosed)
	}
	defer hold.Close()
	return hold.AppHandle().SetMenu(hold)
}

// SetAsWindowMenu sets the window menu to this menu and returns the one before. See Window.SetMenu.
func (m *Menu) SetAsWindowMenu(w *Window) (*Menu, error) {
	hold := m.Clone()
	if hold == nil {
		return nil, menuError(muda.ErrClosed)
	}
	defer hold.Close()
	owner, ok := any(w).(interface{ SetMenu(*Menu) (*Menu, error) })
	if !ok {
		return nil, MissingSliceError{"window/mod.rs set_menu"}
	}
	return owner.SetMenu(hold)
}

// What follows is called by the window and the application on the main thread, where upstream calls muda
// through Menu::inner.

// native calls f with the native menu.
func (m *Menu) native(f func(*menuInner[*muda.Menu]) error) error {
	hold := m.Clone()
	if hold == nil {
		return menuError(muda.ErrClosed)
	}
	defer hold.Close()
	return menuError(f(hold.inner))
}

func (m *Menu) nativeBar(f func(*muda.Menu, windowMenuSystem) error) error {
	return m.native(func(i *menuInner[*muda.Menu]) error {
		system, ok := i.system.(windowMenuSystem)
		if !ok {
			return errors.ErrUnsupported
		}
		return f(i.native, system)
	})
}

func (m *Menu) initForWindow(raw rt.RawWindow, theme *tauriutils.Theme) error {
	return m.nativeBar(func(n *muda.Menu, s windowMenuSystem) error {
		return s.initForWindow(n, raw, mapToMenuTheme(theme))
	})
}

// The next ones have no result upstream either, which ignores that of muda. The error is logged here.

func logMenuError(call string, err error) {
	if err != nil {
		slog.Debug("tauri::menu: "+call+" failed", "error", err)
	}
}

func (m *Menu) initForWindowNative(w *Window, theme *tauriutils.Theme) {
	logMenuError("init_for_window", m.nativeBar(func(n *muda.Menu, s windowMenuSystem) error {
		raw, err := s.rawWindow(w)
		if err != nil {
			return err
		}
		return s.initForWindow(n, raw, mapToMenuTheme(theme))
	}))
}

func (m *Menu) removeForWindowNative(w *Window) {
	logMenuError("remove_for_window", m.nativeBar(func(n *muda.Menu, s windowMenuSystem) error { return s.removeForWindow(n, w) }))
}

func (m *Menu) hideForWindowNative(w *Window) {
	logMenuError("hide_for_window", m.nativeBar(func(n *muda.Menu, s windowMenuSystem) error { return s.hideForWindow(n, w) }))
}

func (m *Menu) showForWindowNative(w *Window) {
	logMenuError("show_for_window", m.nativeBar(func(n *muda.Menu, s windowMenuSystem) error { return s.showForWindow(n, w) }))
}

func (m *Menu) isVisibleOnWindowNative(w *Window) (visible bool) {
	_ = m.nativeBar(func(n *muda.Menu, s windowMenuSystem) error {
		visible = s.isVisibleOnWindow(n, w)
		return nil
	})
	return visible
}

func (m *Menu) setThemeForWindowNative(w *Window, theme *tauriutils.Theme) {
	logMenuError("set_theme_for_window", m.nativeBar(func(n *muda.Menu, s windowMenuSystem) error {
		return s.setThemeForWindow(n, w, mapToMenuTheme(theme))
	}))
}

// haccel returns the HACCEL of the menu, 0 if there is none.
func (m *Menu) haccel() (table uintptr) {
	_ = m.nativeBar(func(n *muda.Menu, s windowMenuSystem) error {
		table = s.haccel(n)
		return nil
	})
	return table
}

func (m *Menu) nativeApp(f func(*muda.Menu, appMenuSystem) error) error {
	return m.native(func(i *menuInner[*muda.Menu]) error {
		system, ok := i.system.(appMenuSystem)
		if !ok {
			return errors.ErrUnsupported
		}
		return f(i.native, system)
	})
}

// initForApp is init_app_menu in src/app.rs: the menu bar, and in it the menus that AppKit fills.
func (m *Menu) initForApp() error {
	if err := m.nativeApp(func(n *muda.Menu, s appMenuSystem) error { return s.initForApp(n) }); err != nil {
		return err
	}
	for _, x := range []struct {
		id  string
		set func(*Submenu) error
	}{{WindowSubmenuID, (*Submenu).SetAsWindowsMenuForNSApp}, {HelpSubmenuID, (*Submenu).SetAsHelpMenuForNSApp}} {
		item, ok := m.Get(x.id)
		if !ok {
			continue
		}
		var err error
		if submenu, ok := item.AsSubmenu(); ok {
			err = x.set(submenu)
		}
		item.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (m *Menu) removeForApp() error {
	return m.nativeApp(func(n *muda.Menu, s appMenuSystem) error { return s.removeForApp(n) })
}
