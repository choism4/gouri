// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/menu.rs.
//
// Left to the platform slices: init_for_hwnd, init_for_gtk_window, init_for_nsapp, haccel and the other
// functions that exist on one system only. They reach the native menu through WithPlatform.

package muda

import "slices"

// MenuTheme is the theme of a Windows menu bar.
type MenuTheme int

const (
	MenuThemeDark MenuTheme = iota
	MenuThemeLight
	MenuThemeAuto
)

// MenuState is the state of a Menu.
type MenuState struct {
	Children []MenuItemKind
}

// Menu is the root of a menu tree. See the package comment for how handles are owned.
type Menu struct {
	ref *owner[menuValue]
}

type menuValue struct {
	id       MenuId
	state    StateCell[MenuState]
	platform PlatformMenu
	dispatch func(func())
	borrow   platformBorrow
}

func (v *menuValue) children() children {
	return children{
		read:     func(fn func(*[]MenuItemKind)) { v.state.Read(func(s *MenuState) { fn(&s.Children) }) },
		mut:      func(fn func(*[]MenuItemKind)) { v.state.Mut(func(s *MenuState) { fn(&s.Children) }) },
		platform: v.platform,
		borrow:   &v.borrow,
	}
}

// NewMenu creates an empty menu.
func NewMenu(backend PlatformBackend) (*Menu, error) { return newMenuInner(backend, nil) }

// NewMenuWithID creates an empty menu with the given id.
func NewMenuWithID(backend PlatformBackend, id MenuId) (*Menu, error) {
	return newMenuInner(backend, &id)
}

func newMenuInner(backend PlatformBackend, optionalID *MenuId) (*Menu, error) {
	id := NextId(optionalID)
	platform, err := backend.NewMenu()
	if err != nil {
		return nil, err
	}
	return &Menu{ref: newOwner(menuValue{
		id:       id,
		state:    NewStateCell(MenuState{}),
		platform: platform,
		dispatch: backend.DispatchOnMainThread,
	}, func(v *menuValue) {
		v.children().destroy()
		v.state.Close()
		v.platform.Close()
	})}, nil
}

// NewMenuWithItems creates a menu with items.
func NewMenuWithItems(backend PlatformBackend, items []IsMenuItem) (*Menu, error) {
	return newMenuInnerWithItems(backend, nil, items)
}

// NewMenuWithIDAndItems creates a menu with the given id and items.
func NewMenuWithIDAndItems(backend PlatformBackend, id MenuId, items []IsMenuItem) (*Menu, error) {
	return newMenuInnerWithItems(backend, &id, items)
}

func newMenuInnerWithItems(backend PlatformBackend, id *MenuId, items []IsMenuItem) (*Menu, error) {
	m, err := newMenuInner(backend, id)
	if err != nil {
		return nil, err
	}
	if err := m.AppendItems(items); err != nil {
		m.Close()
		return nil, err
	}
	return m, nil
}

// handle is the owner behind m, or nil. All methods go through it, so none of them reaches the native
// menu after Close.
func (m *Menu) handle() *owner[menuValue] {
	if m == nil {
		return nil
	}
	return m.ref
}

// Clone returns another owner of the same menu, or nil if this one is closed.
func (m *Menu) Clone() *Menu {
	ref := m.handle().clone()
	if ref == nil {
		return nil
	}
	return &Menu{ref: ref}
}

// Close gives up this owner. Further calls, also on plain copies, do nothing.
func (m *Menu) Close() { m.handle().close() }

// ID returns the identifier of this menu. It still does after Close.
func (m *Menu) ID() MenuId {
	if ref := m.handle(); ref != nil {
		return ref.shared.value.id
	}
	return MenuId{}
}

func (m *Menu) withChildren(fn func(children)) {
	m.handle().with(func(v *menuValue) { fn(v.children()) })
}

// Append adds item at the end.
func (m *Menu) Append(item IsMenuItem) error { return m.addMenuItem(item, NewAppendOp()) }

// AppendItems adds items at the end, in order. It stops at the first error.
func (m *Menu) AppendItems(items []IsMenuItem) error {
	for _, item := range items {
		if err := m.Append(item); err != nil {
			return err
		}
	}
	return nil
}

// Prepend adds item at the start.
func (m *Menu) Prepend(item IsMenuItem) error { return m.addMenuItem(item, NewInsertOp(0)) }

// PrependItems adds items at the start, in order.
func (m *Menu) PrependItems(items []IsMenuItem) error { return m.InsertItems(items, 0) }

// Insert adds item at position.
func (m *Menu) Insert(item IsMenuItem, position int) error {
	return m.addMenuItem(item, NewInsertOp(position))
}

// InsertItems adds items at position, in order. It stops at the first error.
func (m *Menu) InsertItems(items []IsMenuItem, position int) error {
	for i, item := range items {
		if err := m.Insert(item, position+i); err != nil {
			return err
		}
	}
	return nil
}

func (m *Menu) addMenuItem(item IsMenuItem, op AddOp) error {
	err := ErrClosed
	m.withChildren(func(c children) { err = c.add(item.Kind(), op) })
	return err
}

// Remove removes item, everywhere it is in this menu.
func (m *Menu) Remove(item IsMenuItem) error {
	err := ErrClosed
	m.withChildren(func(c children) { err = c.remove(item.ID()) })
	return err
}

// RemoveAt removes and returns the item at position, to be closed, or false if there is none.
func (m *Menu) RemoveAt(position int) (removed MenuItemKind, ok bool) {
	m.withChildren(func(c children) { removed, ok = c.removeAt(position) })
	return removed, ok
}

// Items returns the items of this menu, each to be closed.
func (m *Menu) Items() (items []MenuItemKind) {
	m.withChildren(func(c children) { items = c.items() })
	return items
}

// WithPlatform calls fn with the native menu, which stays alive until fn returns. It is
// platform.borrow(), for what upstream does with that, showing a context menu for one: until fn returns,
// Append, Insert and Remove and WithPlatformMut fail with ErrBusy and RemoveAt returns false, where
// upstream panics. The event of a selected item is to be sent after that, so that its handler can change
// the menu. WithPlatform calls can be nested. Setters of the items work meanwhile, and Close, which then
// takes effect at the end.
func (m *Menu) WithPlatform(fn func(PlatformContainer)) error {
	return m.withBorrow(func(b *platformBorrow) func() { return b.borrow() }, fn)
}

// WithPlatformMut is WithPlatform for what upstream does with platform.borrow_mut(). It fails with ErrBusy
// also inside of WithPlatform, and WithPlatform fails inside of it.
func (m *Menu) WithPlatformMut(fn func(PlatformContainer)) error {
	return m.withBorrow(func(b *platformBorrow) func() { return b.borrowMut(nil) }, fn)
}

func (m *Menu) withBorrow(borrow func(*platformBorrow) func(), fn func(PlatformContainer)) error {
	err := ErrClosed
	m.handle().with(func(v *menuValue) { err = v.borrow.during(borrow, func() { fn(v.platform) }) })
	return err
}

// AsMenu implements ContextMenu.
func (m *Menu) AsMenu() (*Menu, bool) { return m, true }

// AsSubmenu implements ContextMenu.
func (m *Menu) AsSubmenu() (*Submenu, bool) { return nil, false }

// CloneContextMenu implements ContextMenu.
func (m *Menu) CloneContextMenu() ContextMenu {
	if clone := m.Clone(); clone != nil {
		return clone
	}
	return nil
}

// SnapshotHandle implements ContextMenu.
func (m *Menu) SnapshotHandle() (handle MenuSnapshotHandle) {
	m.handle().with(func(v *menuValue) {
		handle.source = menuSnapshotSource{state: v.state.cloneVia(v.dispatch)}
	})
	return handle
}

// children is the list of a Menu or Submenu together with its native side. Upstream has the methods
// below twice, once for each.
type children struct {
	read, mut func(func(*[]MenuItemKind))
	platform  PlatformContainer
	borrow    *platformBorrow
}

// platformBorrow counts the borrows of the RefCell with the native side of a menu or item, as far as they
// matter here: WithPlatform, WithPlatformMut, adding and removing a child, and setting an icon. Owner thread only.
type platformBorrow struct {
	readers int
	mut     bool
	// pending is the child that is being attached. It is in the list of children only afterwards, but the
	// native call may already look for cycles.
	pending MenuItemKind
}

// borrow is platform.borrow(). It returns the end of the borrow, or nil where upstream panics.
func (b *platformBorrow) borrow() func() {
	if b.mut {
		return nil
	}
	b.readers++
	return func() { b.readers-- }
}

// borrowMut is platform.borrow_mut(). It returns the end of the borrow, or nil where upstream panics.
// pending is the child that is being attached, or nil.
func (b *platformBorrow) borrowMut(pending MenuItemKind) func() {
	if b.mut || b.readers > 0 {
		return nil
	}
	b.mut, b.pending = true, pending
	return func() { b.mut, b.pending = false, nil }
}

func (b *platformBorrow) during(borrow func(*platformBorrow) func(), fn func()) error {
	release := borrow(b)
	if release == nil {
		return ErrBusy
	}
	defer release()
	fn()
	return nil
}

// add is the end of add_menu_item. It takes ownership of kind.
func (c children) add(kind MenuItemKind, op AddOp) error {
	if kind.closed() {
		return ErrClosed
	}
	if op.Kind == AddOpInsert {
		var length int
		c.read(func(list *[]MenuItemKind) { length = len(*list) })
		if op.Position < 0 || op.Position > length {
			kind.Close()
			return ErrInvalidPosition
		}
	}
	if err := c.attach(kind, op); err != nil {
		kind.Close()
		return err
	}
	c.mut(func(list *[]MenuItemKind) {
		if op.Kind == AddOpAppend {
			*list = append(*list, kind)
		} else {
			*list = slices.Insert(*list, op.Position, kind)
		}
	})
	return nil
}

func (c children) attach(kind MenuItemKind, op AddOp) error {
	release := c.borrow.borrowMut(kind)
	if release == nil {
		return ErrBusy
	}
	defer release()
	return c.platform.Attach(kind, op)
}

func (c children) remove(id MenuId) error {
	var positions []int
	c.read(func(list *[]MenuItemKind) { positions = positionsOf(*list, id) })
	if len(positions) == 0 {
		return ErrNotAChildOfThisMenu
	}
	if c.borrow.mut || c.borrow.readers > 0 {
		return ErrBusy
	}
	// Back to front, so that each removal leaves the positions still to come untouched.
	for _, position := range slices.Backward(positions) {
		if removed, ok := c.removeAt(position); ok {
			removed.Close()
		}
	}
	return nil
}

func (c children) removeAt(position int) (MenuItemKind, bool) {
	release := c.borrow.borrowMut(nil)
	if release == nil {
		return nil, false
	}
	defer release()
	var removed MenuItemKind
	c.mut(func(list *[]MenuItemKind) {
		if position >= 0 && position < len(*list) {
			removed = (*list)[position]
			*list = slices.Delete(*list, position, position+1)
		}
	})
	if removed == nil {
		return nil, false
	}
	c.platform.RemoveAt(position, removed)
	return removed, true
}

func (c children) items() (out []MenuItemKind) {
	c.read(func(list *[]MenuItemKind) {
		out = make([]MenuItemKind, len(*list))
		for i, child := range *list {
			out[i] = child.Clone()
		}
	})
	return out
}

// destroy is Drop of the last Menu or Submenu, up to where its fields are dropped.
func (c children) destroy() {
	var list []MenuItemKind
	c.mut(func(l *[]MenuItemKind) { list, *l = *l, nil })
	c.platform.Destroy(list)
	for _, child := range list {
		child.Close()
	}
}

// positionsOf returns every position of an item with the given id.
func positionsOf(list []MenuItemKind, id MenuId) (out []int) {
	for i, child := range list {
		if child.ID().Equal(id) {
			out = append(out, i)
		}
	}
	return out
}
