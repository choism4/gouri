// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/submenu.rs.

package tauri

import (
	"errors"

	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/tauri/image"
)

// The methods that a submenu shares with a menu are in menu_menu.go.

// NewSubmenu creates a new submenu.
func NewSubmenu(manager Manager, text string, enabled bool) (*Submenu, error) {
	return newSubmenu(manager, nil, text, enabled, nil, nil)
}

// NewSubmenuWithIcon creates a new submenu with an icon, which may be nil.
func NewSubmenuWithIcon(manager Manager, text string, enabled bool, icon *image.Image) (*Submenu, error) {
	return newSubmenu(manager, nil, text, enabled, icon, nil)
}

// NewSubmenuWithNativeIcon creates a new submenu with a native icon, which may be nil.
func NewSubmenuWithNativeIcon(manager Manager, text string, enabled bool, icon *NativeIcon) (*Submenu, error) {
	return newSubmenu(manager, nil, text, enabled, nil, icon)
}

// NewSubmenuWithID creates a new submenu with the specified id.
func NewSubmenuWithID(manager Manager, id, text string, enabled bool) (*Submenu, error) {
	return newSubmenu(manager, &id, text, enabled, nil, nil)
}

// NewSubmenuWithIDAndIcon creates a new submenu with the specified id and an icon, which may be nil.
func NewSubmenuWithIDAndIcon(manager Manager, id, text string, enabled bool, icon *image.Image) (*Submenu, error) {
	return newSubmenu(manager, &id, text, enabled, icon, nil)
}

// NewSubmenuWithIDAndNativeIcon creates a new submenu with the specified id and a native icon, which may be
// nil.
func NewSubmenuWithIDAndNativeIcon(manager Manager, id, text string, enabled bool, icon *NativeIcon) (*Submenu, error) {
	return newSubmenu(manager, &id, text, enabled, nil, icon)
}

func newSubmenu(manager Manager, id *string, text string, enabled bool, icon *image.Image, native *NativeIcon) (*Submenu, error) {
	custom, err := menuIcon(manager, icon)
	if err != nil {
		return nil, err
	}
	defer closeMenuIcon(custom)
	m := new(Submenu)
	err = newOnMain(&m.menuHandle, manager, func(system menuSystem) (s *muda.Submenu, err error) {
		if id == nil {
			s, err = muda.NewSubmenu(system, text, enabled)
		} else {
			s, err = muda.NewSubmenuWithID(system, muda.NewMenuId(*id), text, enabled)
		}
		if err != nil {
			return nil, err
		}
		if custom != nil {
			err = s.SetIcon(custom)
		} else if native != nil {
			err = s.SetNativeIcon(native.inner())
		}
		if err != nil {
			s.Close()
			return nil, err
		}
		return s, nil
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// NewSubmenuWithItems creates a new submenu with given items.
func NewSubmenuWithItems(manager Manager, text string, enabled bool, items ...IsMenuItem) (*Submenu, error) {
	m, err := NewSubmenu(manager, text, enabled)
	return withItems(m, err, items)
}

// NewSubmenuWithIDAndItems creates a new submenu with the specified id and given items.
func NewSubmenuWithIDAndItems(manager Manager, id, text string, enabled bool, items ...IsMenuItem) (*Submenu, error) {
	m, err := NewSubmenuWithID(manager, id, text, enabled)
	return withItems(m, err, items)
}

// Text gets the text for this submenu.
func (m *Submenu) Text() (string, error) { return itemText(&m.menuHandle) }

// SetText sets the text for this submenu; see MenuItem.SetText.
func (m *Submenu) SetText(text string) error { return setItemText(&m.menuHandle, text) }

// IsEnabled gets whether this submenu is enabled or not.
func (m *Submenu) IsEnabled() (bool, error) { return itemEnabled(&m.menuHandle) }

// SetEnabled enables or disables this submenu.
func (m *Submenu) SetEnabled(enabled bool) error { return setItemEnabled(&m.menuHandle, enabled) }

func withAppSubmenu(m *Submenu, f func(appMenuSystem, *muda.Submenu) error) error {
	return doMain(&m.menuHandle, func(i *menuInner) error {
		system, ok := i.system.(appMenuSystem)
		if !ok {
			return errors.ErrUnsupported
		}
		return f(system, i.native.(*muda.Submenu))
	})
}

// SetAsWindowsMenuForNSApp sets this submenu as the Window menu for the application on macOS. This will
// cause macOS to automatically add window-switching items and certain other items to the menu. Elsewhere
// it returns errors.ErrUnsupported.
func (m *Submenu) SetAsWindowsMenuForNSApp() error {
	return withAppSubmenu(m, appMenuSystem.setAsWindowsMenu)
}

// SetAsHelpMenuForNSApp sets this submenu as the Help menu for the application on macOS. This will cause
// macOS to automatically add a search box to the menu. Elsewhere it returns errors.ErrUnsupported.
func (m *Submenu) SetAsHelpMenuForNSApp() error {
	return withAppSubmenu(m, appMenuSystem.setAsHelpMenu)
}

// SetIcon changes this submenu icon or removes it.
func (m *Submenu) SetIcon(icon *image.Image) error { return setItemIcon(&m.menuHandle, icon, false) }

// SetIconTemplated replaces the icon and enables template drawing on macOS.
func (m *Submenu) SetIconTemplated(icon *image.Image) error {
	return setItemIcon(&m.menuHandle, icon, true)
}

// IconIsTemplate reports whether macOS template drawing was requested.
func (m *Submenu) IconIsTemplate() (bool, error) { return itemIconIsTemplate(&m.menuHandle) }

// SetNativeIcon changes this submenu icon to a native image or removes it. It does nothing on Windows and
// Linux.
func (m *Submenu) SetNativeIcon(icon *NativeIcon) error {
	return setItemNativeIcon(&m.menuHandle, icon)
}
