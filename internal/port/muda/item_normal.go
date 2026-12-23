// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/normal.rs.

package muda

import "slices"

// MenuItemState is the state of a MenuItem. Its slices and pointers are not to be modified.
type MenuItemState struct {
	Text        string
	Enabled     bool
	Accelerator *MenuAccelerator
	StyledText  []StyledTextPart
}

// MenuItem is a menu item with only text. See the package comment for how handles are owned.
type MenuItem struct {
	ref *owner[item[MenuItemState]]
}

// NewMenuItem creates a menu item.
func NewMenuItem(backend PlatformBackend, text string, enabled bool, accelerator *Accelerator) *MenuItem {
	return newMenuItemInner(backend, nil, text, enabled, physicalAccelerator(accelerator))
}

// NewMenuItemWithID creates a menu item with the given id.
func NewMenuItemWithID(backend PlatformBackend, id MenuId, text string, enabled bool, accelerator *Accelerator) *MenuItem {
	return newMenuItemInner(backend, &id, text, enabled, physicalAccelerator(accelerator))
}

func newMenuItemInner(backend PlatformBackend, optionalID *MenuId, text string, enabled bool, accelerator *MenuAccelerator) *MenuItem {
	id := NextId(optionalID)
	platform := backend.NewMenuItem(MenuItemAction{Kind: MenuItemActionEmit, ID: id})
	state := NewStateCell(MenuItemState{
		Text:        text,
		Enabled:     enabled,
		Accelerator: accelerator,
	})
	return &MenuItem{ref: newItem(backend, id, state, platform, dropItem)}
}

func (m *MenuItem) sealed() {}

// handle is the owner behind m, or nil. All methods go through it, so none of them reaches the
// native item after Close.
func (m *MenuItem) handle() *owner[item[MenuItemState]] {
	if m == nil {
		return nil
	}
	return m.ref
}

// Clone returns another owner of the same item, or nil if this one is closed.
func (m *MenuItem) Clone() *MenuItem {
	ref := m.handle().clone()
	if ref == nil {
		return nil
	}
	return &MenuItem{ref: ref}
}

// Close gives up this owner. Further calls, also on plain copies, do nothing.
func (m *MenuItem) Close() { m.handle().close() }

// Kind implements IsMenuItem.
func (m *MenuItem) Kind() MenuItemKind { return MenuItemKindNormal{Item: m.Clone()} }

// ID returns the identifier of this item. It still does after Close.
func (m *MenuItem) ID() MenuId { return itemID(m.handle()) }

// IntoID closes this handle and returns the identifier.
func (m *MenuItem) IntoID() MenuId {
	id := m.ID()
	m.Close()
	return id
}

// Text returns the text of this item, as the native item has it if there is one.
func (m *MenuItem) Text() (out string) {
	m.handle().with(func(i *item[MenuItemState]) {
		text, ok := i.platform.Item().Text()
		if !ok {
			i.state.Read(func(s *MenuItemState) { text = s.Text })
		}
		out = text
	})
	return out
}

// SetText sets the text and drops styled text.
func (m *MenuItem) SetText(text string) error {
	return change(m.handle(), func(i *item[MenuItemState], p PlatformMenuItem) error {
		var acc *MenuAccelerator
		i.state.Mut(func(s *MenuItemState) {
			s.Text = text
			s.StyledText = nil
			acc = s.Accelerator.Clone()
		})
		p.SetText(text, acc)
		return nil
	})
}

// SetStyledText sets the text in parts, each with its own style. Only macOS renders the styles.
func (m *MenuItem) SetStyledText(parts []StyledTextPart) error {
	text, owned := styledText(parts)
	return change(m.handle(), func(i *item[MenuItemState], p PlatformMenuItem) error {
		var acc *MenuAccelerator
		i.state.Mut(func(s *MenuItemState) {
			s.Text = text
			s.StyledText = slices.Clone(owned)
			acc = s.Accelerator.Clone()
		})
		p.SetStyledText(text, owned, acc)
		return nil
	})
}

// IsEnabled reports whether this item is enabled, as the native item has it if there is one.
func (m *MenuItem) IsEnabled() (out bool) {
	m.handle().with(func(i *item[MenuItemState]) {
		enabled, ok := i.platform.Item().IsEnabled()
		if !ok {
			i.state.Read(func(s *MenuItemState) { enabled = s.Enabled })
		}
		out = enabled
	})
	return out
}

// SetEnabled enables or disables this item.
func (m *MenuItem) SetEnabled(enabled bool) error {
	return change(m.handle(), func(i *item[MenuItemState], p PlatformMenuItem) error {
		i.state.Mut(func(s *MenuItemState) { s.Enabled = enabled })
		p.SetEnabled(enabled)
		return nil
	})
}

// SetAccelerator sets or, with nil, removes the accelerator, whichever kind it had. If the platform
// refuses it, the item keeps it nevertheless.
func (m *MenuItem) SetAccelerator(accelerator *Accelerator) error {
	return m.setAcceleratorInner(physicalAccelerator(accelerator))
}

// SetKeyAccelerator is SetAccelerator for a logical key.
func (m *MenuItem) SetKeyAccelerator(accelerator *KeyAccelerator) error {
	return m.setAcceleratorInner(logicalAccelerator(accelerator))
}

func (m *MenuItem) setAcceleratorInner(accelerator *MenuAccelerator) error {
	return change(m.handle(), func(i *item[MenuItemState], p PlatformMenuItem) error {
		var text string
		i.state.Mut(func(s *MenuItemState) {
			s.Accelerator = accelerator.Clone()
			text = s.Text
		})
		return p.SetAccelerator(text, accelerator)
	})
}
