// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/macos/mod.rs, the functions about context menus, and the
// methods that only exist on macOS: of ContextMenu in src/context_menu.rs, src/items/menu.rs and
// src/items/submenu.rs. They are functions here, because package muda does not know this one.

package macos

import (
	"errors"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
)

// errNotFromHere is for a menu that another backend made.
var errNotFromHere = errors.New("the menu does not belong to the macOS backend")

// withNative calls fn with the native side of a menu, inside with: its WithPlatform or WithPlatformMut.
func withNative[T muda.PlatformContainer](with func(func(muda.PlatformContainer)) error, fn func(T)) error {
	err := errNotFromHere
	if refused := with(func(p muda.PlatformContainer) {
		if p, ok := p.(T); ok {
			err = nil
			fn(p)
		}
	}); refused != nil {
		return refused
	}
	return err
}

// withNSMenu calls fn with the NSMenu that is reserved for context menus, inside with.
func withNSMenu(with func(func(muda.PlatformContainer)) error, fn func(b *Backend, nsMenu id)) error {
	err := errNotFromHere
	if refused := with(func(p muda.PlatformContainer) {
		switch p := p.(type) {
		case *PlatformMenu:
			err = nil
			fn(p.b, p.nsMenu.menu)
		case *PlatformMenuItem:
			err = nil
			fn(p.b, p.nsMenu.menu)
		}
	}); refused != nil {
		return refused
	}
	return err
}

// InitForNSApp is Menu::init_for_nsapp: menu becomes the menu bar.
func InitForNSApp(menu *muda.Menu) error {
	return withNative(menu.WithPlatformMut, (*PlatformMenu).initForNSApp)
}

// RemoveForNSApp is Menu::remove_for_nsapp. It removes the menu bar, also if that is another menu.
func RemoveForNSApp(menu *muda.Menu) error {
	return withNative(menu.WithPlatformMut, (*PlatformMenu).removeForNSApp)
}

// SetAsWindowsMenuForNSApp is Submenu::set_as_windows_menu_for_nsapp. It does nothing unless submenu is
// in the menu bar.
func SetAsWindowsMenuForNSApp(submenu *muda.Submenu) error {
	return withNative(submenu.WithPlatformMut, (*PlatformMenuItem).setAsWindowsMenuForNSApp)
}

// SetAsHelpMenuForNSApp is Submenu::set_as_help_menu_for_nsapp. It does nothing unless submenu is in the
// menu bar.
func SetAsHelpMenuForNSApp(submenu *muda.Submenu) error {
	return withNative(submenu.WithPlatformMut, (*PlatformMenuItem).setAsHelpMenuForNSApp)
}

// NSMenu is ContextMenu::ns_menu. The error is muda.ErrClosed if menu is closed, and muda.ErrBusy where
// upstream panics: menu is open as a context menu or being changed. The pointer is valid as long as menu;
// retain it to keep it longer.
func NSMenu(menu muda.ContextMenu) (nsMenu uintptr, err error) {
	err = withNSMenu(menu.WithPlatform, func(_ *Backend, m id) { nsMenu = uintptr(m) })
	return nsMenu, err
}

// ShowContextMenuForNSView is ContextMenu::show_context_menu_for_nsview. It returns when the menu is gone,
// and true if an item was selected. position is relative to the top left corner of the window; nil is the
// mouse pointer. view has to be a valid NSView. An error is where upstream panics: view is in no window.
//
// The menu stays alive until then, also if it is closed meanwhile. It is borrowed mutably for all that
// time: opening it again, or adding or removing an item, is muda.ErrBusy, where upstream panics. That
// holds for the handler of a click too, which AppKit calls before this returns; see muda.Menu.WithPlatform.
func ShowContextMenuForNSView(menu muda.ContextMenu, view uintptr, position dpi.Position) (selected bool, err error) {
	with := (*muda.Submenu)(nil).WithPlatformMut
	if m, ok := menu.AsMenu(); ok {
		with = m.WithPlatformMut
	} else if s, ok := menu.AsSubmenu(); ok {
		with = s.WithPlatformMut
	}
	if refused := withNSMenu(with, func(b *Backend, nsMenu id) {
		b.kit.pool(func() { selected, err = b.showContextMenu(nsMenu, id(view), position) })
	}); refused != nil {
		return false, refused
	}
	return selected, err
}

const screenEdgeMargin = 4.0

func (b *Backend) showContextMenu(nsMenu, view id, position dpi.Position) (bool, error) {
	kit := b.kit
	window := kit.send(view, "window")
	if window == 0 {
		return false, errors.New("view must be installed in a window")
	}
	kit.retain(window)
	defer kit.release(window)

	// Upstream reads it without a position too.
	scaleFactor := kit.sendFloat(window, "backingScaleFactor")
	var location nsPoint
	var inView id
	if position != nil {
		pos, err := position.ToLogicalF64(scaleFactor)
		if err != nil {
			return false, err
		}
		viewRect := kit.sendRect(view, "frame")
		location = nsPoint{pos.X, viewRect.size.height - pos.Y}
		inView = view

		anchor := kit.sendPoint(window, "convertPointToScreen:", kit.sendPoint(view, "convertPoint:toView:", location, id(0)))
		anchor = b.fitMenuOnScreen(nsMenu, window, anchor)
		location = kit.sendPoint(view, "convertPoint:fromView:", kit.sendPoint(window, "convertPointFromScreen:", anchor), id(0))
	} else {
		location = b.fitMenuOnScreen(nsMenu, window, kit.sendPoint(kit.class("NSEvent"), "mouseLocation"))
	}
	return kit.sendBool(nsMenu, "popUpMenuPositioningItem:atLocation:inView:", id(0), location, inView), nil
}

func (b *Backend) fitMenuOnScreen(nsMenu, window id, anchor nsPoint) nsPoint {
	screen := b.kit.send(window, "screen")
	if screen == 0 {
		return anchor
	}
	menuSize := b.kit.sendSize(nsMenu, "size")
	return fitAnchor(anchor, menuSize, b.kit.sendRect(screen, "visibleFrame"))
}

// fitAnchor moves the top left corner of a menu, so that the menu is inside visible.
func fitAnchor(anchor nsPoint, menuSize nsSize, visible nsRect) nsPoint {
	if overflowBelow := visible.origin.y - (anchor.y - menuSize.height); overflowBelow > 0 {
		anchor.y += overflowBelow + screenEdgeMargin
	}
	anchor.y = min(anchor.y, visible.origin.y+visible.size.height)
	if anchor.x+menuSize.width > visible.origin.x+visible.size.width {
		anchor.x -= menuSize.width
	}
	return anchor
}
