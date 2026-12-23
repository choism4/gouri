// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/mod.rs, and the signatures the shared code expects
// of each src/platform_impl/<platform>/mod.rs.

package muda

import "slices"

// PlatformBackend makes the native side of menus and items. All of its results are used on the
// owner thread only, the one that made them; the shared code calls DispatchOnMainThread from any
// goroutine.
type PlatformBackend interface {
	// NewMenu and NewSubmenu return an error where upstream panics, which it does on macOS off the main
	// thread. No error does not mean that every system call worked: on Windows upstream goes on with a
	// menu that has no handle.
	NewMenu() (PlatformMenu, error)
	NewMenuItem(action MenuItemAction) PlatformMenuItem
	NewSubmenu(action MenuItemAction) (PlatformMenuItem, error)
	// AppName returns the name of the running application. Only used on macOS, for About, Hide and Quit.
	AppName() (string, bool)
	// DispatchOnMainThread runs fn on the owner thread, now or later. A fn it cannot run any more
	// is dropped, and with it what fn would have closed, as upstream leaks it.
	DispatchOnMainThread(fn func())
}

// PlatformContainer is what a menu and a submenu have in common.
//
// The items passed in are borrowed for the call. What a backend keeps, it clones: MenuItemKind for
// an item with its children, PlatformItemRef for the native item alone. An error from Attach means
// that nothing was attached. While Attach or RemoveAt runs, the container, the item and everything in the
// item are borrowed with borrow_mut: their setters, changes of their children and their WithPlatform fail
// with ErrBusy. So a backend can make a native copy of the item without looking for changes afterwards.
type PlatformContainer interface {
	Attach(item MenuItemKind, op AddOp) error
	RemoveAt(position int, item MenuItemKind)
	// Destroy runs when the last owner is gone, before the children are closed. Upstream only has it
	// on macOS and GTK. The Windows and the no-GTK backends leave it empty.
	Destroy(children []MenuItemKind)
}

// PlatformMenu is platform_impl::PlatformMenu.
type PlatformMenu interface {
	PlatformContainer
	// Close is Drop.
	Close()
}

// PlatformMenuItem is platform_impl::PlatformMenuItem. Arguments are borrowed for the call. During a setter
// the item is borrowed with borrow_mut, so no other setter comes in between, and no copy is added.
type PlatformMenuItem interface {
	PlatformContainer
	// Text, IsEnabled and IsChecked return false if there is no native item to ask.
	Text() (string, bool)
	SetText(text string, accelerator *MenuAccelerator)
	SetStyledText(text string, parts []StyledTextPart, accelerator *MenuAccelerator)
	IsEnabled() (bool, bool)
	SetEnabled(enabled bool)
	SetAccelerator(text string, accelerator *MenuAccelerator) error
	IsChecked() (bool, bool)
	SetChecked(checked bool)
	// SetIcon returns an error where upstream panics, for an icon the system cannot use. Every native item
	// then has to keep the icon it has.
	SetIcon(icon *IconType) error
	// Close is Drop.
	Close()
}

// PlatformItemRef is an owner of a native item, upstream's Rc<RefCell<PlatformMenuItem>>. A native
// item can outlive the MenuItem it belongs to: its parent, a native callback or a queued action may
// hold one of these.
type PlatformItemRef struct {
	ref *owner[PlatformMenuItem]
}

func newPlatformItemRef(item PlatformMenuItem) PlatformItemRef {
	return PlatformItemRef{ref: newOwner(item, func(i *PlatformMenuItem) { (*i).Close() })}
}

// Item returns the native item, or nil if this owner is closed. It is valid until then.
func (r PlatformItemRef) Item() PlatformMenuItem {
	var item PlatformMenuItem
	r.ref.with(func(i *PlatformMenuItem) { item = *i })
	return item
}

// Clone returns another owner of the same native item.
func (r PlatformItemRef) Clone() PlatformItemRef { return PlatformItemRef{ref: r.ref.clone()} }

// cloneVia is Clone for an owner that other goroutines may close; see UnsafeSend in src/snapshot.rs.
func (r PlatformItemRef) cloneVia(dispatch func(func())) PlatformItemRef {
	return PlatformItemRef{ref: r.ref.cloneVia(dispatch)}
}

// Close gives up this owner.
func (r PlatformItemRef) Close() { r.ref.close() }

// WithMut calls fn inside of borrow_mut, which every setter of the item takes too. It returns ErrBusy
// where upstream panics, and ErrClosed if this owner is closed. A backend changes the item only in here,
// apart from the calls that the shared code makes, which are inside already.
func (r PlatformItemRef) WithMut(fn func(PlatformMenuItem)) error {
	err := ErrClosed
	r.ref.with(func(i *PlatformMenuItem) {
		err = during(r.ref.shared.cell.borrowMut, func() error {
			fn(*i)
			return nil
		})
	})
	return err
}

// item is what the handles of one menu item share. State and native item each have one owner here;
// others may hold more.
type item[S any] struct {
	id       MenuId
	state    StateCell[S]
	platform PlatformItemRef
	dispatch func(func())
}

// change calls fn inside of platform.borrow_mut() for a setter, which is done in full or not at all:
// upstream panics if the item is borrowed.
func change[S any](ref *owner[item[S]], fn func(*item[S], PlatformMenuItem) error) error {
	err := ErrClosed
	ref.with(func(i *item[S]) {
		var failed error
		if err = i.platform.WithMut(func(p PlatformMenuItem) { failed = fn(i, p) }); err == nil {
			err = failed
		}
	})
	return err
}

// newItem returns the first handle.
func newItem[S any](backend PlatformBackend, id MenuId, state StateCell[S], platform PlatformMenuItem, drop func(*item[S])) *owner[item[S]] {
	return newOwner(item[S]{
		id:       id,
		state:    state,
		platform: newPlatformItemRef(platform),
		dispatch: backend.DispatchOnMainThread,
	}, drop)
}

// dropItem drops the fields in the order of upstream.
func dropItem[S any](i *item[S]) {
	i.state.Close()
	i.platform.Close()
}

// itemID works on a closed handle too, because the id never changes.
func itemID[S any](ref *owner[item[S]]) MenuId {
	if ref == nil {
		return MenuId{}
	}
	return ref.shared.value.id
}

func platformOf[S any](ref *owner[item[S]]) PlatformItemRef {
	var out PlatformItemRef
	ref.with(func(i *item[S]) { out = i.platform.Clone() })
	return out
}

// PlatformAttachArgs is what a backend needs to know about an item to create it natively. It is a
// copy: it does not change with the item. Close it, because it owns its icon.
type PlatformAttachArgs struct {
	Text        string
	Enabled     bool
	Checked     bool
	Accelerator *MenuAccelerator
	Icon        *IconType
	// StyledText is nil if the item has no styled text, and empty if it has styled text without parts.
	// Upstream only has it on macOS.
	StyledText []StyledTextPart
}

// Close gives up the icon.
func (a PlatformAttachArgs) Close() { a.Icon.Close() }

func (m *MenuItem) platformAttachArgs() (args PlatformAttachArgs) {
	m.handle().with(func(i *item[MenuItemState]) {
		i.state.Read(func(s *MenuItemState) {
			args = PlatformAttachArgs{
				Text:        s.Text,
				Enabled:     s.Enabled,
				Accelerator: s.Accelerator.Clone(),
				StyledText:  slices.Clone(s.StyledText),
			}
		})
	})
	return args
}

func (s *Submenu) platformAttachArgs() (args PlatformAttachArgs) {
	s.handle().with(func(i *item[SubmenuState]) {
		i.state.Read(func(s *SubmenuState) {
			args = PlatformAttachArgs{
				Text:       s.Text,
				Enabled:    s.Enabled,
				Icon:       s.Icon.Clone(),
				StyledText: slices.Clone(s.StyledText),
			}
		})
	})
	return args
}

func (p *PredefinedMenuItem) platformAttachArgs() (args PlatformAttachArgs) {
	p.handle().with(func(i *item[PredefinedMenuItemState]) {
		i.state.Read(func(s *PredefinedMenuItemState) {
			args = PlatformAttachArgs{
				Text:        s.Text,
				Enabled:     s.Enabled,
				Accelerator: s.PredefinedItemType.Accelerator(s.OS),
			}
		})
	})
	return args
}

func (c *CheckMenuItem) platformAttachArgs() (args PlatformAttachArgs) {
	c.handle().with(func(i *item[CheckMenuItemState]) {
		i.state.Read(func(s *CheckMenuItemState) {
			args = PlatformAttachArgs{
				Text:        s.Text,
				Enabled:     s.Enabled,
				Checked:     s.Checked,
				Accelerator: s.Accelerator.Clone(),
				StyledText:  slices.Clone(s.StyledText),
			}
		})
	})
	return args
}

func (m *IconMenuItem) platformAttachArgs() (args PlatformAttachArgs) {
	m.handle().with(func(i *item[IconMenuItemState]) {
		i.state.Read(func(s *IconMenuItemState) {
			args = PlatformAttachArgs{
				Text:        s.Text,
				Enabled:     s.Enabled,
				Accelerator: s.Accelerator.Clone(),
				Icon:        s.Icon.Clone(),
				StyledText:  slices.Clone(s.StyledText),
			}
		})
	})
	return args
}

// Platform returns another owner of the native item, to be closed.
func (k MenuItemKindNormal) Platform() PlatformItemRef     { return platformOf(k.Item.handle()) }
func (k MenuItemKindSubmenu) Platform() PlatformItemRef    { return platformOf(k.Item.handle()) }
func (k MenuItemKindPredefined) Platform() PlatformItemRef { return platformOf(k.Item.handle()) }
func (k MenuItemKindCheck) Platform() PlatformItemRef      { return platformOf(k.Item.handle()) }
func (k MenuItemKindIcon) Platform() PlatformItemRef       { return platformOf(k.Item.handle()) }

// PlatformAttachArgs is platform_attach_args. The result has to be closed.
func (k MenuItemKindNormal) PlatformAttachArgs() PlatformAttachArgs {
	return k.Item.platformAttachArgs()
}
func (k MenuItemKindSubmenu) PlatformAttachArgs() PlatformAttachArgs {
	return k.Item.platformAttachArgs()
}
func (k MenuItemKindPredefined) PlatformAttachArgs() PlatformAttachArgs {
	return k.Item.platformAttachArgs()
}
func (k MenuItemKindCheck) PlatformAttachArgs() PlatformAttachArgs {
	return k.Item.platformAttachArgs()
}
func (k MenuItemKindIcon) PlatformAttachArgs() PlatformAttachArgs { return k.Item.platformAttachArgs() }

// ClickAction is click_action: what a click on the item does. The state in it is weak, so a native
// callback may keep it without keeping the item.
func (k MenuItemKindNormal) ClickAction() MenuItemAction {
	return MenuItemAction{Kind: MenuItemActionEmit, ID: k.ID()}
}
func (k MenuItemKindSubmenu) ClickAction() MenuItemAction {
	return MenuItemAction{Kind: MenuItemActionEmit, ID: k.ID()}
}
func (k MenuItemKindPredefined) ClickAction() MenuItemAction {
	action := MenuItemAction{Kind: MenuItemActionPredefined}
	k.Item.handle().with(func(i *item[PredefinedMenuItemState]) { action.Predef = i.state.Downgrade() })
	return action
}
func (k MenuItemKindCheck) ClickAction() MenuItemAction {
	action := MenuItemAction{Kind: MenuItemActionToggle, ID: k.ID()}
	k.Item.handle().with(func(i *item[CheckMenuItemState]) { action.CheckState = i.state.Downgrade() })
	return action
}
func (k MenuItemKindIcon) ClickAction() MenuItemAction {
	return MenuItemAction{Kind: MenuItemActionEmit, ID: k.ID()}
}

// Items returns the children of a submenu, each to be closed, and nothing for other items.
func (MenuItemKindNormal) Items() []MenuItemKind     { return nil }
func (k MenuItemKindSubmenu) Items() []MenuItemKind  { return k.Item.Items() }
func (MenuItemKindPredefined) Items() []MenuItemKind { return nil }
func (MenuItemKindCheck) Items() []MenuItemKind      { return nil }
func (MenuItemKindIcon) Items() []MenuItemKind       { return nil }
