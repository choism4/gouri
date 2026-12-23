// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/snapshot.rs.
//
// A snapshot shares the state of its item and does not depend on the item otherwise. Every function
// here may be called from any goroutine. What a snapshot owns is released through DispatchOnMainThread:
// the native item, as upstream does with UnsafeSend, and also the state, whose icon upstream drops on
// whatever thread drops the snapshot.

package muda

import "log/slog"

// MenuChangeEvent is a notification emitted after a menu or menu item changes.
type MenuChangeEvent struct{}

var menuChangeCh = make(chan MenuChangeEvent, 1)

// MenuChangeEventReceiver returns the process-wide menu change event channel
// (bounded capacity 1, matching upstream crossbeam_channel::bounded(1)).
func MenuChangeEventReceiver() <-chan MenuChangeEvent {
	return menuChangeCh
}

func sendMenuChangeEvent() {
	select {
	case menuChangeCh <- MenuChangeEvent{}:
	default:
	}
}

// snapshotSource is MenuSnapshotSource.
type snapshotSource interface {
	items() []MenuItemKindSnapshot
	clone() snapshotSource
	close()
}

type menuSnapshotSource struct{ state StateCell[MenuState] }

func (s menuSnapshotSource) items() (out []MenuItemKindSnapshot) {
	s.state.Read(func(st *MenuState) { out = snapshotChildren(st.Children) })
	return out
}
func (s menuSnapshotSource) clone() snapshotSource { return menuSnapshotSource{s.state.Clone()} }
func (s menuSnapshotSource) close()                { s.state.Close() }

type submenuSnapshotSource struct{ state StateCell[SubmenuState] }

func (s submenuSnapshotSource) items() (out []MenuItemKindSnapshot) {
	s.state.Read(func(st *SubmenuState) { out = snapshotChildren(st.Children) })
	return out
}
func (s submenuSnapshotSource) clone() snapshotSource { return submenuSnapshotSource{s.state.Clone()} }
func (s submenuSnapshotSource) close()                { s.state.Close() }

// snapshotChildren runs under the lock of the state that children belongs to. That keeps the children
// alive, so none of them can lose its last owner on this goroutine.
func snapshotChildren(children []MenuItemKind) []MenuItemKindSnapshot {
	out := make([]MenuItemKindSnapshot, len(children))
	for i, child := range children {
		out[i] = child.Snapshot()
	}
	return out
}

// MenuSnapshotHandle is a view of a live menu for any goroutine. Close it when done.
type MenuSnapshotHandle struct {
	source snapshotSource
}

// Items returns snapshots of the current items, each to be closed. A menu whose last owner is gone has
// no items.
func (h MenuSnapshotHandle) Items() []MenuItemKindSnapshot {
	if h.source == nil {
		return nil
	}
	return h.source.items()
}

// Clone returns another owner of the same view.
func (h MenuSnapshotHandle) Clone() MenuSnapshotHandle {
	if h.source == nil {
		return MenuSnapshotHandle{}
	}
	return MenuSnapshotHandle{source: h.source.clone()}
}

// Close gives up this owner.
func (h MenuSnapshotHandle) Close() {
	if h.source != nil {
		h.source.close()
	}
}

// SnapshotActivation is the activate callback of a snapshot. Clone it to keep it longer than the
// snapshot.
type SnapshotActivation struct {
	ref *owner[activation]
}

type activation struct {
	id MenuId
	// state, platform and dispatch are set for a check item.
	state    StateCell[CheckMenuItemState]
	platform PlatformItemRef
	dispatch func(func())
}

func newActivation(a activation) SnapshotActivation {
	return SnapshotActivation{ref: newOwner(a, func(a *activation) {
		a.state.Close()
		a.platform.Close()
	})}
}

// Invoke does what a click on the item does: it toggles a check item and sends the MenuEvent. It works as
// long as this owner is open, also when the item itself is gone.
func (a SnapshotActivation) Invoke() {
	a.ref.with(func(a *activation) {
		if a.dispatch != nil {
			a.toggle()
		}
		SendMenuEvent(MenuEvent{Id: a.id})
	})
}

func (a *activation) toggle() {
	a.state.Mut(func(s *CheckMenuItemState) { s.Checked = !s.Checked })
	// The queued function has owners of its own, since the snapshot may be closed before it runs.
	state, platform := a.state.Clone(), a.platform.Clone()
	a.dispatch(func() {
		defer platform.Close()
		defer state.Close()
		err := platform.WithMut(func(item PlatformMenuItem) {
			var checked bool
			state.Read(func(s *CheckMenuItemState) { checked = s.Checked })
			item.SetChecked(checked)
		})
		if err != nil {
			// Upstream panics. Taken back, so that the state is what the native item shows.
			state.Mut(func(s *CheckMenuItemState) { s.Checked = !s.Checked })
			slog.Error("muda: a check item was activated while it was being changed", "error", err)
		}
	})
}

// Clone returns another owner of the same callback.
func (a SnapshotActivation) Clone() SnapshotActivation { return SnapshotActivation{ref: a.ref.clone()} }

// Close gives up this owner.
func (a SnapshotActivation) Close() { a.ref.close() }

// SnapshotIconKind identifies the variant held by SnapshotIcon.
type SnapshotIconKind int

const (
	// SnapshotIconKindRgba holds raw 32bpp RGBA pixel data.
	SnapshotIconKindRgba SnapshotIconKind = iota
	// SnapshotIconKindNative holds a platform-native icon value.
	SnapshotIconKindNative
)

// SnapshotIcon is an icon value that can be read from a menu snapshot on any
// goroutine.
type SnapshotIcon struct {
	Kind   SnapshotIconKind
	RGBA   []byte
	Width  uint32
	Height uint32
	Native NativeIconValue
}

func snapshotIconFromIconType(icon *IconType) *SnapshotIcon {
	if icon == nil {
		return nil
	}
	if icon.Custom != nil {
		rgba, ok := icon.Custom.RGBA()
		if !ok {
			return nil
		}
		return &SnapshotIcon{
			Kind:   SnapshotIconKindRgba,
			RGBA:   rgba.RGBA,
			Width:  rgba.Width,
			Height: rgba.Height,
		}
	}
	if icon.Native != nil {
		return &SnapshotIcon{
			Kind:   SnapshotIconKindNative,
			Native: *icon.Native,
		}
	}
	return nil
}

// MenuItemKindSnapshot is a snapshot of any item: a MenuItemSnapshot, SubmenuSnapshot,
// PredefinedMenuItemSnapshot, CheckMenuItemSnapshot or IconMenuItemSnapshot. Close it when done.
type MenuItemKindSnapshot interface {
	// CloneKind returns another owner of the same snapshot.
	CloneKind() MenuItemKindSnapshot
	Close()

	isMenuItemKindSnapshot()
}

// MenuItemSnapshot is a view of a live menu item.
type MenuItemSnapshot struct {
	state StateCell[MenuItemState]
	// Activate belongs to the snapshot and is closed with it.
	Activate SnapshotActivation
}

func (MenuItemSnapshot) isMenuItemKindSnapshot() {}

// Clone returns another owner of the same snapshot.
func (s MenuItemSnapshot) Clone() MenuItemSnapshot {
	return MenuItemSnapshot{state: s.state.Clone(), Activate: s.Activate.Clone()}
}

// CloneKind implements MenuItemKindSnapshot.
func (s MenuItemSnapshot) CloneKind() MenuItemKindSnapshot { return s.Clone() }

// Close gives up this owner.
func (s MenuItemSnapshot) Close() {
	s.state.Close()
	s.Activate.Close()
}

// Text returns the text of the menu item.
func (s MenuItemSnapshot) Text() (out string) {
	s.state.Read(func(st *MenuItemState) { out = st.Text })
	return out
}

// IsEnabled reports whether the menu item is enabled.
func (s MenuItemSnapshot) IsEnabled() (out bool) {
	s.state.Read(func(st *MenuItemState) { out = st.Enabled })
	return out
}

// SubmenuSnapshot is a view of a live submenu.
type SubmenuSnapshot struct {
	state StateCell[SubmenuState]
}

func (SubmenuSnapshot) isMenuItemKindSnapshot() {}

// Clone returns another owner of the same snapshot.
func (s SubmenuSnapshot) Clone() SubmenuSnapshot {
	return SubmenuSnapshot{state: s.state.Clone()}
}

// CloneKind implements MenuItemKindSnapshot.
func (s SubmenuSnapshot) CloneKind() MenuItemKindSnapshot { return s.Clone() }

// Close gives up this owner.
func (s SubmenuSnapshot) Close() {
	s.state.Close()
}

// Text returns the text of the submenu.
func (s SubmenuSnapshot) Text() (out string) {
	s.state.Read(func(st *SubmenuState) { out = st.Text })
	return out
}

// IsEnabled reports whether the submenu is enabled.
func (s SubmenuSnapshot) IsEnabled() (out bool) {
	s.state.Read(func(st *SubmenuState) { out = st.Enabled })
	return out
}

// Icon returns a copy of the icon, or nil if there is none that a snapshot can show.
func (s SubmenuSnapshot) Icon() (out *SnapshotIcon) {
	s.state.Read(func(st *SubmenuState) { out = snapshotIconFromIconType(st.Icon) })
	return out
}

// Items returns snapshots of the current items, each to be closed.
func (s SubmenuSnapshot) Items() (out []MenuItemKindSnapshot) {
	s.state.Read(func(st *SubmenuState) { out = snapshotChildren(st.Children) })
	return out
}

// PredefinedMenuItemSnapshot is a view of a live predefined menu item.
type PredefinedMenuItemSnapshot struct {
	state StateCell[PredefinedMenuItemState]
}

func (PredefinedMenuItemSnapshot) isMenuItemKindSnapshot() {}

// Clone returns another owner of the same snapshot.
func (s PredefinedMenuItemSnapshot) Clone() PredefinedMenuItemSnapshot {
	return PredefinedMenuItemSnapshot{state: s.state.Clone()}
}

// CloneKind implements MenuItemKindSnapshot.
func (s PredefinedMenuItemSnapshot) CloneKind() MenuItemKindSnapshot { return s.Clone() }

// Close gives up this owner.
func (s PredefinedMenuItemSnapshot) Close() {
	s.state.Close()
}

// Text returns the text of the predefined menu item.
func (s PredefinedMenuItemSnapshot) Text() (out string) {
	s.state.Read(func(st *PredefinedMenuItemState) { out = st.Text })
	return out
}

// IsEnabled reports whether the predefined menu item is enabled.
func (s PredefinedMenuItemSnapshot) IsEnabled() (out bool) {
	s.state.Read(func(st *PredefinedMenuItemState) { out = st.Enabled })
	return out
}

// IsSeparator reports whether this item is a separator.
func (s PredefinedMenuItemSnapshot) IsSeparator() (out bool) {
	s.state.Read(func(st *PredefinedMenuItemState) { out = st.PredefinedItemType.Kind == PredefinedSeparator })
	return out
}

// CheckMenuItemSnapshot is a view of a live check menu item.
type CheckMenuItemSnapshot struct {
	state StateCell[CheckMenuItemState]
	// Activate belongs to the snapshot and is closed with it.
	Activate SnapshotActivation
}

func (CheckMenuItemSnapshot) isMenuItemKindSnapshot() {}

// Clone returns another owner of the same snapshot.
func (s CheckMenuItemSnapshot) Clone() CheckMenuItemSnapshot {
	return CheckMenuItemSnapshot{state: s.state.Clone(), Activate: s.Activate.Clone()}
}

// CloneKind implements MenuItemKindSnapshot.
func (s CheckMenuItemSnapshot) CloneKind() MenuItemKindSnapshot { return s.Clone() }

// Close gives up this owner.
func (s CheckMenuItemSnapshot) Close() {
	s.state.Close()
	s.Activate.Close()
}

// Text returns the text of the check menu item.
func (s CheckMenuItemSnapshot) Text() (out string) {
	s.state.Read(func(st *CheckMenuItemState) { out = st.Text })
	return out
}

// IsEnabled reports whether the check menu item is enabled.
func (s CheckMenuItemSnapshot) IsEnabled() (out bool) {
	s.state.Read(func(st *CheckMenuItemState) { out = st.Enabled })
	return out
}

// IsChecked reports whether the check menu item is checked.
func (s CheckMenuItemSnapshot) IsChecked() (out bool) {
	s.state.Read(func(st *CheckMenuItemState) { out = st.Checked })
	return out
}

// IconMenuItemSnapshot is a view of a live icon menu item.
type IconMenuItemSnapshot struct {
	state StateCell[IconMenuItemState]
	// Activate belongs to the snapshot and is closed with it.
	Activate SnapshotActivation
}

func (IconMenuItemSnapshot) isMenuItemKindSnapshot() {}

// Clone returns another owner of the same snapshot.
func (s IconMenuItemSnapshot) Clone() IconMenuItemSnapshot {
	return IconMenuItemSnapshot{state: s.state.Clone(), Activate: s.Activate.Clone()}
}

// CloneKind implements MenuItemKindSnapshot.
func (s IconMenuItemSnapshot) CloneKind() MenuItemKindSnapshot { return s.Clone() }

// Close gives up this owner.
func (s IconMenuItemSnapshot) Close() {
	s.state.Close()
	s.Activate.Close()
}

// Text returns the text of the icon menu item.
func (s IconMenuItemSnapshot) Text() (out string) {
	s.state.Read(func(st *IconMenuItemState) { out = st.Text })
	return out
}

// IsEnabled reports whether the icon menu item is enabled.
func (s IconMenuItemSnapshot) IsEnabled() (out bool) {
	s.state.Read(func(st *IconMenuItemState) { out = st.Enabled })
	return out
}

// Icon returns a copy of the icon, or nil if there is none that a snapshot can show.
func (s IconMenuItemSnapshot) Icon() (out *SnapshotIcon) {
	s.state.Read(func(st *IconMenuItemState) { out = snapshotIconFromIconType(st.Icon) })
	return out
}

func snapshotFromNormal(handle *MenuItem) MenuItemKindSnapshot {
	var out MenuItemSnapshot
	handle.handle().with(func(i *item[MenuItemState]) {
		out = MenuItemSnapshot{
			state:    i.state.cloneVia(i.dispatch),
			Activate: newActivation(activation{id: i.id}),
		}
	})
	return out
}

func snapshotFromSubmenu(handle *Submenu) MenuItemKindSnapshot {
	var out SubmenuSnapshot
	handle.handle().with(func(i *item[SubmenuState]) {
		out = SubmenuSnapshot{
			state: i.state.cloneVia(i.dispatch),
		}
	})
	return out
}

func snapshotFromPredefined(handle *PredefinedMenuItem) MenuItemKindSnapshot {
	var out PredefinedMenuItemSnapshot
	handle.handle().with(func(i *item[PredefinedMenuItemState]) {
		out = PredefinedMenuItemSnapshot{
			state: i.state.cloneVia(i.dispatch),
		}
	})
	return out
}

func snapshotFromCheck(handle *CheckMenuItem) MenuItemKindSnapshot {
	var out CheckMenuItemSnapshot
	handle.handle().with(func(i *item[CheckMenuItemState]) {
		out = CheckMenuItemSnapshot{
			state: i.state.cloneVia(i.dispatch),
			Activate: newActivation(activation{
				id:       i.id,
				state:    i.state.cloneVia(i.dispatch),
				platform: i.platform.cloneVia(i.dispatch),
				dispatch: i.dispatch,
			}),
		}
	})
	return out
}

func snapshotFromIcon(handle *IconMenuItem) MenuItemKindSnapshot {
	var out IconMenuItemSnapshot
	handle.handle().with(func(i *item[IconMenuItemState]) {
		out = IconMenuItemSnapshot{
			state:    i.state.cloneVia(i.dispatch),
			Activate: newActivation(activation{id: i.id}),
		}
	})
	return out
}
