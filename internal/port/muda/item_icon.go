// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/icon.rs.

package muda

import (
	"strings"
	"sync/atomic"
)

// IconMenuItemState holds the shared state of an IconMenuItem.
type IconMenuItemState struct {
	Text        string
	Enabled     bool
	Icon        *IconType
	Accelerator *MenuAccelerator
	StyledText  []StyledTextPart
}

// IconMenuItem is a menu item with an icon and text inside a Menu or Submenu.
type IconMenuItem struct {
	id       MenuId
	state    StateCell[IconMenuItemState]
	platform PlatformMenuItem
	ref      *sharedRef
	released atomic.Bool
}

func NewIconMenuItem(backend PlatformBackend, text string, enabled bool, icon *Icon, accelerator *Accelerator) *IconMenuItem {
	var it *IconType
	if icon != nil {
		cp := icon.Clone()
		it = &IconType{Custom: &cp}
	}
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Physical: &cp}
	}
	return newIconMenuItemInner(backend, nil, text, enabled, it, acc)
}

func NewIconMenuItemWithID(backend PlatformBackend, id MenuId, text string, enabled bool, icon *Icon, accelerator *Accelerator) *IconMenuItem {
	var it *IconType
	if icon != nil {
		cp := icon.Clone()
		it = &IconType{Custom: &cp}
	}
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Physical: &cp}
	}
	return newIconMenuItemInner(backend, &id, text, enabled, it, acc)
}

func NewIconMenuItemWithNativeIcon(backend PlatformBackend, text string, enabled bool, nativeIcon *NativeIconValue, accelerator *Accelerator) *IconMenuItem {
	var it *IconType
	if nativeIcon != nil {
		cp := *nativeIcon
		it = &IconType{Native: &cp}
	}
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Physical: &cp}
	}
	return newIconMenuItemInner(backend, nil, text, enabled, it, acc)
}

func NewIconMenuItemWithIDAndNativeIcon(backend PlatformBackend, id MenuId, text string, enabled bool, nativeIcon *NativeIconValue, accelerator *Accelerator) *IconMenuItem {
	var it *IconType
	if nativeIcon != nil {
		cp := *nativeIcon
		it = &IconType{Native: &cp}
	}
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Physical: &cp}
	}
	return newIconMenuItemInner(backend, &id, text, enabled, it, acc)
}

func newIconMenuItemInner(backend PlatformBackend, id *MenuId, text string, enabled bool, icon *IconType, accelerator *MenuAccelerator) *IconMenuItem {
	resolvedID := NextId(id)
	state := NewStateCell(IconMenuItemState{
		Text:        text,
		Enabled:     enabled,
		Icon:        icon,
		Accelerator: accelerator,
	})
	action := MenuItemAction{Kind: MenuItemActionEmit, ID: resolvedID}
	return &IconMenuItem{
		id:       resolvedID,
		state:    state,
		platform: backend.NewMenuItem(action),
		ref:      newSharedRef(),
	}
}

func (m *IconMenuItem) Clone() *IconMenuItem {
	if m == nil || m.released.Load() || !m.ref.retain() {
		return nil
	}
	return &IconMenuItem{id: m.id, state: m.state.Clone(), platform: m.platform, ref: m.ref}
}

func (m *IconMenuItem) Close() {
	if m == nil || m.released.Swap(true) {
		return
	}
	m.ref.release(func() {
		var icon *IconType
		m.state.Mut(func(s *IconMenuItemState) {
			icon = s.Icon
			s.Icon = nil
		})
		icon.Close()
		m.platform.Close()
	})
}

func (m *IconMenuItem) Kind() MenuItemKind         { return MenuItemKindIcon{Item: m.Clone()} }
func (m *IconMenuItem) ID() MenuId                 { return m.id }
func (m *IconMenuItem) Platform() PlatformMenuItem { return m.platform }

func (m *IconMenuItem) IntoID() MenuId {
	id := m.id
	m.Close()
	return id
}

func (m *IconMenuItem) Text() string {
	if text, ok := m.platform.Text(); ok {
		return text
	}
	var out string
	m.state.Read(func(s *IconMenuItemState) { out = s.Text })
	return out
}

func (m *IconMenuItem) SetText(text string) {
	var acc *MenuAccelerator
	m.state.Mut(func(s *IconMenuItemState) {
		s.Text = text
		s.StyledText = nil
		acc = s.Accelerator.Clone()
	})
	m.platform.SetText(text, acc)
}

func (m *IconMenuItem) SetStyledText(parts []StyledTextPart) {
	owned := append([]StyledTextPart(nil), parts...)
	var b strings.Builder
	for _, p := range owned {
		b.WriteString(p.Text)
	}
	joined := b.String()
	var acc *MenuAccelerator
	m.state.Mut(func(s *IconMenuItemState) {
		s.Text = joined
		s.StyledText = append([]StyledTextPart(nil), owned...)
		acc = s.Accelerator.Clone()
	})
	m.platform.SetStyledText(joined, owned, acc)
}

func (m *IconMenuItem) IsEnabled() bool {
	if enabled, ok := m.platform.IsEnabled(); ok {
		return enabled
	}
	var out bool
	m.state.Read(func(s *IconMenuItemState) { out = s.Enabled })
	return out
}

func (m *IconMenuItem) SetEnabled(enabled bool) {
	m.state.Mut(func(s *IconMenuItemState) { s.Enabled = enabled })
	m.platform.SetEnabled(enabled)
}

func (m *IconMenuItem) SetAccelerator(accelerator *Accelerator) error {
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Physical: &cp}
	}
	return m.setAcceleratorInner(acc)
}

func (m *IconMenuItem) SetKeyAccelerator(accelerator *KeyAccelerator) error {
	var acc *MenuAccelerator
	if accelerator != nil {
		cp := *accelerator
		acc = &MenuAccelerator{Logical: &cp}
	}
	return m.setAcceleratorInner(acc)
}

func (m *IconMenuItem) setAcceleratorInner(acc *MenuAccelerator) error {
	var text string
	m.state.Mut(func(s *IconMenuItemState) {
		s.Accelerator = acc.Clone()
		text = s.Text
	})
	return m.platform.SetAccelerator(text, acc)
}

// SetIcon changes this menu item's icon (overriding any NativeIcon).
// The caller retains ownership of icon; IconMenuItem retains its own reference.
func (m *IconMenuItem) SetIcon(icon *Icon) {
	var oldIcon, newIcon *IconType
	if icon != nil {
		cp := icon.Clone()
		newIcon = &IconType{Custom: &cp}
	}
	var forPlatform *IconType
	m.state.Mut(func(s *IconMenuItemState) {
		oldIcon = s.Icon
		s.Icon = newIcon
		forPlatform = newIcon.Clone()
	})
	m.platform.SetIcon(forPlatform)
	forPlatform.Close()
	oldIcon.Close()
}

// SetNativeIcon changes this menu item's icon to a native icon (overriding any
// custom Icon).
func (m *IconMenuItem) SetNativeIcon(native *NativeIconValue) {
	var oldIcon, newIcon *IconType
	if native != nil {
		cp := *native
		newIcon = &IconType{Native: &cp}
	}
	var forPlatform *IconType
	m.state.Mut(func(s *IconMenuItemState) {
		oldIcon = s.Icon
		s.Icon = newIcon
		forPlatform = newIcon.Clone()
	})
	m.platform.SetIcon(forPlatform)
	forPlatform.Close()
	oldIcon.Close()
}
