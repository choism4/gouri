// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/mod.rs.

package muda

import (
	"errors"
	"strings"
)

// IsMenuItem is implemented by MenuItem, Submenu, PredefinedMenuItem, CheckMenuItem and
// IconMenuItem, and by nothing outside of this package.
type IsMenuItem interface {
	sealed()
	// Kind returns another owner of the item, to be closed.
	Kind() MenuItemKind
	// ID returns the identifier. It still does on a closed handle.
	ID() MenuId
	// IntoID closes this handle and returns the identifier.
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

// customIcon and nativeIcon make the icon of an item. A closed Icon is no icon.
func customIcon(icon *Icon) *IconType {
	if icon = cloneIcon(icon); icon == nil {
		return nil
	}
	return &IconType{Custom: icon}
}

func nativeIcon(icon *NativeIconValue) *IconType {
	if icon == nil {
		return nil
	}
	cp := *icon
	return &IconType{Native: &cp}
}

// Clone returns a copy of t, which owns the icon too.
func (t *IconType) Clone() *IconType {
	if t == nil {
		return nil
	}
	if t.Custom != nil {
		return customIcon(t.Custom)
	}
	return nativeIcon(t.Native)
}

// Close gives up the custom icon.
func (t *IconType) Close() {
	if t != nil && t.Custom != nil {
		t.Custom.Close()
	}
}

// styledText copies parts and joins their text. The result is never nil: an empty styled text is
// not the same as none.
func styledText(parts []StyledTextPart) (string, []StyledTextPart) {
	owned := append([]StyledTextPart{}, parts...)
	var text strings.Builder
	for _, part := range owned {
		text.WriteString(part.Text)
	}
	return text.String(), owned
}

// MenuItemActionKind identifies the click action wired to a platform item.
type MenuItemActionKind int

const (
	// MenuItemActionEmit sends a MenuEvent with ID.
	MenuItemActionEmit MenuItemActionKind = iota
	// MenuItemActionToggle flips the checkmark in CheckState and sends a MenuEvent with ID.
	MenuItemActionToggle
	// MenuItemActionPredefined does what the kind in Predef says, and sends nothing.
	MenuItemActionPredefined
)

// MenuItemAction is what a native item does when clicked. The state is weak, because the native item
// that keeps the action belongs to the same item as the state.
type MenuItemAction struct {
	Kind       MenuItemActionKind
	ID         MenuId
	CheckState WeakStateCell[CheckMenuItemState]
	Predef     WeakStateCell[PredefinedMenuItemState]
}

// MenuItemKind is one owner of an item of any type. Like the types themselves, a plain Go copy is the
// same owner and Clone makes another. The item inside is nil if it was made from a closed handle;
// that is safe to use and does nothing.
type MenuItemKind interface {
	ID() MenuId
	// IntoID closes this owner and returns the identifier.
	IntoID() MenuId
	Clone() MenuItemKind
	Close()
	// Snapshot returns a view of the item for other goroutines, to be closed.
	Snapshot() MenuItemKindSnapshot

	// The rest is for platform backends; see platform_impl.go.

	Platform() PlatformItemRef
	PlatformAttachArgs() PlatformAttachArgs
	ClickAction() MenuItemAction
	Items() []MenuItemKind

	closed() bool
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

// MenuItemKindNormal is MenuItemKind::MenuItem.
type MenuItemKindNormal struct{ Item *MenuItem }

func (k MenuItemKindNormal) ID() MenuId                     { return k.Item.ID() }
func (k MenuItemKindNormal) IntoID() MenuId                 { return k.Item.IntoID() }
func (k MenuItemKindNormal) Clone() MenuItemKind            { return k.Item.Kind() }
func (k MenuItemKindNormal) Close()                         { k.Item.Close() }
func (k MenuItemKindNormal) Snapshot() MenuItemKindSnapshot { return snapshotFromNormal(k.Item) }
func (k MenuItemKindNormal) closed() bool                   { return k.Item.handle().closed() }

// MenuItemKindSubmenu is MenuItemKind::Submenu.
type MenuItemKindSubmenu struct{ Item *Submenu }

func (k MenuItemKindSubmenu) ID() MenuId                     { return k.Item.ID() }
func (k MenuItemKindSubmenu) IntoID() MenuId                 { return k.Item.IntoID() }
func (k MenuItemKindSubmenu) Clone() MenuItemKind            { return k.Item.Kind() }
func (k MenuItemKindSubmenu) Close()                         { k.Item.Close() }
func (k MenuItemKindSubmenu) Snapshot() MenuItemKindSnapshot { return snapshotFromSubmenu(k.Item) }
func (k MenuItemKindSubmenu) closed() bool                   { return k.Item.handle().closed() }

// MenuItemKindPredefined is MenuItemKind::Predefined.
type MenuItemKindPredefined struct{ Item *PredefinedMenuItem }

func (k MenuItemKindPredefined) ID() MenuId          { return k.Item.ID() }
func (k MenuItemKindPredefined) IntoID() MenuId      { return k.Item.IntoID() }
func (k MenuItemKindPredefined) Clone() MenuItemKind { return k.Item.Kind() }
func (k MenuItemKindPredefined) Close()              { k.Item.Close() }
func (k MenuItemKindPredefined) Snapshot() MenuItemKindSnapshot {
	return snapshotFromPredefined(k.Item)
}
func (k MenuItemKindPredefined) closed() bool { return k.Item.handle().closed() }

// MenuItemKindCheck is MenuItemKind::Check.
type MenuItemKindCheck struct{ Item *CheckMenuItem }

func (k MenuItemKindCheck) ID() MenuId                     { return k.Item.ID() }
func (k MenuItemKindCheck) IntoID() MenuId                 { return k.Item.IntoID() }
func (k MenuItemKindCheck) Clone() MenuItemKind            { return k.Item.Kind() }
func (k MenuItemKindCheck) Close()                         { k.Item.Close() }
func (k MenuItemKindCheck) Snapshot() MenuItemKindSnapshot { return snapshotFromCheck(k.Item) }
func (k MenuItemKindCheck) closed() bool                   { return k.Item.handle().closed() }

// MenuItemKindIcon is MenuItemKind::Icon.
type MenuItemKindIcon struct{ Item *IconMenuItem }

func (k MenuItemKindIcon) ID() MenuId                     { return k.Item.ID() }
func (k MenuItemKindIcon) IntoID() MenuId                 { return k.Item.IntoID() }
func (k MenuItemKindIcon) Clone() MenuItemKind            { return k.Item.Kind() }
func (k MenuItemKindIcon) Close()                         { k.Item.Close() }
func (k MenuItemKindIcon) Snapshot() MenuItemKindSnapshot { return snapshotFromIcon(k.Item) }
func (k MenuItemKindIcon) closed() bool                   { return k.Item.handle().closed() }
