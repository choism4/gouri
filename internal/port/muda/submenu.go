// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/submenu.rs.

package muda

import (
	"strings"
	"sync/atomic"
)

// SubmenuState holds the shared state of a Submenu.
type SubmenuState struct {
	Text       string
	Enabled    bool
	Icon       *IconType
	Children   []MenuItemKind
	StyledText []StyledTextPart
}

// Submenu is a menu that can be added to a Menu or another Submenu.
type Submenu struct {
	id       MenuId
	state    StateCell[SubmenuState]
	platform PlatformMenuItem
	ref      *sharedRef
	released atomic.Bool
}

func NewSubmenu(backend PlatformBackend, text string, enabled bool) *Submenu {
	return newSubmenuInner(backend, nil, text, enabled)
}

func NewSubmenuWithID(backend PlatformBackend, id MenuId, text string, enabled bool) *Submenu {
	return newSubmenuInner(backend, &id, text, enabled)
}

func newSubmenuInner(backend PlatformBackend, id *MenuId, text string, enabled bool) *Submenu {
	resolvedID := NextId(id)
	state := NewStateCell(SubmenuState{
		Text:    text,
		Enabled: enabled,
	})
	action := MenuItemAction{Kind: MenuItemActionEmit, ID: resolvedID}
	return &Submenu{
		id:       resolvedID,
		state:    state,
		platform: backend.NewSubmenu(action),
		ref:      newSharedRef(),
	}
}

func NewSubmenuWithItems(backend PlatformBackend, text string, enabled bool, items []IsMenuItem) (*Submenu, error) {
	sm := NewSubmenu(backend, text, enabled)
	if err := sm.AppendItems(items); err != nil {
		sm.Close()
		return nil, err
	}
	return sm, nil
}

func NewSubmenuWithIDAndItems(backend PlatformBackend, id MenuId, text string, enabled bool, items []IsMenuItem) (*Submenu, error) {
	sm := NewSubmenuWithID(backend, id, text, enabled)
	if err := sm.AppendItems(items); err != nil {
		sm.Close()
		return nil, err
	}
	return sm, nil
}

func (s *Submenu) Clone() *Submenu {
	if s == nil || s.released.Load() || !s.ref.retain() {
		return nil
	}
	return &Submenu{id: s.id, state: s.state.Clone(), platform: s.platform, ref: s.ref}
}

func (s *Submenu) Close() {
	if s == nil || s.released.Swap(true) {
		return
	}
	s.ref.release(func() {
		var children []MenuItemKind
		var icon *IconType
		s.state.Mut(func(st *SubmenuState) {
			children = st.Children
			st.Children = nil
			icon = st.Icon
			st.Icon = nil
		})
		s.platform.Destroy(children)
		for _, child := range children {
			child.Close()
		}
		icon.Close()
		s.platform.Close()
	})
}

func (s *Submenu) Kind() MenuItemKind         { return MenuItemKindSubmenu{Item: s.Clone()} }
func (s *Submenu) ID() MenuId                 { return s.id }
func (s *Submenu) Platform() PlatformMenuItem { return s.platform }

func (s *Submenu) IntoID() MenuId {
	id := s.id
	s.Close()
	return id
}

func (s *Submenu) Append(item IsMenuItem) error {
	return s.addMenuItem(item, NewAppendOp())
}

func (s *Submenu) AppendItems(items []IsMenuItem) error {
	for _, item := range items {
		if err := s.Append(item); err != nil {
			return err
		}
	}
	return nil
}

func (s *Submenu) Prepend(item IsMenuItem) error {
	return s.addMenuItem(item, NewInsertOp(0))
}

func (s *Submenu) PrependItems(items []IsMenuItem) error {
	return s.InsertItems(items, 0)
}

func (s *Submenu) Insert(item IsMenuItem, position int) error {
	return s.addMenuItem(item, NewInsertOp(position))
}

func (s *Submenu) InsertItems(items []IsMenuItem, position int) error {
	for i, item := range items {
		if err := s.Insert(item, position+i); err != nil {
			return err
		}
	}
	return nil
}

func (s *Submenu) addMenuItem(item IsMenuItem, op AddOp) error {
	kind := item.Kind()
	if sub, ok := AsSubmenu(kind); ok {
		if sub.isEqualTo(s) || sub.contains(s) {
			kind.Close()
			return ErrWouldCreateCycle
		}
	}
	if err := s.platform.Attach(kind, op); err != nil {
		kind.Close()
		return err
	}
	s.state.Mut(func(st *SubmenuState) {
		if op.Kind == AddOpAppend {
			st.Children = append(st.Children, kind)
			return
		}
		pos := op.Position
		if pos < 0 {
			pos = 0
		}
		if pos > len(st.Children) {
			pos = len(st.Children)
		}
		st.Children = append(st.Children, nil)
		copy(st.Children[pos+1:], st.Children[pos:])
		st.Children[pos] = kind
	})
	return nil
}

// Remove removes all occurrences of item (matching by ID), back to front.
func (s *Submenu) Remove(item IsMenuItem) error {
	var positions []int
	targetID := item.ID()
	s.state.Read(func(st *SubmenuState) {
		positions = PositionsOf(st.Children, targetID)
	})
	if len(positions) == 0 {
		return ErrNotAChildOfThisMenu
	}
	for i := len(positions) - 1; i >= 0; i-- {
		if removed, ok := s.RemoveAt(positions[i]); ok {
			removed.Close()
		}
	}
	return nil
}

// RemoveAt removes and returns the item at position, or (nil, false).
func (s *Submenu) RemoveAt(position int) (MenuItemKind, bool) {
	var kind MenuItemKind
	var ok bool
	s.state.Mut(func(st *SubmenuState) {
		if position < 0 || position >= len(st.Children) {
			return
		}
		kind = st.Children[position]
		st.Children = append(st.Children[:position], st.Children[position+1:]...)
		ok = true
	})
	if !ok {
		return nil, false
	}
	s.platform.RemoveAt(position, kind)
	return kind, true
}

// Items returns retained clones of the submenu's current children.
func (s *Submenu) Items() []MenuItemKind {
	var out []MenuItemKind
	s.state.Read(func(st *SubmenuState) {
		out = make([]MenuItemKind, len(st.Children))
		for i, c := range st.Children {
			out[i] = cloneMenuItemKind(c)
		}
	})
	return out
}

func (s *Submenu) Text() string {
	if text, ok := s.platform.Text(); ok {
		return text
	}
	var out string
	s.state.Read(func(st *SubmenuState) { out = st.Text })
	return out
}

func (s *Submenu) SetText(text string) {
	s.state.Mut(func(st *SubmenuState) {
		st.Text = text
		st.StyledText = nil
	})
	s.platform.SetText(text, nil)
}

func (s *Submenu) SetStyledText(parts []StyledTextPart) {
	owned := append([]StyledTextPart(nil), parts...)
	var b strings.Builder
	for _, p := range owned {
		b.WriteString(p.Text)
	}
	joined := b.String()
	s.state.Mut(func(st *SubmenuState) {
		st.Text = joined
		st.StyledText = append([]StyledTextPart(nil), owned...)
	})
	s.platform.SetStyledText(joined, owned, nil)
}

func (s *Submenu) IsEnabled() bool {
	if enabled, ok := s.platform.IsEnabled(); ok {
		return enabled
	}
	var out bool
	s.state.Read(func(st *SubmenuState) { out = st.Enabled })
	return out
}

func (s *Submenu) SetEnabled(enabled bool) {
	s.state.Mut(func(st *SubmenuState) { st.Enabled = enabled })
	s.platform.SetEnabled(enabled)
}

func (s *Submenu) SetIcon(icon *Icon) {
	var oldIcon, newIcon *IconType
	if icon != nil {
		cp := icon.Clone()
		newIcon = &IconType{Custom: &cp}
	}
	var forPlatform *IconType
	s.state.Mut(func(st *SubmenuState) {
		oldIcon = st.Icon
		st.Icon = newIcon
		forPlatform = newIcon.Clone()
	})
	s.platform.SetIcon(forPlatform)
	forPlatform.Close()
	oldIcon.Close()
}

func (s *Submenu) SetNativeIcon(native *NativeIconValue) {
	var oldIcon, newIcon *IconType
	if native != nil {
		cp := *native
		newIcon = &IconType{Native: &cp}
	}
	var forPlatform *IconType
	s.state.Mut(func(st *SubmenuState) {
		oldIcon = st.Icon
		st.Icon = newIcon
		forPlatform = newIcon.Clone()
	})
	s.platform.SetIcon(forPlatform)
	forPlatform.Close()
	oldIcon.Close()
}

func (s *Submenu) AsMenu() (*Menu, bool)       { return nil, false }
func (s *Submenu) AsSubmenu() (*Submenu, bool) { return s, true }
func (s *Submenu) SnapshotHandle() MenuSnapshotHandle {
	return MenuSnapshotHandle{source: menuSnapshotSourceSubmenu{state: s.state.Clone()}}
}

func (s *Submenu) isEqualTo(other *Submenu) bool {
	return s.state.PtrEq(other.state)
}

func (s *Submenu) contains(other *Submenu) bool {
	children := s.Items()
	found := false
	for _, child := range children {
		if !found {
			if sub, ok := AsSubmenu(child); ok {
				if sub.isEqualTo(other) || sub.contains(other) {
					found = true
				}
			}
		}
		child.Close()
	}
	return found
}
