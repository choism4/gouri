// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package muda

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

// handleType is one of the six types that share a native object.
type handleType struct {
	name string
	// make returns the handle as functions, so that one test covers all types.
	make func(b *fakeBackend) handleFuncs
}

type handleFuncs struct {
	copy  func() handleFuncs // a plain Go copy
	clone func() handleFuncs
	close func()
	use   func() // calls every method there is
	id    func() string
	alive func() bool
}

func funcs[T any, P interface {
	*T
	Clone() P
	Close()
	ID() MenuId
}](p P, use func(P)) handleFuncs {
	return handleFuncs{
		copy:  func() handleFuncs { cp := *p; return funcs(P(&cp), use) },
		clone: func() handleFuncs { return funcs(p.Clone(), use) },
		close: p.Close,
		use:   func() { use(p) },
		id:    func() string { return p.ID().Value },
		alive: func() bool { c := p.Clone(); c.Close(); return c != nil },
	}
}

func useCommon(k IsMenuItem) {
	kind := k.Kind()
	args := kind.PlatformAttachArgs()
	args.Close()
	ref := kind.Platform()
	ref.Close()
	kind.ClickAction()
	for _, child := range kind.Items() {
		child.Close()
	}
	kind.Snapshot().Close()
	kind.Clone().Close()
	kind.Close()
}

var handleTypes = []handleType{
	{"MenuItem", func(b *fakeBackend) handleFuncs {
		return funcs(NewMenuItem(b, "a", true, nil), func(m *MenuItem) {
			useCommon(m)
			m.SetText("x")
			m.SetStyledText(nil)
			m.SetEnabled(m.IsEnabled())
			_ = m.SetAccelerator(nil)
			_ = m.SetKeyAccelerator(nil)
			m.Text()
		})
	}},
	{"CheckMenuItem", func(b *fakeBackend) handleFuncs {
		return funcs(NewCheckMenuItem(b, "a", true, true, nil), func(m *CheckMenuItem) {
			useCommon(m)
			m.SetText("x")
			m.SetStyledText(nil)
			m.SetEnabled(m.IsEnabled())
			m.SetChecked(m.IsChecked())
			_ = m.SetAccelerator(nil)
			_ = m.SetKeyAccelerator(nil)
			m.Text()
		})
	}},
	{"IconMenuItem", func(b *fakeBackend) handleFuncs {
		icon := b.icon()
		defer icon.Close()
		return funcs(NewIconMenuItem(b, "a", true, &icon, nil), func(m *IconMenuItem) {
			useCommon(m)
			icon := b.icon()
			defer icon.Close()
			m.SetIcon(&icon)
			m.SetNativeIcon(ptr(NativeIconFromKind(NativeIconAdd)))
			m.SetText("x")
			m.SetStyledText(nil)
			m.SetEnabled(m.IsEnabled())
			_ = m.SetAccelerator(nil)
			_ = m.SetKeyAccelerator(nil)
			m.Text()
		})
	}},
	{"PredefinedMenuItem", func(b *fakeBackend) handleFuncs {
		icon := b.icon()
		defer icon.Close()
		return funcs(NewAbout(b, TargetOSMacOS, 0, nil, &AboutMetadata{Icon: &icon}), func(m *PredefinedMenuItem) {
			useCommon(m)
			m.ItemType().Close()
			m.SetText(m.Text())
		})
	}},
	{"Submenu", func(b *fakeBackend) handleFuncs {
		child := newNormal(b, "child")
		defer child.Close()
		icon := b.icon()
		defer icon.Close()
		submenu, _ := NewSubmenuBuilder().Icon(icon).Item(child).Build(b)
		return funcs(submenu, func(m *Submenu) {
			useCommon(m)
			useContextMenu(b, m)
			m.SetNativeIcon(nil)
			m.SetText("x")
			m.SetStyledText(nil)
			m.SetEnabled(m.IsEnabled())
			m.Text()
			useList(b, m)
		})
	}},
	{"Menu", func(b *fakeBackend) handleFuncs {
		child := newNormal(b, "child")
		defer child.Close()
		menu, _ := NewMenuWithItems(b, []IsMenuItem{child})
		return funcs(menu, func(m *Menu) { useContextMenu(b, m); useList(b, m) })
	}},
}

func useContextMenu(_ *fakeBackend, m ContextMenu) {
	handle := m.SnapshotHandle()
	for _, item := range handle.Items() {
		item.Close()
	}
	handle.Close()
	if clone := m.CloneContextMenu(); clone != nil {
		clone.Close()
	}
	_ = m.WithPlatform(func(p PlatformContainer) { p.Destroy(nil) })
}

func useList(b *fakeBackend, m interface {
	Append(IsMenuItem) error
	Prepend(IsMenuItem) error
	Remove(IsMenuItem) error
	RemoveAt(int) (MenuItemKind, error)
	Items() []MenuItemKind
}) {
	item := newNormal(b, "more")
	defer item.Close()
	_ = m.Append(item)
	_ = m.Prepend(item)
	if removed, _ := m.RemoveAt(0); removed != nil {
		removed.Close()
	}
	_ = m.Remove(item)
	for _, item := range m.Items() {
		item.Close()
	}
}

// A plain copy is the same owner, a clone another one, in whatever order they are closed.
func TestHandleCopiesAndClones(t *testing.T) {
	for _, typ := range handleTypes {
		t.Run(typ.name, func(t *testing.T) {
			b := newFakeBackend(t)
			original := typ.make(b)
			early := original.copy()
			clone := original.clone()
			late := original.copy()
			b.take()

			original.close()
			early.close()
			late.close()
			late.close()
			b.expect()
			for name, h := range map[string]handleFuncs{"original": original, "early copy": early, "late copy": late} {
				equal(t, name+" is open", h.alive(), false)
			}
			equal(t, "clone is open", clone.alive(), true)
			clone.use()

			clone.copy().close()
			equal(t, "closed clone is open", clone.alive(), false)
			equal(t, "id after close", original.id(), clone.id())
			if len(b.open) != 0 {
				t.Errorf("still open: %v", b.open)
			}
		})
	}
}

func TestClosedHandleDoesNotReachTheBackend(t *testing.T) {
	for _, typ := range handleTypes {
		t.Run(typ.name, func(t *testing.T) {
			b := newFakeBackend(t)
			h := typ.make(b)
			h.close()
			b.take()
			changed()
			b.during = func(call string) {
				if strings.HasPrefix(call, "icon") || strings.HasSuffix(call, "close") {
					return // the arguments the test itself made
				}
				t.Errorf("native call after close: %s", call)
			}
			h.use()
			h.copy().use()
			equal(t, "change event", changed(), false)
		})
	}
	// The zero value and nil are closed handles too.
	b := newFakeBackend(t)
	useCommon((*MenuItem)(nil))
	useCommon(&Submenu{})
	(*Menu)(nil).Close()
	equal(t, "id", (*Menu)(nil).ID(), MenuId{})
	menu := made(NewMenu(b))
	defer menu.Close()
	closed := newNormal(b, "closed")
	closed.Close()
	for name, err := range map[string]error{
		"Append":         menu.Append(closed),
		"SetAccelerator": closed.SetAccelerator(nil),
		"Append on nil":  (&Menu{}).Append(menuChild(t, b)),
		"Remove on nil":  (&Submenu{}).Remove(closed),
		"WithPlatform":   (&Menu{}).WithPlatform(func(PlatformContainer) { t.Error("called") }),
	} {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("%s = %v, want ErrClosed", name, err)
		}
	}
	if (&Menu{}).CloneContextMenu() != nil || (&Submenu{}).CloneContextMenu() != nil {
		t.Error("CloneContextMenu of a closed menu is not nil")
	}
}

func menuChild(t *testing.T, b *fakeBackend) *MenuItem {
	item := newNormal(b, "child")
	t.Cleanup(item.Close)
	return item
}

// Run with -race.
func TestConcurrentCloneAndClose(t *testing.T) {
	for _, typ := range handleTypes {
		t.Run(typ.name, func(t *testing.T) {
			b := newFakeBackend(t)
			h := typ.make(b)
			// All handles first: closing a plain copy closes h, which then cannot be cloned.
			var clones, copies [8]handleFuncs
			for i := range clones {
				clones[i], copies[i] = h.clone(), h.copy()
			}
			var wg sync.WaitGroup
			for i := range clones {
				clone, cp := clones[i], copies[i]
				wg.Go(func() {
					for range 50 {
						inner := clone.clone()
						inner.copy().close()
						inner.close()
					}
					clone.close()
					cp.close()
				})
			}
			h.close()
			wg.Wait()
			if len(b.open) != 0 {
				t.Errorf("still open: %v", b.open)
			}
		})
	}
}

func TestDestructionOrder(t *testing.T) {
	b := newFakeBackend(t)
	icon := b.icon() // icon1
	item := newNormal(b, "a")
	submenu, err := NewSubmenuBuilder().Icon(icon).Item(item).Build(b) // submenu3
	if err != nil {
		t.Fatal(err)
	}
	menu, err := NewMenuWithItems(b, []IsMenuItem{submenu, item}) // menu4
	if err != nil {
		t.Fatal(err)
	}
	icon.Close()
	submenu.Close()
	item.Close()
	b.take()
	changed()
	menu.Close()
	b.expect("menu4 destroy [submenu3 item2]",
		"submenu3 destroy [item2]", "icon1 close", "submenu3 close",
		"item2 close", "menu4 close")
	equal(t, "change event", changed(), true)
}

func TestItemInTwoMenus(t *testing.T) {
	b := newFakeBackend(t)
	item := newNormal(b, "a")
	first, _ := NewMenuWithItems(b, []IsMenuItem{item})
	second, _ := NewMenuWithItems(b, []IsMenuItem{item, item})
	item.Close()
	b.take()
	first.Close()
	b.expect("menu2 destroy [item1]", "menu2 close")
	removed, _ := second.RemoveAt(0)
	second.Close()
	b.expect("menu3 remove 0 item1", "menu3 destroy [item1]", "menu3 close")
	removed.Close()
	b.expect("item1 close")
}

// A native item and its state stay for a snapshot and for an action in the queue, and go on the owner
// thread.
func TestSnapshotKeepsStateAndNativeItem(t *testing.T) {
	resetEvents(t)
	b := newFakeBackend(t)
	b.queued = true
	check := NewCheckMenuItemWithID(b, NewMenuId("c"), "Check", true, false, nil)
	kind := check.Kind()
	snapshot := kind.Snapshot().(CheckMenuItemSnapshot)
	kind.Close()
	check.Close()
	b.expect()

	snapshot.Activate.Invoke()
	equalSlices(t, "events", receivedIDs(), []string{"c"})
	equal(t, "checked", snapshot.IsChecked(), true)
	b.expect()
	activate := snapshot.Activate.Clone()
	snapshot.Close()
	snapshot.Activate.Invoke() // closed
	equalSlices(t, "events", receivedIDs(), []string{})
	activate.Invoke()
	activate.Invoke()
	done := make(chan struct{})
	go func() { activate.Close(); close(done) }()
	<-done
	b.expect() // nothing happened off the owner thread

	b.run()
	// Each queued action reads the state when it runs.
	b.expect("item1 checked true", "item1 checked true", "item1 checked true", "item1 close")

	// The same without an action in the queue.
	check = NewCheckMenuItem(b, "Check", true, false, nil)
	snapshot = snapshotFromCheck(check).(CheckMenuItemSnapshot)
	check.Close()
	snapshot.Close()
	b.expect()
	b.run()
	b.expect("item2 close")
}

func TestSnapshotIsReleasedOnTheOwnerThread(t *testing.T) {
	b := newFakeBackend(t)
	b.queued = true
	icon := b.icon()
	withIcon := NewIconMenuItemWithID(b, NewMenuId("i"), "Icon", true, &icon, nil)
	submenu, err := NewSubmenuBuilder().Icon(icon).Text("Sub").Item(withIcon).Build(b)
	if err != nil {
		t.Fatal(err)
	}
	menu, err := NewMenuWithItems(b, []IsMenuItem{submenu})
	if err != nil {
		t.Fatal(err)
	}
	handle := menu.SnapshotHandle()
	items := handle.Items()
	view := items[0].(SubmenuSnapshot)
	inner := view.Items()[0].(IconMenuItemSnapshot)
	handleClone, viewClone := handle.Clone(), view.CloneKind()

	icon.Close()
	withIcon.Close()
	submenu.Close()
	menu.Close()
	b.take()
	if len(b.open) != 1 {
		t.Errorf("open: %v, want the icon alone", b.open)
	}
	equal(t, "items of a closed menu", len(handleClone.Items()), 0)
	equal(t, "items of a closed submenu", len(view.Items()), 0)
	equal(t, "text", view.Text()+inner.Text(), "SubIcon")
	for _, got := range []*SnapshotIcon{view.Icon(), inner.Icon()} {
		if got == nil || got.Width != 1 || got.Height != 1 || string(got.RGBA) != "\x01\x02\x03\x04" {
			t.Errorf("icon = %+v", got)
		}
	}
	handle.Close()
	handleClone.Close()
	view.Close()
	view.Close()
	viewClone.Close()
	b.run()
	b.expect()
	inner.Close()
	b.expect() // queued
	b.run()
	b.expect("icon1 close")
}

// Snapshots are read on other goroutines while the owner changes and closes the menu. Run with -race.
func TestSnapshotsWhileTheMenuChanges(t *testing.T) {
	resetEvents(t)
	b := newFakeBackend(t)
	b.queued = true
	menu := made(NewMenu(b))
	handle := menu.SnapshotHandle()
	var wg sync.WaitGroup
	for range 4 {
		reader := handle.Clone()
		wg.Go(func() {
			defer reader.Close()
			for range 100 {
				for _, item := range reader.Items() {
					switch s := item.(type) {
					case CheckMenuItemSnapshot:
						s.IsChecked()
						s.Activate.Invoke()
					case SubmenuSnapshot:
						s.Icon()
						for _, child := range s.Items() {
							child.Close()
						}
					}
					item.Close()
				}
			}
		})
	}
	handle.Close()
	icon := b.icon()
	for range 50 {
		check := NewCheckMenuItem(b, "c", true, false, nil)
		submenu, _ := NewSubmenuBuilder().Icon(icon).Item(check).Build(b)
		_ = menu.AppendItems([]IsMenuItem{check, submenu})
		submenu.SetIcon(&icon)
		check.Close()
		submenu.Close()
		b.run()
		for range 2 {
			if removed, _ := menu.RemoveAt(0); removed != nil {
				removed.Close()
			}
		}
	}
	icon.Close()
	menu.Close()
	wg.Wait()
	b.run()
}

func TestWeakState(t *testing.T) {
	b := newFakeBackend(t)
	check := NewCheckMenuItem(b, "c", true, false, nil)
	weak := native(check).action.CheckState
	state, ok := weak.Upgrade()
	if !ok {
		t.Fatal("no state while the item is open")
	}
	state.Mut(func(s *CheckMenuItemState) { s.Checked = true })
	equal(t, "checked", check.IsChecked(), true)
	state.Close()

	snapshot := snapshotFromCheck(check)
	check.Close()
	if state, ok = weak.Upgrade(); !ok {
		t.Error("no state while a snapshot is open")
	}
	snapshot.Close()
	clone := state.Clone()
	equal(t, "state of the last owner", state.PtrEq(clone), true)
	state.Close()
	upgraded, ok := weak.Upgrade()
	if !ok {
		t.Error("the clone should own the state")
	}
	clone.Close()
	upgraded.Read(func(s *CheckMenuItemState) { equal(t, "checked at the end", s.Checked, true) })
	upgraded.Close()
	if _, ok = weak.Upgrade(); ok {
		t.Error("the state came back")
	}
}

// A click action that stays behind must not keep the pixels of an icon or the About data.
func TestDeadStateKeepsNothing(t *testing.T) {
	b := newFakeBackend(t)
	icon := b.icon()
	about := NewAbout(b, TargetOSMacOS, 0, nil, &AboutMetadata{Icon: &icon, Authors: []string{"a"}})
	check := NewCheckMenuItem(b, "c", true, false, nil)
	icon.Close()
	aboutState, checkState := native(about).action.Predef, native(check).action.CheckState
	plain := NewStateCell([]int{1})
	plainState := plain.Downgrade()

	b.take()
	about.Close()
	check.Close()
	plain.Close()
	b.expect("icon1 close", "item2 close", "item3 close")
	if got := aboutState.state.value.value; got.PredefinedItemType.About != nil || got.Text != "" {
		t.Errorf("about state = %+v", got)
	}
	equal(t, "check state", checkState.state.value.value.Text, "")
	equal(t, "plain state", len(plainState.state.value.value), 0)
}

func TestWeakStateIsGoneWithTheLastOwner(t *testing.T) {
	b := newFakeBackend(t)
	check := NewCheckMenuItem(b, "c", true, false, nil)
	predefined := NewSeparator(b, TargetOSMacOS, 0)
	checkState, predefinedState := native(check).action.CheckState, native(predefined).action.Predef
	check.Close()
	predefined.Close()
	if _, ok := checkState.Upgrade(); ok {
		t.Error("check state came back")
	}
	if _, ok := predefinedState.Upgrade(); ok {
		t.Error("predefined state came back")
	}
	if _, ok := (WeakStateCell[int]{}).Upgrade(); ok {
		t.Error("a zero reference has a state")
	}
}

func TestIconOwnership(t *testing.T) {
	b := newFakeBackend(t)
	icon := b.icon()
	cp := icon
	clone := icon.Clone()
	icon.Close()
	cp.Close()
	b.expect()
	if cp.Inner() != nil || cp.Clone().ref != nil {
		t.Error("a closed icon gives access")
	}
	if _, ok := cp.RGBA(); ok {
		t.Error("a closed icon has pixels")
	}
	pixels, _ := clone.RGBA()
	pixels.RGBA[0] = 99
	pixels, _ = clone.RGBA()
	equal(t, "pixel after changing a copy", pixels.RGBA[0], 1)

	// Closed icons count as none.
	item := NewIconMenuItem(b, "", true, &icon, nil)
	item.SetIcon(&icon)
	b.expect("item2 icon -")
	item.SetIcon(&clone)
	clone.Close()
	b.expect("item2 icon icon1")
	item.SetIcon(nil)
	b.expect("item2 icon -", "icon1 close") // the old one goes when the platform has taken the new one
	item.Close()
}

// The item holds the only owner left and releases it once, with its state.
func TestIconIsReleasedWithTheItem(t *testing.T) {
	b := newFakeBackend(t)
	icon := b.icon()
	item := NewIconMenuItem(b, "", true, &icon, nil)
	about := NewAbout(b, TargetOSMacOS, 0, nil, &AboutMetadata{Icon: &icon})
	icon.Close()
	about.Close()
	b.expect("item3 close")
	item.Close()
	b.expect("icon1 close", "item2 close")
}

func TestBuildersReleaseTheirIconOnce(t *testing.T) {
	native := NativeIconFromKind(NativeIconAdd)
	tests := map[string]func(b *fakeBackend, icon Icon) (result interface{ Close() }){
		"icon item": func(b *fakeBackend, icon Icon) interface{ Close() } {
			return NewIconMenuItemBuilder().Icon(&icon).Build(b)
		},
		"icon item, replaced": func(b *fakeBackend, icon Icon) interface{ Close() } {
			return NewIconMenuItemBuilder().Icon(&icon).Icon(&icon).NativeIcon(&native).Icon(&icon).Build(b)
		},
		"icon item, removed": func(b *fakeBackend, icon Icon) interface{ Close() } {
			return NewIconMenuItemBuilder().Icon(&icon).Icon(nil).Build(b)
		},
		"icon item, bad accelerator": func(b *fakeBackend, icon Icon) interface{ Close() } {
			if _, err := NewIconMenuItemBuilder().Icon(&icon).AcceleratorString(TargetOSMacOS, "?"); err == nil {
				t.Error("no error")
			}
			if _, err := NewIconMenuItemBuilder().Icon(&icon).KeyAcceleratorString(TargetOSMacOS, ""); err == nil {
				t.Error("no error")
			}
			return nil
		},
		"icon item, clone": func(b *fakeBackend, icon Icon) interface{ Close() } {
			builder := NewIconMenuItemBuilder().Icon(&icon)
			clone := builder.Clone()
			builder.Build(b).Close()
			equal(t, "icon of a used builder", builder.icon, nil)
			builder.Close()
			item := clone.Build(b)
			view := snapshotFromIcon(item)
			defer view.Close()
			if view.(IconMenuItemSnapshot).Icon() == nil {
				t.Error("the clone has lost its icon")
			}
			return item
		},
		"submenu": func(b *fakeBackend, icon Icon) interface{ Close() } {
			submenu, _ := NewSubmenuBuilder().Icon(icon).NativeIcon(native).Icon(icon).Build(b)
			return submenu
		},
		"submenu, failing": func(b *fakeBackend, icon Icon) interface{ Close() } {
			b.attachErr = errors.New("no")
			child := newNormal(b, "child")
			defer child.Close()
			submenu, err := NewSubmenuBuilder().Icon(icon).Item(child).Build(b)
			if submenu != nil || err != b.attachErr {
				t.Errorf("Build = %v, %v", submenu, err)
			}
			return nil
		},
		"submenu, not built": func(b *fakeBackend, icon Icon) interface{ Close() } {
			builder := NewSubmenuBuilder().Icon(icon)
			builder.Clone().Close()
			return builder
		},
		"submenu, clone": func(b *fakeBackend, icon Icon) interface{ Close() } {
			builder := NewSubmenuBuilder().Icon(icon)
			clone := builder.Clone()
			icon.Close()
			builder.Close()
			b.expect() // the clone has an owner of its own
			submenu, err := clone.Build(b)
			if err != nil {
				t.Fatal(err)
			}
			b.expect("submenu2 icon icon1")
			return submenu
		},
		"about": func(b *fakeBackend, icon Icon) interface{ Close() } {
			builder := NewAboutMetadataBuilder().Icon(&icon).Icon(nil).Icon(&icon)
			builder.Clone().Build().Close()
			meta := builder.Build()
			if again := builder.Build(); again.Icon != nil {
				t.Error("a second Build has the icon too")
			}
			builder.Close()
			return meta
		},
		"about item": func(b *fakeBackend, icon Icon) interface{ Close() } {
			meta := NewAboutMetadataBuilder().Icon(&icon).Build()
			defer meta.Close()
			return NewAbout(b, TargetOSLinux, 3, nil, &meta)
		},
	}
	for name, build := range tests {
		t.Run(name, func(t *testing.T) {
			b := newFakeBackend(t)
			icon := b.icon()
			result := build(b, icon)
			equal(t, "icon open for the caller", b.open["icon1"], true)
			icon.Close()
			if result != nil {
				result.Close()
			}
			if len(b.open) != 0 {
				t.Errorf("still open: %v", b.open)
			}
		})
	}
}

// The backend may close the menu it is working for. The native object lives until the call is over.
func TestCloseFromInsideANativeCall(t *testing.T) {
	b := newFakeBackend(t)
	item := newNormal(b, "a")
	menu := made(NewMenu(b))
	submenu := made(NewSubmenu(b, "s", true))
	b.during = func(call string) {
		switch {
		case strings.Contains(call, "attach"):
			menu.Close()
			b.log = append(b.log, "end")
		case strings.Contains(call, "enabled"):
			submenu.Close()
			b.log = append(b.log, "end")
		}
	}
	if err := menu.Append(item); err != nil {
		t.Error(err)
	}
	b.expect("menu2 attach item1 end", "end", "menu2 destroy [item1]", "menu2 close")
	submenu.SetEnabled(true)
	b.expect("submenu3 enabled true", "end", "submenu3 destroy []", "submenu3 close")
	item.Close()
}

func TestClosedWhileInsideWithPlatform(t *testing.T) {
	b := newFakeBackend(t)
	menu := made(NewMenu(b))
	err := menu.WithPlatform(func(p PlatformContainer) {
		menu.Close()
		b.expect()
		equal(t, "native menu", p.(*fakeNative).name, "menu1")
	})
	if err != nil {
		t.Error(err)
	}
	b.expect("menu1 destroy []", "menu1 close")
}
