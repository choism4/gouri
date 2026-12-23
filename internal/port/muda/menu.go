// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/menu.rs.

package muda

import "sync/atomic"

// PlatformMenu is the platform_impl::PlatformMenu interface consumed by Menu.
type PlatformMenu interface {
	Attach(item MenuItemKind, op AddOp) error
	RemoveAt(position int, item MenuItemKind)
	Destroy(children []MenuItemKind)
	Close()
}

// MenuTheme is the Windows menu bar theme (src/items/menu.rs:661).
type MenuTheme int

const (
	MenuThemeDark MenuTheme = iota
	MenuThemeLight
	MenuThemeAuto
)

// MenuState holds the shared state of a root Menu.
type MenuState struct {
	Children []MenuItemKind
}

// Menu is a root menu that can be added to a window or used as the app global
// menu. Copies created via Clone() share one underlying PlatformMenu and state;
// the final Close() destroys children in platform order and releases them.
type Menu struct {
	id       MenuId
	state    StateCell[MenuState]
	platform PlatformMenu
	ref      *sharedRef
	released atomic.Bool
}

// NewMenu creates a new root Menu.
func NewMenu(backend PlatformBackend) *Menu {
	return newMenuInner(backend, nil)
}

// NewMenuWithID creates a new root Menu with the specified id.
func NewMenuWithID(backend PlatformBackend, id MenuId) *Menu {
	return newMenuInner(backend, &id)
}

func newMenuInner(backend PlatformBackend, id *MenuId) *Menu {
	return &Menu{
		id:       NextId(id),
		state:    NewStateCell(MenuState{}),
		platform: backend.NewMenu(),
		ref:      newSharedRef(),
	}
}

// NewMenuWithItems creates a new Menu and appends items.
func NewMenuWithItems(backend PlatformBackend, items []IsMenuItem) (*Menu, error) {
	menu := NewMenu(backend)
	if err := menu.AppendItems(items); err != nil {
		menu.Close()
		return nil, err
	}
	return menu, nil
}

// NewMenuWithIDAndItems creates a new Menu with id and appends items.
func NewMenuWithIDAndItems(backend PlatformBackend, id MenuId, items []IsMenuItem) (*Menu, error) {
	menu := NewMenuWithID(backend, id)
	if err := menu.AppendItems(items); err != nil {
		menu.Close()
		return nil, err
	}
	return menu, nil
}

// Clone returns a new handle sharing the same Menu state and PlatformMenu.
// Calling Clone on a nil or already-closed handle returns nil.
func (m *Menu) Clone() *Menu {
	if m == nil || m.released.Load() || !m.ref.retain() {
		return nil
	}
	return &Menu{id: m.id, state: m.state.Clone(), platform: m.platform, ref: m.ref}
}

// Close releases this handle's reference. When the final reference drops, it
// takes all children, calls platform.Destroy(children), closes each child, and
// calls platform.Close().
func (m *Menu) Close() {
	if m == nil || m.released.Swap(true) {
		return
	}
	m.ref.release(func() {
		var children []MenuItemKind
		m.state.Mut(func(s *MenuState) {
			children = s.Children
			s.Children = nil
		})
		m.platform.Destroy(children)
		for _, child := range children {
			child.Close()
		}
		m.platform.Close()
	})
}

func (m *Menu) ID() MenuId             { return m.id }
func (m *Menu) Platform() PlatformMenu { return m.platform }

func (m *Menu) Append(item IsMenuItem) error {
	return m.addMenuItem(item, NewAppendOp())
}

func (m *Menu) AppendItems(items []IsMenuItem) error {
	for _, item := range items {
		if err := m.Append(item); err != nil {
			return err
		}
	}
	return nil
}

func (m *Menu) Prepend(item IsMenuItem) error {
	return m.addMenuItem(item, NewInsertOp(0))
}

func (m *Menu) PrependItems(items []IsMenuItem) error {
	return m.InsertItems(items, 0)
}

func (m *Menu) Insert(item IsMenuItem, position int) error {
	return m.addMenuItem(item, NewInsertOp(position))
}

func (m *Menu) InsertItems(items []IsMenuItem, position int) error {
	for i, item := range items {
		if err := m.Insert(item, position+i); err != nil {
			return err
		}
	}
	return nil
}

func (m *Menu) addMenuItem(item IsMenuItem, op AddOp) error {
	kind := item.Kind()
	if err := m.platform.Attach(kind, op); err != nil {
		kind.Close()
		return err
	}
	m.state.Mut(func(s *MenuState) {
		if op.Kind == AddOpAppend {
			s.Children = append(s.Children, kind)
			return
		}
		pos := op.Position
		if pos < 0 {
			pos = 0
		}
		if pos > len(s.Children) {
			pos = len(s.Children)
		}
		s.Children = append(s.Children, nil)
		copy(s.Children[pos+1:], s.Children[pos:])
		s.Children[pos] = kind
	})
	return nil
}

// Remove removes all occurrences of item (matching by ID), back to front.
func (m *Menu) Remove(item IsMenuItem) error {
	var positions []int
	targetID := item.ID()
	m.state.Read(func(s *MenuState) {
		positions = PositionsOf(s.Children, targetID)
	})
	if len(positions) == 0 {
		return ErrNotAChildOfThisMenu
	}
	for i := len(positions) - 1; i >= 0; i-- {
		if removed, ok := m.RemoveAt(positions[i]); ok {
			removed.Close()
		}
	}
	return nil
}

// RemoveAt removes and returns (retaining ownership for the caller) the item at
// position, or (nil, false) if position is out of range.
func (m *Menu) RemoveAt(position int) (MenuItemKind, bool) {
	var kind MenuItemKind
	var ok bool
	m.state.Mut(func(s *MenuState) {
		if position < 0 || position >= len(s.Children) {
			return
		}
		kind = s.Children[position]
		s.Children = append(s.Children[:position], s.Children[position+1:]...)
		ok = true
	})
	if !ok {
		return nil, false
	}
	m.platform.RemoveAt(position, kind)
	return kind, true
}

// Items returns retained clones of the menu's current children.
// Call Close() on each returned item when done.
func (m *Menu) Items() []MenuItemKind {
	var out []MenuItemKind
	m.state.Read(func(s *MenuState) {
		out = make([]MenuItemKind, len(s.Children))
		for i, c := range s.Children {
			out[i] = cloneMenuItemKind(c)
		}
	})
	return out
}

// AsMenu implements ContextMenu.
func (m *Menu) AsMenu() (*Menu, bool) { return m, true }

// AsSubmenu implements ContextMenu.
func (m *Menu) AsSubmenu() (*Submenu, bool) { return nil, false }

// SnapshotHandle implements ContextMenu.
func (m *Menu) SnapshotHandle() MenuSnapshotHandle {
	return MenuSnapshotHandle{source: menuSnapshotSourceMenu{state: m.state.Clone()}}
}

// PositionsOf returns all indices in children whose ID equals id.
func PositionsOf(children []MenuItemKind, id MenuId) []int {
	var out []int
	for i, child := range children {
		if child.ID().Equal(id) {
			out = append(out, i)
		}
	}
	return out
}
