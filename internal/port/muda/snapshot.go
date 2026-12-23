// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/snapshot.rs.
//
// Departures:
// - Rust's UnsafeMenuItemKind / UnsafeSend / UnsafeSendDrop are omitted because
//   Go StateCell is already mutex-backed and goroutine-safe.
// - CheckMenuItemSnapshot.Activate checks !ref.isDestroyed() before calling
//   platform.SetChecked inside the dispatched callback so activating a stale
//   snapshot after the final Close() does not touch a closed platform handle,
//   without leaking a strong reference count. DispatchOnMainThread must
//   serialize with Close() on the owning UI thread.

package muda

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

type menuSnapshotSource interface {
	items() []MenuItemKindSnapshot
}

type menuSnapshotSourceMenu struct {
	state StateCell[MenuState]
}

func (s menuSnapshotSourceMenu) items() []MenuItemKindSnapshot {
	var out []MenuItemKindSnapshot
	s.state.Read(func(st *MenuState) {
		out = make([]MenuItemKindSnapshot, len(st.Children))
		for i, c := range st.Children {
			out[i] = c.Snapshot()
		}
	})
	return out
}

type menuSnapshotSourceSubmenu struct {
	state StateCell[SubmenuState]
}

func (s menuSnapshotSourceSubmenu) items() []MenuItemKindSnapshot {
	var out []MenuItemKindSnapshot
	s.state.Read(func(st *SubmenuState) {
		out = make([]MenuItemKindSnapshot, len(st.Children))
		for i, c := range st.Children {
			out[i] = c.Snapshot()
		}
	})
	return out
}

// MenuSnapshotHandle is a goroutine-safe handle to a live menu tree.
type MenuSnapshotHandle struct {
	source menuSnapshotSource
}

// Items returns snapshot handles for the menu's current items.
func (h MenuSnapshotHandle) Items() []MenuItemKindSnapshot {
	if h.source == nil {
		return nil
	}
	return h.source.items()
}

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

// MenuItemKindSnapshot is a goroutine-safe snapshot handle for any menu item
// kind. Concrete implementations are MenuItemSnapshot, SubmenuSnapshot,
// PredefinedMenuItemSnapshot, CheckMenuItemSnapshot, and IconMenuItemSnapshot.
type MenuItemKindSnapshot interface {
	isMenuItemKindSnapshot()
}

// MenuItemSnapshot is a read projection and activation callback for MenuItem.
type MenuItemSnapshot struct {
	state    StateCell[MenuItemState]
	Activate func()
}

func (MenuItemSnapshot) isMenuItemKindSnapshot() {}

// Text returns the menu item's text.
func (s MenuItemSnapshot) Text() string {
	var out string
	s.state.Read(func(st *MenuItemState) { out = st.Text })
	return out
}

// IsEnabled returns whether the menu item is enabled.
func (s MenuItemSnapshot) IsEnabled() bool {
	var out bool
	s.state.Read(func(st *MenuItemState) { out = st.Enabled })
	return out
}

// SubmenuSnapshot is a read-only projection of a Submenu.
type SubmenuSnapshot struct {
	state StateCell[SubmenuState]
}

func (SubmenuSnapshot) isMenuItemKindSnapshot() {}

// Text returns the submenu's text.
func (s SubmenuSnapshot) Text() string {
	var out string
	s.state.Read(func(st *SubmenuState) { out = st.Text })
	return out
}

// IsEnabled returns whether the submenu is enabled.
func (s SubmenuSnapshot) IsEnabled() bool {
	var out bool
	s.state.Read(func(st *SubmenuState) { out = st.Enabled })
	return out
}

// Icon returns a copy of the submenu's icon, or nil.
func (s SubmenuSnapshot) Icon() *SnapshotIcon {
	var out *SnapshotIcon
	s.state.Read(func(st *SubmenuState) {
		out = snapshotIconFromIconType(st.Icon)
	})
	return out
}

// Items returns snapshot handles for the submenu's current items.
func (s SubmenuSnapshot) Items() []MenuItemKindSnapshot {
	var out []MenuItemKindSnapshot
	s.state.Read(func(st *SubmenuState) {
		out = make([]MenuItemKindSnapshot, len(st.Children))
		for i, c := range st.Children {
			out[i] = c.Snapshot()
		}
	})
	return out
}

// PredefinedMenuItemSnapshot is a read-only projection of a PredefinedMenuItem.
type PredefinedMenuItemSnapshot struct {
	state StateCell[PredefinedMenuItemState]
}

func (PredefinedMenuItemSnapshot) isMenuItemKindSnapshot() {}

// Text returns the predefined menu item's text.
func (s PredefinedMenuItemSnapshot) Text() string {
	var out string
	s.state.Read(func(st *PredefinedMenuItemState) { out = st.Text })
	return out
}

// IsEnabled returns whether the predefined menu item is enabled.
func (s PredefinedMenuItemSnapshot) IsEnabled() bool {
	var out bool
	s.state.Read(func(st *PredefinedMenuItemState) { out = st.Enabled })
	return out
}

// IsSeparator returns whether this item is a separator.
func (s PredefinedMenuItemSnapshot) IsSeparator() bool {
	var out bool
	s.state.Read(func(st *PredefinedMenuItemState) {
		out = st.PredefinedItemType.Kind == PredefinedSeparator
	})
	return out
}

// CheckMenuItemSnapshot is a read projection and activation callback for
// CheckMenuItem.
type CheckMenuItemSnapshot struct {
	state    StateCell[CheckMenuItemState]
	Activate func()
}

func (CheckMenuItemSnapshot) isMenuItemKindSnapshot() {}

// Text returns the check menu item's text.
func (s CheckMenuItemSnapshot) Text() string {
	var out string
	s.state.Read(func(st *CheckMenuItemState) { out = st.Text })
	return out
}

// IsEnabled returns whether the check menu item is enabled.
func (s CheckMenuItemSnapshot) IsEnabled() bool {
	var out bool
	s.state.Read(func(st *CheckMenuItemState) { out = st.Enabled })
	return out
}

// IsChecked returns whether the check menu item is checked.
func (s CheckMenuItemSnapshot) IsChecked() bool {
	var out bool
	s.state.Read(func(st *CheckMenuItemState) { out = st.Checked })
	return out
}

// IconMenuItemSnapshot is a read projection and activation callback for
// IconMenuItem.
type IconMenuItemSnapshot struct {
	state    StateCell[IconMenuItemState]
	Activate func()
}

func (IconMenuItemSnapshot) isMenuItemKindSnapshot() {}

// Text returns the icon menu item's text.
func (s IconMenuItemSnapshot) Text() string {
	var out string
	s.state.Read(func(st *IconMenuItemState) { out = st.Text })
	return out
}

// IsEnabled returns whether the icon menu item is enabled.
func (s IconMenuItemSnapshot) IsEnabled() bool {
	var out bool
	s.state.Read(func(st *IconMenuItemState) { out = st.Enabled })
	return out
}

// Icon returns a copy of the menu item's icon, or nil.
func (s IconMenuItemSnapshot) Icon() *SnapshotIcon {
	var out *SnapshotIcon
	s.state.Read(func(st *IconMenuItemState) {
		out = snapshotIconFromIconType(st.Icon)
	})
	return out
}

func snapshotFromMenuItem(item *MenuItem) MenuItemKindSnapshot {
	id := item.id
	return MenuItemSnapshot{
		state: item.state.Clone(),
		Activate: func() {
			SendMenuEvent(MenuEvent{Id: id})
		},
	}
}

func snapshotFromSubmenu(item *Submenu) MenuItemKindSnapshot {
	return SubmenuSnapshot{
		state: item.state.Clone(),
	}
}

func snapshotFromPredefined(item *PredefinedMenuItem) MenuItemKindSnapshot {
	return PredefinedMenuItemSnapshot{
		state: item.state.Clone(),
	}
}

func snapshotFromCheck(item *CheckMenuItem) MenuItemKindSnapshot {
	id := item.id
	state := item.state.Clone()
	platform := item.platform
	dispatch := item.dispatch
	ref := item.ref
	return CheckMenuItemSnapshot{
		state: state.Clone(),
		Activate: func() {
			state.Mut(func(st *CheckMenuItemState) {
				st.Checked = !st.Checked
			})
			if dispatch != nil {
				dispatch(func() {
					if ref.isDestroyed() {
						return
					}
					var checked bool
					state.Read(func(st *CheckMenuItemState) {
						checked = st.Checked
					})
					platform.SetChecked(checked)
				})
			}
			SendMenuEvent(MenuEvent{Id: id})
		},
	}
}

func snapshotFromIcon(item *IconMenuItem) MenuItemKindSnapshot {
	id := item.id
	return IconMenuItemSnapshot{
		state: item.state.Clone(),
		Activate: func() {
			SendMenuEvent(MenuEvent{Id: id})
		},
	}
}
