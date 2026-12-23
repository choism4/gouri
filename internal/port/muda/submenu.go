// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/submenu.rs.

package muda

import "slices"

// SubmenuState is the state of a Submenu. It owns its icon. Its slices and pointers are not to be
// modified.
type SubmenuState struct {
	Text       string
	Enabled    bool
	Icon       *IconType
	Children   []MenuItemKind
	StyledText []StyledTextPart
}

// Submenu is a menu inside a Menu or another Submenu, or a context menu. See the package comment for how
// handles are owned.
type Submenu struct {
	ref *owner[item[SubmenuState]]
}

// NewSubmenu creates an empty submenu.
func NewSubmenu(backend PlatformBackend, text string, enabled bool) (*Submenu, error) {
	return newSubmenuInner(backend, nil, text, enabled)
}

// NewSubmenuWithID creates an empty submenu with the given id.
func NewSubmenuWithID(backend PlatformBackend, id MenuId, text string, enabled bool) (*Submenu, error) {
	return newSubmenuInner(backend, &id, text, enabled)
}

func newSubmenuInner(backend PlatformBackend, optionalID *MenuId, text string, enabled bool) (*Submenu, error) {
	id := NextId(optionalID)
	state := newStateCell(SubmenuState{Text: text, Enabled: enabled}, func(s *SubmenuState) { s.Icon.Close() })
	platform, err := backend.NewSubmenu(MenuItemAction{Kind: MenuItemActionEmit, ID: id})
	if err != nil {
		state.Close()
		return nil, err
	}
	return &Submenu{ref: newItem(backend, id, state, platform, func(i *item[SubmenuState]) {
		submenuChildren(i, i.platform.Item()).destroy()
		dropItem(i)
	})}, nil
}

func submenuChildren(i *item[SubmenuState], platform PlatformContainer) children {
	return children{
		read:     func(fn func(*[]MenuItemKind)) { i.state.Read(func(s *SubmenuState) { fn(&s.Children) }) },
		mut:      func(fn func(*[]MenuItemKind)) { i.state.Mut(func(s *SubmenuState) { fn(&s.Children) }) },
		platform: platform,
		borrow:   &i.borrow,
	}
}

// NewSubmenuWithItems creates a submenu with items.
func NewSubmenuWithItems(backend PlatformBackend, text string, enabled bool, items []IsMenuItem) (*Submenu, error) {
	return newSubmenuInnerWithItems(backend, nil, text, enabled, items)
}

// NewSubmenuWithIDAndItems creates a submenu with the given id and items.
func NewSubmenuWithIDAndItems(backend PlatformBackend, id MenuId, text string, enabled bool, items []IsMenuItem) (*Submenu, error) {
	return newSubmenuInnerWithItems(backend, &id, text, enabled, items)
}

func newSubmenuInnerWithItems(backend PlatformBackend, id *MenuId, text string, enabled bool, items []IsMenuItem) (*Submenu, error) {
	s, err := newSubmenuInner(backend, id, text, enabled)
	if err != nil {
		return nil, err
	}
	if err := s.AppendItems(items); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Submenu) sealed() {}

// handle is the owner behind s, or nil. All methods go through it, so none of them reaches the
// native item after Close.
func (s *Submenu) handle() *owner[item[SubmenuState]] {
	if s == nil {
		return nil
	}
	return s.ref
}

// Clone returns another owner of the same item, or nil if this one is closed.
func (s *Submenu) Clone() *Submenu {
	ref := s.handle().clone()
	if ref == nil {
		return nil
	}
	return &Submenu{ref: ref}
}

// Close gives up this owner. Further calls, also on plain copies, do nothing.
func (s *Submenu) Close() { s.handle().close() }

// Kind implements IsMenuItem.
func (s *Submenu) Kind() MenuItemKind { return MenuItemKindSubmenu{Item: s.Clone()} }

// ID returns the identifier of this item. It still does after Close.
func (s *Submenu) ID() MenuId { return itemID(s.handle()) }

// IntoID closes this handle and returns the identifier.
func (s *Submenu) IntoID() MenuId {
	id := s.ID()
	s.Close()
	return id
}

func (s *Submenu) withChildren(fn func(children)) {
	s.handle().with(func(i *item[SubmenuState]) { fn(submenuChildren(i, i.platform.Item())) })
}

// Append adds item at the end.
func (s *Submenu) Append(item IsMenuItem) error { return s.addMenuItem(item, NewAppendOp()) }

// AppendItems adds items at the end, in order. It stops at the first error.
func (s *Submenu) AppendItems(items []IsMenuItem) error {
	for _, item := range items {
		if err := s.Append(item); err != nil {
			return err
		}
	}
	return nil
}

// Prepend adds item at the start.
func (s *Submenu) Prepend(item IsMenuItem) error { return s.addMenuItem(item, NewInsertOp(0)) }

// PrependItems adds items at the start, in order.
func (s *Submenu) PrependItems(items []IsMenuItem) error { return s.InsertItems(items, 0) }

// Insert adds item at position.
func (s *Submenu) Insert(item IsMenuItem, position int) error {
	return s.addMenuItem(item, NewInsertOp(position))
}

// InsertItems adds items at position, in order. It stops at the first error.
func (s *Submenu) InsertItems(items []IsMenuItem, position int) error {
	for i, item := range items {
		if err := s.Insert(item, position+i); err != nil {
			return err
		}
	}
	return nil
}

func (s *Submenu) addMenuItem(item IsMenuItem, op AddOp) error {
	err := ErrClosed
	s.withChildren(func(c children) {
		kind := item.Kind()
		// A submenu that is, or somewhere contains, this one would make a cycle.
		if submenu, ok := AsSubmenu(kind); ok && (submenu.isEqualTo(s) || submenu.contains(s)) {
			kind.Close()
			err = ErrWouldCreateCycle
			return
		}
		err = c.add(kind, op)
	})
	return err
}

// Remove removes item, everywhere it is in this submenu.
func (s *Submenu) Remove(item IsMenuItem) error {
	err := ErrClosed
	s.withChildren(func(c children) { err = c.remove(item.ID()) })
	return err
}

// RemoveAt removes and returns the item at position, to be closed, or false if there is none.
func (s *Submenu) RemoveAt(position int) (removed MenuItemKind, ok bool) {
	s.withChildren(func(c children) { removed, ok = c.removeAt(position) })
	return removed, ok
}

// Items returns the items of this submenu, each to be closed.
func (s *Submenu) Items() (items []MenuItemKind) {
	s.withChildren(func(c children) { items = c.items() })
	return items
}

// Text returns the text of this item, as the native item has it if there is one.
func (s *Submenu) Text() (out string) {
	s.handle().with(func(i *item[SubmenuState]) {
		text, ok := i.platform.Item().Text()
		if !ok {
			i.state.Read(func(s *SubmenuState) { text = s.Text })
		}
		out = text
	})
	return out
}

// SetText sets the text and drops styled text. A submenu has no accelerator.
func (s *Submenu) SetText(text string) {
	s.handle().with(func(i *item[SubmenuState]) {
		i.state.Mut(func(s *SubmenuState) {
			s.Text = text
			s.StyledText = nil
		})
		i.platform.Item().SetText(text, nil)
	})
}

// SetStyledText sets the text in parts, each with its own style. Only macOS renders the styles.
func (s *Submenu) SetStyledText(parts []StyledTextPart) {
	text, owned := styledText(parts)
	s.handle().with(func(i *item[SubmenuState]) {
		i.state.Mut(func(s *SubmenuState) {
			s.Text = text
			s.StyledText = slices.Clone(owned)
		})
		i.platform.Item().SetStyledText(text, owned, nil)
	})
}

// IsEnabled reports whether this item is enabled, as the native item has it if there is one.
func (s *Submenu) IsEnabled() (out bool) {
	s.handle().with(func(i *item[SubmenuState]) {
		enabled, ok := i.platform.Item().IsEnabled()
		if !ok {
			i.state.Read(func(s *SubmenuState) { enabled = s.Enabled })
		}
		out = enabled
	})
	return out
}

// SetEnabled enables or disables this item.
func (s *Submenu) SetEnabled(enabled bool) {
	s.handle().with(func(i *item[SubmenuState]) {
		i.state.Mut(func(s *SubmenuState) { s.Enabled = enabled })
		i.platform.Item().SetEnabled(enabled)
	})
}

// SetIcon sets or, with nil, removes the icon, also a native one. The caller keeps its owner of icon.
// If the platform cannot use it, the item keeps it nevertheless, as with an accelerator.
func (s *Submenu) SetIcon(icon *Icon) error { return s.setIconInner(customIcon(icon)) }

// SetNativeIcon sets or, with nil, removes the icon, also a custom one.
func (s *Submenu) SetNativeIcon(icon *NativeIconValue) error {
	return s.setIconInner(nativeIcon(icon))
}

// setIconInner takes ownership of icon.
func (s *Submenu) setIconInner(icon *IconType) error {
	var err error
	ok := s.handle().with(func(i *item[SubmenuState]) {
		var old, current *IconType
		i.state.Mut(func(s *SubmenuState) {
			old, s.Icon = s.Icon, icon
			current = icon.Clone()
		})
		old.Close()
		defer current.Close()
		err = i.platform.Item().SetIcon(current)
	})
	if !ok {
		icon.Close()
		return ErrClosed
	}
	return err
}

// WithPlatform is Menu.WithPlatform for the native submenu. The setters of the submenu work meanwhile too.
func (s *Submenu) WithPlatform(fn func(PlatformContainer)) error {
	return s.withBorrow(func(b *platformBorrow) func() { return b.borrow() }, fn)
}

// WithPlatformMut is Menu.WithPlatformMut for the native submenu.
func (s *Submenu) WithPlatformMut(fn func(PlatformContainer)) error {
	return s.withBorrow(func(b *platformBorrow) func() { return b.borrowMut(nil) }, fn)
}

func (s *Submenu) withBorrow(borrow func(*platformBorrow) func(), fn func(PlatformContainer)) error {
	err := ErrClosed
	s.handle().with(func(i *item[SubmenuState]) {
		err = i.borrow.during(borrow, func() { fn(i.platform.Item()) })
	})
	return err
}

// AsMenu implements ContextMenu.
func (s *Submenu) AsMenu() (*Menu, bool) { return nil, false }

// AsSubmenu implements ContextMenu.
func (s *Submenu) AsSubmenu() (*Submenu, bool) { return s, true }

// CloneContextMenu implements ContextMenu.
func (s *Submenu) CloneContextMenu() ContextMenu {
	if clone := s.Clone(); clone != nil {
		return clone
	}
	return nil
}

// SnapshotHandle implements ContextMenu.
func (s *Submenu) SnapshotHandle() (handle MenuSnapshotHandle) {
	s.handle().with(func(i *item[SubmenuState]) {
		handle.source = submenuSnapshotSource{state: i.state.cloneVia(i.dispatch)}
	})
	return handle
}

func (s *Submenu) isEqualTo(other *Submenu) bool {
	return s.handle().sameValue(other.handle())
}

// contains also counts the child that s is just attaching. Upstream panics where that matters: Windows
// has borrowed both native items by then.
func (s *Submenu) contains(other *Submenu) bool {
	found := false
	items := s.Items()
	s.withChildren(func(c children) {
		if c.borrow.pending != nil {
			items = append(items, c.borrow.pending.Clone())
		}
	})
	for _, child := range items {
		if submenu, ok := AsSubmenu(child); ok && !found {
			found = submenu.isEqualTo(other) || submenu.contains(other)
		}
		child.Close()
	}
	return found
}
