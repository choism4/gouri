// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/check.rs.

package muda

import "slices"

// CheckMenuItemState is the state of a CheckMenuItem. Its slices and pointers are not to be modified.
type CheckMenuItemState struct {
	Text        string
	Enabled     bool
	Checked     bool
	Accelerator *MenuAccelerator
	StyledText  []StyledTextPart
}

// CheckMenuItem is a menu item with a checkmark. See the package comment for how handles are owned.
type CheckMenuItem struct {
	ref *owner[item[CheckMenuItemState]]
}

// NewCheckMenuItem creates a check menu item.
func NewCheckMenuItem(backend PlatformBackend, text string, enabled, checked bool, accelerator *Accelerator) *CheckMenuItem {
	return newCheckMenuItemInner(backend, nil, text, enabled, checked, physicalAccelerator(accelerator))
}

// NewCheckMenuItemWithID creates a check menu item with the given id.
func NewCheckMenuItemWithID(backend PlatformBackend, id MenuId, text string, enabled, checked bool, accelerator *Accelerator) *CheckMenuItem {
	return newCheckMenuItemInner(backend, &id, text, enabled, checked, physicalAccelerator(accelerator))
}

func newCheckMenuItemInner(backend PlatformBackend, optionalID *MenuId, text string, enabled, checked bool, accelerator *MenuAccelerator) *CheckMenuItem {
	id := NextId(optionalID)
	state := NewStateCell(CheckMenuItemState{
		Text:        text,
		Enabled:     enabled,
		Checked:     checked,
		Accelerator: accelerator,
	})
	platform := backend.NewMenuItem(MenuItemAction{Kind: MenuItemActionToggle, ID: id, CheckState: state.Downgrade()})
	return &CheckMenuItem{ref: newItem(backend, id, state, platform, dropItem)}
}

func (c *CheckMenuItem) sealed() {}

// handle is the owner behind c, or nil. All methods go through it, so none of them reaches the
// native item after Close.
func (c *CheckMenuItem) handle() *owner[item[CheckMenuItemState]] {
	if c == nil {
		return nil
	}
	return c.ref
}

// Clone returns another owner of the same item, or nil if this one is closed.
func (c *CheckMenuItem) Clone() *CheckMenuItem {
	ref := c.handle().clone()
	if ref == nil {
		return nil
	}
	return &CheckMenuItem{ref: ref}
}

// Close gives up this owner. Further calls, also on plain copies, do nothing.
func (c *CheckMenuItem) Close() { c.handle().close() }

// Kind implements IsMenuItem.
func (c *CheckMenuItem) Kind() MenuItemKind { return MenuItemKindCheck{Item: c.Clone()} }

// ID returns the identifier of this item. It still does after Close.
func (c *CheckMenuItem) ID() MenuId { return itemID(c.handle()) }

// IntoID closes this handle and returns the identifier.
func (c *CheckMenuItem) IntoID() MenuId {
	id := c.ID()
	c.Close()
	return id
}

// Text returns the text of this item, as the native item has it if there is one.
func (c *CheckMenuItem) Text() (out string) {
	c.handle().with(func(i *item[CheckMenuItemState]) {
		text, ok := i.platform.Item().Text()
		if !ok {
			i.state.Read(func(s *CheckMenuItemState) { text = s.Text })
		}
		out = text
	})
	return out
}

// SetText sets the text and drops styled text.
func (c *CheckMenuItem) SetText(text string) error {
	return change(c.handle(), func(i *item[CheckMenuItemState], p PlatformMenuItem) error {
		var acc *MenuAccelerator
		i.state.Mut(func(s *CheckMenuItemState) {
			s.Text = text
			s.StyledText = nil
			acc = s.Accelerator.Clone()
		})
		p.SetText(text, acc)
		return nil
	})
}

// SetStyledText sets the text in parts, each with its own style. Only macOS renders the styles.
func (c *CheckMenuItem) SetStyledText(parts []StyledTextPart) error {
	text, owned := styledText(parts)
	return change(c.handle(), func(i *item[CheckMenuItemState], p PlatformMenuItem) error {
		var acc *MenuAccelerator
		i.state.Mut(func(s *CheckMenuItemState) {
			s.Text = text
			s.StyledText = slices.Clone(owned)
			acc = s.Accelerator.Clone()
		})
		p.SetStyledText(text, owned, acc)
		return nil
	})
}

// IsEnabled reports whether this item is enabled, as the native item has it if there is one.
func (c *CheckMenuItem) IsEnabled() (out bool) {
	c.handle().with(func(i *item[CheckMenuItemState]) {
		enabled, ok := i.platform.Item().IsEnabled()
		if !ok {
			i.state.Read(func(s *CheckMenuItemState) { enabled = s.Enabled })
		}
		out = enabled
	})
	return out
}

// SetEnabled enables or disables this item.
func (c *CheckMenuItem) SetEnabled(enabled bool) error {
	return change(c.handle(), func(i *item[CheckMenuItemState], p PlatformMenuItem) error {
		i.state.Mut(func(s *CheckMenuItemState) { s.Enabled = enabled })
		p.SetEnabled(enabled)
		return nil
	})
}

// SetAccelerator sets or, with nil, removes the accelerator, whichever kind it had. If the platform
// refuses it, the item keeps it nevertheless.
func (c *CheckMenuItem) SetAccelerator(accelerator *Accelerator) error {
	return c.setAcceleratorInner(physicalAccelerator(accelerator))
}

// SetKeyAccelerator is SetAccelerator for a logical key.
func (c *CheckMenuItem) SetKeyAccelerator(accelerator *KeyAccelerator) error {
	return c.setAcceleratorInner(logicalAccelerator(accelerator))
}

func (c *CheckMenuItem) setAcceleratorInner(accelerator *MenuAccelerator) error {
	return change(c.handle(), func(i *item[CheckMenuItemState], p PlatformMenuItem) error {
		var text string
		i.state.Mut(func(s *CheckMenuItemState) {
			s.Accelerator = accelerator.Clone()
			text = s.Text
		})
		return p.SetAccelerator(text, accelerator)
	})
}

// IsChecked reports whether this item is checked, as the native item has it if there is one.
func (c *CheckMenuItem) IsChecked() (out bool) {
	c.handle().with(func(i *item[CheckMenuItemState]) {
		checked, ok := i.platform.Item().IsChecked()
		if !ok {
			i.state.Read(func(s *CheckMenuItemState) { checked = s.Checked })
		}
		out = checked
	})
	return out
}

// SetChecked checks or unchecks this item.
func (c *CheckMenuItem) SetChecked(checked bool) error {
	return change(c.handle(), func(i *item[CheckMenuItemState], p PlatformMenuItem) error {
		i.state.Mut(func(s *CheckMenuItemState) { s.Checked = checked })
		p.SetChecked(checked)
		return nil
	})
}
