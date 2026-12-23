// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/check.rs.

package muda

import (
	"strings"
	"sync/atomic"
)

// CheckMenuItemState holds the shared state of a CheckMenuItem.
type CheckMenuItemState struct {
	Text        string
	Enabled     bool
	Checked     bool
	Accelerator *MenuAccelerator
	StyledText  []StyledTextPart
}

// CheckMenuItem is a checkable menu item inside a Menu or Submenu.
type CheckMenuItem struct {
	id       MenuId
	state    StateCell[CheckMenuItemState]
	platform PlatformMenuItem
	dispatch func(func())
	ref      *sharedRef
	released atomic.Bool
}

// NewCheckMenuItem creates a new CheckMenuItem.
func NewCheckMenuItem(backend PlatformBackend, text string, enabled, checked bool, accelerator *Accelerator) *CheckMenuItem {
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Physical: &cp}
	}
	return newCheckMenuItemInner(backend, nil, text, enabled, checked, acc)
}

// NewCheckMenuItemWithID creates a new CheckMenuItem with the specified id.
func NewCheckMenuItemWithID(backend PlatformBackend, id MenuId, text string, enabled, checked bool, accelerator *Accelerator) *CheckMenuItem {
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Physical: &cp}
	}
	return newCheckMenuItemInner(backend, &id, text, enabled, checked, acc)
}

func newCheckMenuItemInner(backend PlatformBackend, id *MenuId, text string, enabled, checked bool, accelerator *MenuAccelerator) *CheckMenuItem {
	resolvedID := NextId(id)
	state := NewStateCell(CheckMenuItemState{
		Text:        text,
		Enabled:     enabled,
		Checked:     checked,
		Accelerator: accelerator,
	})
	action := MenuItemAction{
		Kind:       MenuItemActionToggle,
		ID:         resolvedID,
		CheckState: state.Downgrade(),
	}
	return &CheckMenuItem{
		id:       resolvedID,
		state:    state,
		platform: backend.NewMenuItem(action),
		dispatch: backend.DispatchOnMainThread,
		ref:      newSharedRef(),
	}
}

func (c *CheckMenuItem) Clone() *CheckMenuItem {
	if c == nil || c.released.Load() || !c.ref.retain() {
		return nil
	}
	return &CheckMenuItem{id: c.id, state: c.state.Clone(), platform: c.platform, dispatch: c.dispatch, ref: c.ref}
}

func (c *CheckMenuItem) Close() {
	if c == nil || c.released.Swap(true) {
		return
	}
	c.ref.release(c.platform.Close)
}

func (c *CheckMenuItem) Kind() MenuItemKind         { return MenuItemKindCheck{Item: c.Clone()} }
func (c *CheckMenuItem) ID() MenuId                 { return c.id }
func (c *CheckMenuItem) Platform() PlatformMenuItem { return c.platform }

func (c *CheckMenuItem) IntoID() MenuId {
	id := c.id
	c.Close()
	return id
}

func (c *CheckMenuItem) Text() string {
	if text, ok := c.platform.Text(); ok {
		return text
	}
	var out string
	c.state.Read(func(s *CheckMenuItemState) { out = s.Text })
	return out
}

func (c *CheckMenuItem) SetText(text string) {
	var acc *MenuAccelerator
	c.state.Mut(func(s *CheckMenuItemState) {
		s.Text = text
		s.StyledText = nil
		acc = s.Accelerator.Clone()
	})
	c.platform.SetText(text, acc)
}

func (c *CheckMenuItem) SetStyledText(parts []StyledTextPart) {
	owned := append([]StyledTextPart(nil), parts...)
	var b strings.Builder
	for _, p := range owned {
		b.WriteString(p.Text)
	}
	joined := b.String()
	var acc *MenuAccelerator
	c.state.Mut(func(s *CheckMenuItemState) {
		s.Text = joined
		s.StyledText = append([]StyledTextPart(nil), owned...)
		acc = s.Accelerator.Clone()
	})
	c.platform.SetStyledText(joined, owned, acc)
}

func (c *CheckMenuItem) IsEnabled() bool {
	if enabled, ok := c.platform.IsEnabled(); ok {
		return enabled
	}
	var out bool
	c.state.Read(func(s *CheckMenuItemState) { out = s.Enabled })
	return out
}

func (c *CheckMenuItem) SetEnabled(enabled bool) {
	c.state.Mut(func(s *CheckMenuItemState) { s.Enabled = enabled })
	c.platform.SetEnabled(enabled)
}

func (c *CheckMenuItem) SetAccelerator(accelerator *Accelerator) error {
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Physical: &cp}
	}
	return c.setAcceleratorInner(acc)
}

func (c *CheckMenuItem) SetKeyAccelerator(accelerator *KeyAccelerator) error {
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Logical: &cp}
	}
	return c.setAcceleratorInner(acc)
}

func (c *CheckMenuItem) setAcceleratorInner(acc *MenuAccelerator) error {
	var text string
	c.state.Mut(func(s *CheckMenuItemState) {
		s.Accelerator = acc.Clone()
		text = s.Text
	})
	return c.platform.SetAccelerator(text, acc)
}

func (c *CheckMenuItem) IsChecked() bool {
	if checked, ok := c.platform.IsChecked(); ok {
		return checked
	}
	var out bool
	c.state.Read(func(s *CheckMenuItemState) { out = s.Checked })
	return out
}

func (c *CheckMenuItem) SetChecked(checked bool) {
	c.state.Mut(func(s *CheckMenuItemState) { s.Checked = checked })
	c.platform.SetChecked(checked)
}
