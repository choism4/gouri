// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/mod.rs.

package muda

import "errors"

// PlatformBackend constructs platform menus and menu items and exposes the
// two process/main-thread hooks used by muda's shared code.
type PlatformBackend interface {
	NewMenu() PlatformMenu
	NewMenuItem(action MenuItemAction) PlatformMenuItem
	NewSubmenu(action MenuItemAction) PlatformMenuItem
	// AppName returns the running app name (used on macOS for About/Hide/Quit).
	AppName() (string, bool)
	// DispatchOnMainThread runs fn on the platform main thread (used by snapshot).
	DispatchOnMainThread(fn func())
}

// PlatformMenuItem is the platform_impl::PlatformMenuItem interface consumed
// by MenuItem, CheckMenuItem, IconMenuItem, PredefinedMenuItem, and Submenu.
// Methods must run on the owning UI thread unless noted.
type PlatformMenuItem interface {
	Text() (string, bool)
	SetText(text string, accelerator *MenuAccelerator)
	SetStyledText(text string, parts []StyledTextPart, accelerator *MenuAccelerator)
	IsEnabled() (bool, bool)
	SetEnabled(enabled bool)
	SetAccelerator(text string, accelerator *MenuAccelerator) error
	IsChecked() (bool, bool)
	SetChecked(checked bool)
	SetIcon(icon *IconType)
	Attach(item MenuItemKind, op AddOp) error
	RemoveAt(position int, item MenuItemKind)
	Destroy(children []MenuItemKind)
	Close()
}

// IsMenuItem is implemented by MenuItem, Submenu, PredefinedMenuItem,
// CheckMenuItem, and IconMenuItem.
type IsMenuItem interface {
	// Kind returns a MenuItemKind referencing this item (retaining a new handle).
	Kind() MenuItemKind
	// ID returns the unique identifier associated with this menu item.
	ID() MenuId
	// IntoID releases this handle and returns its MenuId.
	IntoID() MenuId
}

// TextStyle specifies how one part of a menu item's label is rendered.
type TextStyle int

const (
	// TextStyleDefault is the platform's default menu label treatment.
	TextStyleDefault TextStyle = iota
	// TextStyleSecondary is a de-emphasized qualifying label part.
	TextStyleSecondary
)

// StyledTextPart is one (text, style) pair for SetStyledText.
type StyledTextPart struct {
	Text  string
	Style TextStyle
}

// IconType holds either a custom Icon or a NativeIconValue.
type IconType struct {
	Custom *Icon
	Native *NativeIconValue
}

// Clone returns a copy of t, retaining Custom Icon if set.
func (t *IconType) Clone() *IconType {
	if t == nil {
		return nil
	}
	out := &IconType{}
	if t.Custom != nil {
		ic := t.Custom.Clone()
		out.Custom = &ic
	}
	if t.Native != nil {
		nv := *t.Native
		out.Native = &nv
	}
	return out
}

// Close releases any retained Custom Icon on t.
func (t *IconType) Close() {
	if t == nil || t.Custom == nil {
		return
	}
	t.Custom.Close()
}

// MenuItemActionKind identifies the click action wired to a platform item.
type MenuItemActionKind int

const (
	MenuItemActionEmit MenuItemActionKind = iota
	MenuItemActionToggle
	MenuItemActionPredefined
)

// MenuItemAction corresponds to muda::MenuItemAction.
type MenuItemAction struct {
	Kind       MenuItemActionKind
	ID         MenuId
	CheckState WeakStateCell[CheckMenuItemState]
	Predef     WeakStateCell[PredefinedMenuItemState]
}

// MenuItemKind enumerates all menu item kinds.
type MenuItemKind interface {
	isMenuItemKind()
	ID() MenuId
	IntoID() MenuId
	Snapshot() MenuItemKindSnapshot
	Close()
}

// AsMenuItem returns (*MenuItem, true) if k is a MenuItem.
func AsMenuItem(k MenuItemKind) (*MenuItem, bool) {
	v, ok := k.(MenuItemKindNormal)
	if !ok {
		return nil, false
	}
	return v.Item, true
}

// AsMenuItemUnchecked returns *MenuItem or an error where upstream panics.
func AsMenuItemUnchecked(k MenuItemKind) (*MenuItem, error) {
	if i, ok := AsMenuItem(k); ok {
		return i, nil
	}
	return nil, errors.New("Not a MenuItem")
}

// AsSubmenu returns (*Submenu, true) if k is a Submenu.
func AsSubmenu(k MenuItemKind) (*Submenu, bool) {
	v, ok := k.(MenuItemKindSubmenu)
	if !ok {
		return nil, false
	}
	return v.Item, true
}

// AsSubmenuUnchecked returns *Submenu or an error where upstream panics.
func AsSubmenuUnchecked(k MenuItemKind) (*Submenu, error) {
	if i, ok := AsSubmenu(k); ok {
		return i, nil
	}
	return nil, errors.New("Not a Submenu")
}

// AsPredefinedMenuItem returns (*PredefinedMenuItem, true) if k is predefined.
func AsPredefinedMenuItem(k MenuItemKind) (*PredefinedMenuItem, bool) {
	v, ok := k.(MenuItemKindPredefined)
	if !ok {
		return nil, false
	}
	return v.Item, true
}

// AsPredefinedMenuItemUnchecked returns *PredefinedMenuItem or an error.
func AsPredefinedMenuItemUnchecked(k MenuItemKind) (*PredefinedMenuItem, error) {
	if i, ok := AsPredefinedMenuItem(k); ok {
		return i, nil
	}
	return nil, errors.New("Not a PredefinedMenuItem")
}

// AsCheckMenuItem returns (*CheckMenuItem, true) if k is a CheckMenuItem.
func AsCheckMenuItem(k MenuItemKind) (*CheckMenuItem, bool) {
	v, ok := k.(MenuItemKindCheck)
	if !ok {
		return nil, false
	}
	return v.Item, true
}

// AsCheckMenuItemUnchecked returns *CheckMenuItem or an error.
func AsCheckMenuItemUnchecked(k MenuItemKind) (*CheckMenuItem, error) {
	if i, ok := AsCheckMenuItem(k); ok {
		return i, nil
	}
	return nil, errors.New("Not a CheckMenuItem")
}

// AsIconMenuItem returns (*IconMenuItem, true) if k is an IconMenuItem.
func AsIconMenuItem(k MenuItemKind) (*IconMenuItem, bool) {
	v, ok := k.(MenuItemKindIcon)
	if !ok {
		return nil, false
	}
	return v.Item, true
}

// AsIconMenuItemUnchecked returns *IconMenuItem or an error.
func AsIconMenuItemUnchecked(k MenuItemKind) (*IconMenuItem, error) {
	if i, ok := AsIconMenuItem(k); ok {
		return i, nil
	}
	return nil, errors.New("Not an IconMenuItem")
}

func cloneMenuItemKind(k MenuItemKind) MenuItemKind {
	switch v := k.(type) {
	case MenuItemKindNormal:
		return MenuItemKindNormal{Item: v.Item.Clone()}
	case MenuItemKindSubmenu:
		return MenuItemKindSubmenu{Item: v.Item.Clone()}
	case MenuItemKindPredefined:
		return MenuItemKindPredefined{Item: v.Item.Clone()}
	case MenuItemKindCheck:
		return MenuItemKindCheck{Item: v.Item.Clone()}
	case MenuItemKindIcon:
		return MenuItemKindIcon{Item: v.Item.Clone()}
	default:
		return nil
	}
}

// MenuItemKindNormal is MenuItemKind::MenuItem.
type MenuItemKindNormal struct{ Item *MenuItem }

func (MenuItemKindNormal) isMenuItemKind()  {}
func (k MenuItemKindNormal) ID() MenuId     { return k.Item.ID() }
func (k MenuItemKindNormal) IntoID() MenuId { return k.Item.IntoID() }
func (k MenuItemKindNormal) Close()         { k.Item.Close() }
func (k MenuItemKindNormal) Snapshot() MenuItemKindSnapshot {
	return snapshotFromMenuItem(k.Item)
}

// MenuItemKindSubmenu is MenuItemKind::Submenu.
type MenuItemKindSubmenu struct{ Item *Submenu }

func (MenuItemKindSubmenu) isMenuItemKind()  {}
func (k MenuItemKindSubmenu) ID() MenuId     { return k.Item.ID() }
func (k MenuItemKindSubmenu) IntoID() MenuId { return k.Item.IntoID() }
func (k MenuItemKindSubmenu) Close()         { k.Item.Close() }
func (k MenuItemKindSubmenu) Snapshot() MenuItemKindSnapshot {
	return snapshotFromSubmenu(k.Item)
}

// MenuItemKindPredefined is MenuItemKind::Predefined.
type MenuItemKindPredefined struct{ Item *PredefinedMenuItem }

func (MenuItemKindPredefined) isMenuItemKind()  {}
func (k MenuItemKindPredefined) ID() MenuId     { return k.Item.ID() }
func (k MenuItemKindPredefined) IntoID() MenuId { return k.Item.IntoID() }
func (k MenuItemKindPredefined) Close()         { k.Item.Close() }
func (k MenuItemKindPredefined) Snapshot() MenuItemKindSnapshot {
	return snapshotFromPredefined(k.Item)
}

// MenuItemKindCheck is MenuItemKind::Check.
type MenuItemKindCheck struct{ Item *CheckMenuItem }

func (MenuItemKindCheck) isMenuItemKind()  {}
func (k MenuItemKindCheck) ID() MenuId     { return k.Item.ID() }
func (k MenuItemKindCheck) IntoID() MenuId { return k.Item.IntoID() }
func (k MenuItemKindCheck) Close()         { k.Item.Close() }
func (k MenuItemKindCheck) Snapshot() MenuItemKindSnapshot {
	return snapshotFromCheck(k.Item)
}

// MenuItemKindIcon is MenuItemKind::Icon.
type MenuItemKindIcon struct{ Item *IconMenuItem }

func (MenuItemKindIcon) isMenuItemKind()  {}
func (k MenuItemKindIcon) ID() MenuId     { return k.Item.ID() }
func (k MenuItemKindIcon) IntoID() MenuId { return k.Item.IntoID() }
func (k MenuItemKindIcon) Close()         { k.Item.Close() }
func (k MenuItemKindIcon) Snapshot() MenuItemKindSnapshot {
	return snapshotFromIcon(k.Item)
}
