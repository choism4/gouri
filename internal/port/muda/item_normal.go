// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/normal.rs.

package muda

import (
	"strings"
	"sync/atomic"
)

// MenuItemState holds the shared state of a MenuItem.
type MenuItemState struct {
	Text        string
	Enabled     bool
	Accelerator *MenuAccelerator
	StyledText  []StyledTextPart
}

// MenuItem is a text-only menu item inside a Menu or Submenu.
// Copies created via Clone() share one underlying PlatformMenuItem and state;
// platform Close runs once when the final handle closes.
type MenuItem struct {
	id       MenuId
	state    StateCell[MenuItemState]
	platform PlatformMenuItem
	ref      *sharedRef
	released atomic.Bool
}

// NewMenuItem creates a new MenuItem.
func NewMenuItem(backend PlatformBackend, text string, enabled bool, accelerator *Accelerator) *MenuItem {
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Physical: &cp}
	}
	return newMenuItemInner(backend, nil, text, enabled, acc)
}

// NewMenuItemWithID creates a new MenuItem with the specified id.
func NewMenuItemWithID(backend PlatformBackend, id MenuId, text string, enabled bool, accelerator *Accelerator) *MenuItem {
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Physical: &cp}
	}
	return newMenuItemInner(backend, &id, text, enabled, acc)
}

func newMenuItemInner(backend PlatformBackend, id *MenuId, text string, enabled bool, accelerator *MenuAccelerator) *MenuItem {
	resolvedID := NextId(id)
	state := NewStateCell(MenuItemState{
		Text:        text,
		Enabled:     enabled,
		Accelerator: accelerator,
	})
	action := MenuItemAction{Kind: MenuItemActionEmit, ID: resolvedID}
	return &MenuItem{
		id:       resolvedID,
		state:    state,
		platform: backend.NewMenuItem(action),
		ref:      newSharedRef(),
	}
}

// Clone returns a new handle sharing the same state and platform item.
// Calling Clone on a nil or already-closed handle returns nil.
func (m *MenuItem) Clone() *MenuItem {
	if m == nil || m.released.Load() || !m.ref.retain() {
		return nil
	}
	return &MenuItem{id: m.id, state: m.state.Clone(), platform: m.platform, ref: m.ref}
}

// Close releases this handle's reference; idempotent on the same handle.
func (m *MenuItem) Close() {
	if m == nil || m.released.Swap(true) {
		return
	}
	m.ref.release(m.platform.Close)
}

// Kind implements IsMenuItem.
func (m *MenuItem) Kind() MenuItemKind { return MenuItemKindNormal{Item: m.Clone()} }

// ID returns the unique identifier associated with this menu item.
func (m *MenuItem) ID() MenuId { return m.id }

// IntoID releases this handle and returns its MenuId.
func (m *MenuItem) IntoID() MenuId {
	id := m.id
	m.Close()
	return id
}

// Platform returns the underlying PlatformMenuItem.
func (m *MenuItem) Platform() PlatformMenuItem { return m.platform }

// Text returns the text for this menu item.
func (m *MenuItem) Text() string {
	if text, ok := m.platform.Text(); ok {
		return text
	}
	var out string
	m.state.Read(func(s *MenuItemState) { out = s.Text })
	return out
}

// SetText updates the text, writing shared state before calling the platform.
func (m *MenuItem) SetText(text string) {
	var acc *MenuAccelerator
	m.state.Mut(func(s *MenuItemState) {
		s.Text = text
		s.StyledText = nil
		acc = s.Accelerator.Clone()
	})
	m.platform.SetText(text, acc)
}

// SetStyledText sets the item's label as styled parts (copied).
func (m *MenuItem) SetStyledText(parts []StyledTextPart) {
	owned := append([]StyledTextPart(nil), parts...)
	var b strings.Builder
	for _, p := range owned {
		b.WriteString(p.Text)
	}
	joined := b.String()
	var acc *MenuAccelerator
	m.state.Mut(func(s *MenuItemState) {
		s.Text = joined
		s.StyledText = append([]StyledTextPart(nil), owned...)
		acc = s.Accelerator.Clone()
	})
	m.platform.SetStyledText(joined, owned, acc)
}

// IsEnabled returns whether this menu item is enabled.
func (m *MenuItem) IsEnabled() bool {
	if enabled, ok := m.platform.IsEnabled(); ok {
		return enabled
	}
	var out bool
	m.state.Read(func(s *MenuItemState) { out = s.Enabled })
	return out
}

// SetEnabled enables or disables this menu item.
func (m *MenuItem) SetEnabled(enabled bool) {
	m.state.Mut(func(s *MenuItemState) { s.Enabled = enabled })
	m.platform.SetEnabled(enabled)
}

// SetAccelerator sets a physical accelerator (overriding any KeyAccelerator).
func (m *MenuItem) SetAccelerator(accelerator *Accelerator) error {
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Physical: &cp}
	}
	return m.setAcceleratorInner(acc)
}

// SetKeyAccelerator sets a logical KeyAccelerator (overriding any Accelerator).
func (m *MenuItem) SetKeyAccelerator(accelerator *KeyAccelerator) error {
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Logical: &cp}
	}
	return m.setAcceleratorInner(acc)
}

func (m *MenuItem) setAcceleratorInner(acc *MenuAccelerator) error {
	var text string
	m.state.Mut(func(s *MenuItemState) {
		s.Accelerator = acc.Clone()
		text = s.Text
	})
	return m.platform.SetAccelerator(text, acc)
}
