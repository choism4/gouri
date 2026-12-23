// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/icon.rs.

package muda

import "slices"

// IconMenuItemState is the state of an IconMenuItem. It owns its icon. Its slices and pointers are not
// to be modified.
type IconMenuItemState struct {
	Text        string
	Enabled     bool
	Icon        *IconType
	Accelerator *MenuAccelerator
	StyledText  []StyledTextPart
}

// IconMenuItem is a menu item with an icon. See the package comment for how handles are owned.
type IconMenuItem struct {
	ref *owner[item[IconMenuItemState]]
}

// NewIconMenuItem creates an icon menu item.
func NewIconMenuItem(backend PlatformBackend, text string, enabled bool, icon *Icon, accelerator *Accelerator) *IconMenuItem {
	return newIconMenuItemInner(backend, nil, text, enabled, customIcon(icon), physicalAccelerator(accelerator))
}

// NewIconMenuItemWithID creates an icon menu item with the given id.
func NewIconMenuItemWithID(backend PlatformBackend, id MenuId, text string, enabled bool, icon *Icon, accelerator *Accelerator) *IconMenuItem {
	return newIconMenuItemInner(backend, &id, text, enabled, customIcon(icon), physicalAccelerator(accelerator))
}

// NewIconMenuItemWithNativeIcon creates an icon menu item with a native icon.
func NewIconMenuItemWithNativeIcon(backend PlatformBackend, text string, enabled bool, icon *NativeIconValue, accelerator *Accelerator) *IconMenuItem {
	return newIconMenuItemInner(backend, nil, text, enabled, nativeIcon(icon), physicalAccelerator(accelerator))
}

// NewIconMenuItemWithIDAndNativeIcon creates an icon menu item with the given id and a native icon.
func NewIconMenuItemWithIDAndNativeIcon(backend PlatformBackend, id MenuId, text string, enabled bool, icon *NativeIconValue, accelerator *Accelerator) *IconMenuItem {
	return newIconMenuItemInner(backend, &id, text, enabled, nativeIcon(icon), physicalAccelerator(accelerator))
}

// newIconMenuItemInner takes ownership of icon.
func newIconMenuItemInner(backend PlatformBackend, optionalID *MenuId, text string, enabled bool, icon *IconType, accelerator *MenuAccelerator) *IconMenuItem {
	id := NextId(optionalID)
	platform := backend.NewMenuItem(MenuItemAction{Kind: MenuItemActionEmit, ID: id})
	state := newStateCell(IconMenuItemState{
		Text:        text,
		Enabled:     enabled,
		Icon:        icon,
		Accelerator: accelerator,
	}, func(s *IconMenuItemState) { s.Icon.Close() })
	return &IconMenuItem{ref: newItem(backend, id, state, platform, dropItem)}
}

func (m *IconMenuItem) sealed() {}

// handle is the owner behind m, or nil. All methods go through it, so none of them reaches the
// native item after Close.
func (m *IconMenuItem) handle() *owner[item[IconMenuItemState]] {
	if m == nil {
		return nil
	}
	return m.ref
}

// Clone returns another owner of the same item, or nil if this one is closed.
func (m *IconMenuItem) Clone() *IconMenuItem {
	ref := m.handle().clone()
	if ref == nil {
		return nil
	}
	return &IconMenuItem{ref: ref}
}

// Close gives up this owner. Further calls, also on plain copies, do nothing.
func (m *IconMenuItem) Close() { m.handle().close() }

// Kind implements IsMenuItem.
func (m *IconMenuItem) Kind() MenuItemKind { return MenuItemKindIcon{Item: m.Clone()} }

// ID returns the identifier of this item. It still does after Close.
func (m *IconMenuItem) ID() MenuId { return itemID(m.handle()) }

// IntoID closes this handle and returns the identifier.
func (m *IconMenuItem) IntoID() MenuId {
	id := m.ID()
	m.Close()
	return id
}

// Text returns the text of this item, as the native item has it if there is one.
func (m *IconMenuItem) Text() (out string) {
	m.handle().with(func(i *item[IconMenuItemState]) {
		text, ok := i.platform.Item().Text()
		if !ok {
			i.state.Read(func(s *IconMenuItemState) { text = s.Text })
		}
		out = text
	})
	return out
}

// SetText sets the text and drops styled text.
func (m *IconMenuItem) SetText(text string) {
	m.handle().with(func(i *item[IconMenuItemState]) {
		var acc *MenuAccelerator
		i.state.Mut(func(s *IconMenuItemState) {
			s.Text = text
			s.StyledText = nil
			acc = s.Accelerator.Clone()
		})
		i.platform.Item().SetText(text, acc)
	})
}

// SetStyledText sets the text in parts, each with its own style. Only macOS renders the styles.
func (m *IconMenuItem) SetStyledText(parts []StyledTextPart) {
	text, owned := styledText(parts)
	m.handle().with(func(i *item[IconMenuItemState]) {
		var acc *MenuAccelerator
		i.state.Mut(func(s *IconMenuItemState) {
			s.Text = text
			s.StyledText = slices.Clone(owned)
			acc = s.Accelerator.Clone()
		})
		i.platform.Item().SetStyledText(text, owned, acc)
	})
}

// IsEnabled reports whether this item is enabled, as the native item has it if there is one.
func (m *IconMenuItem) IsEnabled() (out bool) {
	m.handle().with(func(i *item[IconMenuItemState]) {
		enabled, ok := i.platform.Item().IsEnabled()
		if !ok {
			i.state.Read(func(s *IconMenuItemState) { enabled = s.Enabled })
		}
		out = enabled
	})
	return out
}

// SetEnabled enables or disables this item.
func (m *IconMenuItem) SetEnabled(enabled bool) {
	m.handle().with(func(i *item[IconMenuItemState]) {
		i.state.Mut(func(s *IconMenuItemState) { s.Enabled = enabled })
		i.platform.Item().SetEnabled(enabled)
	})
}

// SetAccelerator sets or, with nil, removes the accelerator, whichever kind it had. If the platform
// refuses it, the item keeps it nevertheless.
func (m *IconMenuItem) SetAccelerator(accelerator *Accelerator) error {
	return m.setAcceleratorInner(physicalAccelerator(accelerator))
}

// SetKeyAccelerator is SetAccelerator for a logical key.
func (m *IconMenuItem) SetKeyAccelerator(accelerator *KeyAccelerator) error {
	return m.setAcceleratorInner(logicalAccelerator(accelerator))
}

func (m *IconMenuItem) setAcceleratorInner(accelerator *MenuAccelerator) error {
	err := ErrClosed
	m.handle().with(func(i *item[IconMenuItemState]) {
		var text string
		i.state.Mut(func(s *IconMenuItemState) {
			s.Accelerator = accelerator.Clone()
			text = s.Text
		})
		err = i.platform.Item().SetAccelerator(text, accelerator)
	})
	return err
}

// SetIcon sets or, with nil, removes the icon, also a native one. The caller keeps its owner of icon.
// If the platform cannot use it, the item keeps it nevertheless, as with an accelerator.
func (m *IconMenuItem) SetIcon(icon *Icon) error { return m.setIconInner(customIcon(icon)) }

// SetNativeIcon sets or, with nil, removes the icon, also a custom one.
func (m *IconMenuItem) SetNativeIcon(icon *NativeIconValue) error {
	return m.setIconInner(nativeIcon(icon))
}

// setIconInner takes ownership of icon.
func (m *IconMenuItem) setIconInner(icon *IconType) error {
	err := ErrClosed
	if !m.handle().with(func(i *item[IconMenuItemState]) {
		err = i.setIcon(icon, func(s *IconMenuItemState) **IconType { return &s.Icon })
	}) {
		icon.Close()
	}
	return err
}

// setIcon is the common part of set_icon of an IconMenuItem and a Submenu. It takes ownership of icon.
// slot is where the state has its icon. If the platform refuses the new one, the old one stays: the item
// can still be added to other menus. Nothing else sets the icon meanwhile, because the item is borrowed.
func (i *item[S]) setIcon(icon *IconType, slot func(*S) **IconType) error {
	release := i.borrow.borrowMut(nil)
	if release == nil {
		icon.Close()
		return ErrBusy
	}
	defer release()
	var old, current *IconType
	i.state.Mut(func(s *S) {
		old, *slot(s) = *slot(s), icon
		current = icon.Clone()
	})
	defer current.Close()
	err := i.platform.Item().SetIcon(current)
	if err != nil {
		i.state.Mut(func(s *S) { *slot(s) = old })
		old = icon
	}
	old.Close()
	return err
}
