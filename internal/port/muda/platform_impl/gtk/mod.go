// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// From muda 0.20.0 src/platform_impl/gtk/mod.rs.
package gtk

import (
	"errors"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"slices"
)

// Backend belongs to the initializing GTK thread. Only idle crosses threads.
type Backend struct {
	idle                                       func(func() bool) uint32
	menu, bar, group                           func() uintptr
	sink                                       func(uintptr) uintptr
	destroy, unref, show, showAll, hide        func(uintptr)
	visible, enabled, checked                  func(uintptr) int32
	enable, check                              func(uintptr, int32)
	label                                      func(uintptr, string)
	getLabel                                   func(uintptr) string
	connect                                    func(uintptr, string, func(uintptr)) uintptr
	disconnect, addGroup, removeGroup, submenu func(uintptr, uintptr)
	mount                                      func(uintptr, uintptr, uintptr) error
	insert                                     func(uintptr, uintptr, int32)
	create                                     func(*instance, string, bool, bool, bool) uintptr
	image                                      func(*instance, *muda.IconType, uintptr)
	pixbuf                                     func(muda.RgbaIcon, bool) (uintptr, error)
	keyName                                    func(string) uint32
	unicodeKey                                 func(uint32) uint32
	addKey                                     func(uintptr, string, uintptr, uint32, uint32, uint32)
	removeKey                                  func(uintptr, uintptr, uint32, uint32) int32
	labelKey                                   func(uintptr, uint32, uint32)
	predefined                                 func(muda.PredefinedMenuItemType)
	popup                                      func(uintptr, uintptr, dpi.Position) bool
	send                                       func(muda.MenuEvent)
}

func (b *Backend) DispatchOnMainThread(fn func()) { b.idle(func() bool { fn(); return false }) }
func (b *Backend) AppName() (string, bool)        { return "", false }

// A shell owns one GTK reference and its ordered occurrences. An item can
// appear twice in the same shell. The last Menu owner destroys all bars.
// Windows are borrowed up to their destroy signal.
type container struct {
	b       *Backend
	shells  []*shell
	context *shell
	group   uintptr
}
type shell struct {
	owner                      *container
	ptr, group, window, signal uintptr
	rows                       []*instance
}
type item struct {
	container
	instances []*instance
	syncing   bool
}
type instance struct {
	parent                         *shell
	item                           *item
	ptr, signal, box, label, image uintptr
	sub                            *shell
	group                          uintptr
	key                            shortcut
	action                         muda.MenuItemAction
	pre                            muda.PredefinedMenuItemType
}

func (b *Backend) NewMenu() (muda.PlatformMenu, error) { return &container{b: b}, nil }
func (b *Backend) NewMenuItem(muda.MenuItemAction) muda.PlatformMenuItem {
	return &item{container: container{b: b}}
}
func (b *Backend) NewSubmenu(a muda.MenuItemAction) (muda.PlatformMenuItem, error) {
	return b.NewMenuItem(a), nil
}

func (c *container) newShell(window, group uintptr) *shell {
	create := c.b.menu
	if window != 0 {
		create = c.b.bar
	}
	s := &shell{owner: c, ptr: c.b.sink(create()), group: group, window: window}
	c.shells = append(c.shells, s)
	return s
}
func (s *shell) close() {
	if s.ptr == 0 {
		return
	}
	p := s.ptr
	s.ptr = 0
	c := s.owner
	b := c.b
	c.shells = slices.DeleteFunc(c.shells, func(x *shell) bool { return x == s })
	if c.context == s {
		c.context = nil
	}
	if s.window != 0 {
		b.disconnect(s.window, s.signal)
		b.removeGroup(s.window, s.group)
	}
	for _, r := range s.rows {
		r.close()
	}
	s.rows = nil
	b.destroy(p)
	b.unref(p)
}
func (c *container) Destroy(_ []muda.MenuItemKind) {
	for len(c.shells) > 0 {
		c.shells[0].close()
	}
}
func (c *container) Close() {
	c.Destroy(nil)
	if c.group != 0 {
		c.b.unref(c.group)
		c.group = 0
	}
}
func (c *container) Attach(k muda.MenuItemKind, op muda.AddOp) error {
	var done []*instance
	for _, s := range slices.Clone(c.shells) {
		pos := len(s.rows)
		if op.Kind == muda.AddOpInsert {
			pos = op.Position
		}
		r, err := s.attach(k, pos)
		if err != nil {
			for _, v := range done {
				v.parent.remove(slices.Index(v.parent.rows, v))
			}
			return err
		}
		done = append(done, r)
	}
	return nil
}
func (c *container) RemoveAt(pos int, _ muda.MenuItemKind) {
	for _, s := range slices.Clone(c.shells) {
		s.remove(pos)
	}
}
func (s *shell) remove(pos int) {
	if pos < 0 || pos >= len(s.rows) {
		return
	}
	v := s.rows[pos]
	s.rows = slices.Delete(s.rows, pos, pos+1)
	v.close()
}
func (s *shell) populate(items []muda.MenuItemKind) error {
	defer func() {
		for _, k := range items {
			k.Close()
		}
	}()
	for _, k := range items {
		if _, e := s.attach(k, len(s.rows)); e != nil {
			return e
		}
	}
	return nil
}
func (c *container) find(w uintptr) *shell {
	for _, s := range c.shells {
		if w != 0 && s.window == w {
			return s
		}
	}
	return nil
}
func with(cm muda.ContextMenu, fn func(*container) error) error {
	owner, ok := cm.(interface {
		WithPlatformMut(func(muda.PlatformContainer)) error
	})
	if !ok {
		return muda.ErrClosed
	}
	var result error
	err := owner.WithPlatformMut(func(v muda.PlatformContainer) {
		switch t := v.(type) {
		case *container:
			result = fn(t)
		case *item:
			result = fn(&t.container)
		default:
			result = muda.ErrUnsupportedGtkContainer
		}
	})
	if err != nil {
		return err
	}
	return result
}
func InitForWindow(m *muda.Menu, w, parent uintptr) error {
	return with(m, func(c *container) error {
		if w == 0 {
			return muda.ErrUnsupportedGtkContainer
		}
		if c.find(w) != nil {
			return muda.ErrAlreadyInitialized
		}
		b := c.b
		if c.group == 0 {
			c.group = b.group()
		}
		s := c.newShell(w, c.group)
		b.addGroup(w, c.group)
		s.signal = b.connect(w, "destroy", func(uintptr) { s.close() })
		if err := s.populate(m.Items()); err != nil {
			s.close()
			return err
		}
		if err := b.mount(w, parent, s.ptr); err != nil {
			s.close()
			return err
		}
		b.show(s.ptr)
		return nil
	})
}
func RemoveForWindow(m *muda.Menu, w uintptr) error {
	return with(m, func(c *container) error {
		s := c.find(w)
		if s == nil {
			return muda.ErrNotInitialized
		}
		s.close()
		return nil
	})
}
func SetVisible(m *muda.Menu, w uintptr, v bool) error {
	return with(m, func(c *container) error {
		s := c.find(w)
		if s == nil {
			return muda.ErrNotInitialized
		}
		if v {
			c.b.showAll(s.ptr)
		} else {
			c.b.hide(s.ptr)
		}
		return nil
	})
}

// Menubar returns a borrow valid until window destruction, removal or the last Menu.Close.
func Menubar(m *muda.Menu, w uintptr) (ptr uintptr) {
	_ = m.WithPlatform(func(p muda.PlatformContainer) {
		if c, ok := p.(*container); ok {
			if s := c.find(w); s != nil {
				ptr = s.ptr
			}
		}
	})
	return
}
func Visible(m *muda.Menu, w uintptr) (v bool) {
	_ = m.WithPlatform(func(p muda.PlatformContainer) {
		if c, ok := p.(*container); ok {
			if s := c.find(w); s != nil {
				v = c.b.visible(s.ptr) != 0
			}
		}
	})
	return
}

// Context returns the menu widget borrowed from cm. Keep a clone of cm for
// every native use beyond the call, including nested popup iteration.
func Context(cm muda.ContextMenu) (ptr uintptr, err error) {
	err = with(cm, func(c *container) error {
		if c.context == nil {
			s := c.newShell(0, c.group)
			if e := s.populate(cm.Items()); e != nil {
				s.close()
				return e
			}
			c.context = s
		}
		ptr = c.context.ptr
		return nil
	})
	return
}
func ShowContext(cm muda.ContextMenu, widget uintptr, pos dpi.Position) (bool, error) {
	keep := cm.CloneContextMenu()
	if keep == nil {
		return false, muda.ErrClosed
	}
	defer keep.Close()
	p, e := Context(keep)
	if e != nil {
		return false, e
	}
	var selected bool
	e = with(keep, func(c *container) error { selected = c.b.popup(p, widget, pos); return nil })
	return selected, e
}

func (r *instance) close() {
	if r.ptr == 0 {
		return
	}
	b := r.item.b
	p := r.ptr
	r.item.instances = slices.DeleteFunc(r.item.instances, func(x *instance) bool { return x == r })
	if r.signal != 0 {
		b.disconnect(p, r.signal)
	}
	r.register(shortcut{})
	r.ptr = 0
	if r.sub != nil {
		r.sub.close()
	}
	b.destroy(p)
	b.unref(p)
	r.pre.Close()
}
func (r *instance) register(k shortcut) {
	b := r.item.b
	g := r.group
	if g != 0 {
		if r.key.key != 0 {
			b.removeKey(r.ptr, g, r.key.key, r.key.mods)
		}
		if k.key != 0 {
			b.addKey(r.ptr, "activate", g, k.key, k.mods, 1)
		}
	}
	r.key = k
}
func (i *item) Text() (string, bool) {
	for _, r := range i.instances {
		if r.box != 0 || r.pre.Kind == muda.PredefinedSeparator && r.action.Kind == muda.MenuItemActionPredefined {
			return "", false
		}
		return FromGTK(i.b.getLabel(r.ptr)), true
	}
	return "", false
}
func (i *item) SetText(s string, _ *muda.MenuAccelerator) {
	for _, r := range i.instances {
		// muda calls gtk_menu_item_set_label even for a box child. GTK
		// leaves the visible submenu or icon label unchanged in that case.
		i.b.label(r.ptr, ToGTK(s))
	}
}
func (i *item) SetStyledText(s string, _ []muda.StyledTextPart, a *muda.MenuAccelerator) {
	i.SetText(s, a)
}
func (i *item) IsEnabled() (bool, bool) {
	for _, r := range i.instances {
		return i.b.enabled(r.ptr) != 0, true
	}
	return false, false
}
func flag(v bool) int32 {
	if v {
		return 1
	}
	return 0
}
func (i *item) SetEnabled(v bool) {
	for _, r := range i.instances {
		i.b.enable(r.ptr, flag(v))
	}
}
func (i *item) SetAccelerator(_ string, a *muda.MenuAccelerator) error {
	k, e := i.b.accelerator(a)
	if e != nil {
		return e
	}
	for _, r := range i.instances {
		r.register(k)
	}
	return nil
}
func (i *item) IsChecked() (bool, bool) {
	for _, r := range i.instances {
		return i.b.checked(r.ptr) != 0, true
	}
	return false, false
}
func (i *item) SetChecked(v bool) {
	i.syncing = true
	defer func() { i.syncing = false }()
	for _, r := range i.instances {
		i.b.check(r.ptr, flag(v))
	}
}
func (i *item) SetIcon(icon *muda.IconType) error {
	if len(i.instances) == 0 {
		return nil
	}
	pix, err := i.b.iconImage(icon)
	if err != nil {
		return err
	}
	if pix != 0 {
		defer i.b.unref(pix)
	}
	for _, r := range i.instances {
		i.b.image(r, icon, pix)
	}
	return nil
}
func (r *instance) activate(uintptr) {
	i := r.item
	if i.syncing || r.ptr == 0 {
		return
	}
	a := r.action
	switch a.Kind {
	case muda.MenuItemActionToggle:
		v := i.b.checked(r.ptr) != 0
		if cell, ok := a.CheckState.Upgrade(); ok {
			cell.Mut(func(s *muda.CheckMenuItemState) { s.Checked = v })
			cell.Close()
		}
		i.SetChecked(v)
	case muda.MenuItemActionPredefined:
		p := r.pre.Clone()
		defer p.Close()
		i.b.predefined(p)
		return
	}
	i.b.send(muda.MenuEvent{Id: a.ID})
}

var edit = map[muda.PredefinedKind]string{muda.PredefinedCopy: "ctrl+c", muda.PredefinedCut: "ctrl+X", muda.PredefinedPaste: "ctrl+v", muda.PredefinedSelectAll: "ctrl+a"}

func (s *shell) attach(k muda.MenuItemKind, pos int) (*instance, error) {
	ref := k.Platform()
	defer ref.Close()
	i, ok := ref.Item().(*item)
	if !ok || i.b != s.owner.b {
		return nil, errors.New("GTK menu backend mismatch")
	}
	b := i.b
	a := k.PlatformAttachArgs()
	defer a.Close()
	// Top-level popups can predate the first window. Capture the current
	// group per attachment. Older rows retain their original registration.
	group := s.group
	if s.owner.context == s {
		group = s.owner.group
	}
	r := &instance{item: i, parent: s, group: group, action: k.ClickAction()}
	_, sub := k.(muda.MenuItemKindSubmenu)
	_, withIcon := k.(muda.MenuItemKindIcon)
	toggle := r.action.Kind == muda.MenuItemActionToggle
	sep := false
	signal := "activate"
	if sub {
		signal = ""
	}
	if toggle {
		signal = "toggled"
	}
	if r.action.Kind == muda.MenuItemActionPredefined {
		cell, ok := r.action.Predef.Upgrade()
		if !ok {
			return nil, muda.ErrClosed
		}
		cell.Read(func(v *muda.PredefinedMenuItemState) { r.pre = v.PredefinedItemType.Clone() })
		cell.Close()
		sep = r.pre.Kind == muda.PredefinedSeparator
		a.Enabled = sep || edit[r.pre.Kind] != "" || r.pre.Kind == muda.PredefinedAbout
		if !a.Enabled || sep {
			signal = ""
		}
	}
	key, e := b.accelerator(a.Accelerator)
	if e != nil {
		r.pre.Close()
		return nil, e
	}
	r.ptr = b.sink(b.create(r, ToGTK(a.Text), toggle, sep, sub || withIcon))
	b.enable(r.ptr, flag(a.Enabled))
	if toggle {
		b.check(r.ptr, flag(a.Checked))
	}
	if sub || withIcon {
		pix, e := b.iconImage(a.Icon)
		if e != nil {
			r.close()
			return nil, e
		}
		b.image(r, a.Icon, pix)
		if pix != 0 {
			b.unref(pix)
		}
	}
	if edit[r.pre.Kind] != "" {
		b.labelKey(r.ptr, key.key, key.mods)
	} else if !sep {
		r.register(key)
	}
	if sub {
		r.sub = i.newShell(0, group)
		b.submenu(r.ptr, r.sub.ptr)
		if e := r.sub.populate(k.Items()); e != nil {
			r.close()
			return nil, e
		}
	}
	if signal != "" {
		r.signal = b.connect(r.ptr, signal, r.activate)
	}
	i.instances = append(i.instances, r)
	s.rows = slices.Insert(s.rows, pos, r)
	b.insert(s.ptr, r.ptr, int32(pos))
	b.show(r.ptr)
	return r, nil
}
