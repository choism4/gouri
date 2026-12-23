// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/menu.rs.
//
// Left to the platform slices: init_for_hwnd, init_for_gtk_window, init_for_nsapp, haccel and the other
// functions that exist on one system only. They reach the native menu through WithPlatform.

package muda

import (
	"errors"
	"slices"
)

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
}

func (v *menuValue) children(cell *refCell) children {
	return children{
		read:     func(fn func(*[]MenuItemKind)) { v.state.Read(func(s *MenuState) { fn(&s.Children) }) },
		mut:      func(fn func(*[]MenuItemKind)) { v.state.Mut(func(s *MenuState) { fn(&s.Children) }) },
		platform: v.platform,
		cell:     cell,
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
	ref := newOwner(menuValue{
		id:       id,
		state:    NewStateCell(MenuState{}),
		platform: platform,
		dispatch: backend.DispatchOnMainThread,
	}, func(v *menuValue) {
		v.children(nil).destroy()
		v.state.Close()
		v.platform.Close()
	})
	return &Menu{ref: ref}, nil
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
	ref := m.handle()
	ref.with(func(v *menuValue) { fn(v.children(&ref.shared.cell)) })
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

// RemoveAt removes and returns the item at position, to be closed. Without an error, nil means that there
// is none.
func (m *Menu) RemoveAt(position int) (removed MenuItemKind, err error) {
	err = ErrClosed
	m.withChildren(func(c children) { removed, err = c.removeAt(position) })
	return removed, err
}

// Items returns the items of this menu, each to be closed.
func (m *Menu) Items() (items []MenuItemKind) {
	m.withChildren(func(c children) { items = c.items() })
	return items
}

// WithPlatform calls fn with the native menu, which stays alive until fn returns. It is
// platform.borrow(), for what upstream does with that: until fn returns, Append, Insert, Remove, RemoveAt
// and WithPlatformMut fail with ErrBusy, where upstream panics. WithPlatform calls can be nested. The items
// of the menu are not borrowed, so their setters work, and so does Close, which then takes effect at the
// end.
//
// A platform package holds the menu that it shows as a context menu in this way or with WithPlatformMut
// until the menu is gone, and a click calls the handler of SetMenuEventHandler before that. So the handler
// can change the text, state and icon of an item, but adding and removing items of that menu is ErrBusy
// there, and so are the setters of a submenu that is shown itself. Trying again inside of the handler does
// not help. Remember in the handler what to change, and do it when the function that shows the menu has
// returned. A function that is queued for the owner thread can still run while the menu is open; it has to
// queue itself again if it gets ErrBusy.
func (m *Menu) WithPlatform(fn func(PlatformContainer)) error {
	return m.withBorrow((*refCell).borrow, fn)
}

// WithPlatformMut is WithPlatform for what upstream does with platform.borrow_mut(). It fails with ErrBusy
// also inside of WithPlatform, and WithPlatform fails inside of it.
func (m *Menu) WithPlatformMut(fn func(PlatformContainer)) error {
	return m.withBorrow((*refCell).borrowMut, fn)
}

func (m *Menu) withBorrow(borrow func(*refCell) func(), fn func(PlatformContainer)) error {
	err := ErrClosed
	m.withChildren(func(c children) { err = c.with(borrow, fn) })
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
	// cell is the borrow flag of platform. It is nil in destroy, when nobody else is left.
	cell *refCell
}

func (c children) with(borrow func(*refCell) func(), fn func(PlatformContainer)) error {
	return during(func() func() { return borrow(c.cell) }, func() error {
		fn(c.platform)
		return nil
	})
}

// borrowTree is borrow_mut of the native side of every item in list and of everything in them. Upstream
// borrows each of them when it comes to it, and panics halfway if one is borrowed. Here either all of them
// are borrowed before anything changes, or none.
func borrowTree(list []MenuItemKind) (end func()) {
	held := map[*shared[PlatformMenuItem]]func(){}
	var refs []PlatformItemRef
	end = func() {
		for _, end := range held {
			end()
		}
		for _, ref := range refs {
			ref.Close()
		}
	}
	var walk func(kind MenuItemKind) bool
	walk = func(kind MenuItemKind) bool {
		ref := kind.Platform()
		refs = append(refs, ref)
		if ref.ref.closed() || held[ref.ref.shared] != nil {
			return true // the same item a second time
		}
		if held[ref.ref.shared] = ref.ref.shared.cell.borrowMut(); held[ref.ref.shared] == nil {
			delete(held, ref.ref.shared)
			return false
		}
		free := true
		for _, child := range kind.Items() {
			free = free && walk(child)
			child.Close()
		}
		return free
	}
	for _, kind := range list {
		if !walk(kind) {
			end()
			return nil
		}
	}
	return end
}

// change calls fn while the native side of the container, and of the items that pick gives with everything
// in them, is borrowed. pick runs before that, because upstream finds a wrong position or id without a
// borrow, and again inside of the borrow of the container, so that what it looks up in the list stays right
// until fn is done. It gives owners of its own, which change closes.
func (c children) change(pick func(list []MenuItemKind) ([]MenuItemKind, error), fn func() error) error {
	var kinds []MenuItemKind
	var err error
	c.read(func(list *[]MenuItemKind) { kinds, err = pick(*list) })
	closeAll(kinds)
	if err != nil {
		return err
	}
	return during(c.cell.borrowMut, func() error {
		c.read(func(list *[]MenuItemKind) { kinds, err = pick(*list) })
		defer closeAll(kinds)
		if err != nil {
			return err
		}
		return during(func() func() { return borrowTree(kinds) }, fn)
	})
}

// add is the end of add_menu_item. It takes ownership of kind.
func (c children) add(kind MenuItemKind, op AddOp) error {
	if kind.closed() {
		return ErrClosed
	}
	err := c.change(func(list []MenuItemKind) ([]MenuItemKind, error) {
		if op.Kind == AddOpInsert && (op.Position < 0 || op.Position > len(list)) {
			return nil, ErrInvalidPosition
		}
		return []MenuItemKind{kind.Clone()}, nil
	}, func() error {
		if err := c.platform.Attach(kind, op); err != nil {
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
	})
	if err != nil {
		kind.Close()
	}
	return err
}

func (c children) remove(id MenuId) error {
	var positions []int
	return c.change(func(list []MenuItemKind) (kinds []MenuItemKind, err error) {
		positions = nil
		for i, child := range list {
			if child.ID().Equal(id) {
				positions, kinds = append(positions, i), append(kinds, child.Clone())
			}
		}
		if len(positions) == 0 {
			err = ErrNotAChildOfThisMenu
		}
		return kinds, err
	}, func() error {
		// Back to front, so that each removal leaves the positions still to come untouched.
		for _, position := range slices.Backward(positions) {
			c.take(position).Close()
		}
		return nil
	})
}

// errNoItem is None of remove_at.
var errNoItem = errors.New("no item at this position")

func (c children) removeAt(position int) (removed MenuItemKind, err error) {
	err = c.change(func(list []MenuItemKind) ([]MenuItemKind, error) {
		if position < 0 || position >= len(list) {
			return nil, errNoItem
		}
		return []MenuItemKind{list[position].Clone()}, nil
	}, func() error {
		removed = c.take(position)
		return nil
	})
	if err == errNoItem {
		c.mut(func(*[]MenuItemKind) {}) // for the change event
		return nil, nil
	}
	return removed, err
}

// take removes the item at position from the list and then from the native menu.
func (c children) take(position int) (removed MenuItemKind) {
	c.mut(func(list *[]MenuItemKind) {
		removed = (*list)[position]
		*list = slices.Delete(*list, position, position+1)
	})
	c.platform.RemoveAt(position, removed)
	return removed
}

func closeAll(list []MenuItemKind) {
	for _, kind := range list {
		kind.Close()
	}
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
	closeAll(list)
}
