// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

// These tests are backends of their own package, small copies of what the native code of muda 0.20.0,
// tauri 2.12.7 and tray-icon 0.25.1 takes from the shared part. The names in the comments are the
// upstream functions. They show that the exported API is enough, not that a real backend works.
package muda_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/muda"
)

type backend struct {
	style string // windows, macos or gtk
	open  int
	// native maps the number of a native item to its owner, as the ivar of an NSMenuItem does.
	native map[int]muda.PlatformItemRef
	about  string
	next   int
}

func (b *backend) object(action muda.MenuItemAction) *object {
	b.open++
	b.next++
	return &object{b: b, id: b.next, action: action}
}
func (b *backend) NewMenu() (muda.PlatformMenu, error)                     { return b.object(muda.MenuItemAction{}), nil }
func (b *backend) NewMenuItem(a muda.MenuItemAction) muda.PlatformMenuItem { return b.object(a) }
func (b *backend) NewSubmenu(a muda.MenuItemAction) (muda.PlatformMenuItem, error) {
	return b.object(a), nil
}
func (b *backend) AppName() (string, bool)        { return "App", true }
func (b *backend) DispatchOnMainThread(fn func()) { fn() }

type row struct {
	id   int
	text string
}

// object is a PlatformMenu, PlatformMenuItem or PlatformIcon.
type object struct {
	b        *backend
	id       int
	action   muda.MenuItemAction
	rows     []row                  // what the native menu shows
	children []muda.PlatformItemRef // Windows: PlatformMenu::children
	checked  bool
}

func describe(k muda.MenuItemKind) string {
	args := k.PlatformAttachArgs()
	defer args.Close()
	var out strings.Builder
	switch k := k.(type) {
	case muda.MenuItemKindPredefined:
		itemType := k.Item.ItemType()
		defer itemType.Close()
		if itemType.Kind == muda.PredefinedSeparator {
			return "----"
		}
		fmt.Fprintf(&out, "(%d) ", itemType.Kind)
	case muda.MenuItemKindSubmenu:
		out.WriteString("> ")
	}
	out.WriteString(args.Text)
	if a := args.Accelerator; a != nil && a.Physical != nil {
		fmt.Fprintf(&out, "\t%d+%s", a.Physical.Modifiers(), a.Physical.Key())
	} else if a != nil {
		fmt.Fprintf(&out, "\t%d+%s", a.Logical.Modifiers(), a.Logical.Key())
	}
	if !args.Enabled {
		out.WriteString(" grayed")
	}
	if args.Checked {
		out.WriteString(" checked")
	}
	if args.Icon != nil && args.Icon.Custom != nil {
		out.WriteString(" " + args.Icon.Custom.Inner().String())
	} else if args.Icon != nil {
		out.WriteString(" " + args.Icon.Native.FreedesktopName(false))
	}
	for _, part := range args.StyledText {
		fmt.Fprintf(&out, " <%s:%d>", part.Text, part.Style)
	}
	return out.String()
}

func (o *object) Attach(k muda.MenuItemKind, op muda.AddOp) error {
	ref := k.Platform()
	child := ref.Item().(*object)
	r := row{child.id, describe(k)}
	position := op.Position
	if op.Kind == muda.AddOpAppend {
		position = len(o.rows)
	}
	switch o.b.style {
	case "windows": // attach_item, then children.insert(position, child.platform())
		o.children = slices.Insert(o.children, position, ref)
	case "macos": // create_ns with item.items(), platform.clone() in the ivar
		if old, ok := o.b.native[child.id]; ok {
			old.Close()
		}
		o.b.native[child.id] = ref
		var nested []string
		for _, inner := range k.Items() {
			nested = append(nested, describe(inner))
			inner.Close()
		}
		if nested != nil {
			r.text += " [" + strings.Join(nested, ", ") + "]"
		}
	default: // GTK: the signal handler keeps click_action
		child.action = k.ClickAction()
		ref.Close()
	}
	o.rows = slices.Insert(o.rows, position, r)
	return nil
}

func (o *object) RemoveAt(position int, k muda.MenuItemKind) {
	o.rows = slices.Delete(o.rows, position, position+1)
	if o.b.style == "windows" {
		o.children[position].Close()
		o.children = slices.Delete(o.children, position, position+1)
	}
	o.forget(k)
}

func (o *object) forget(k muda.MenuItemKind) {
	ref := k.Platform()
	defer ref.Close()
	id := ref.Item().(*object).id
	if native, ok := o.b.native[id]; ok {
		delete(o.b.native, id)
		native.Close()
	}
}

// Destroy is PlatformMenu::destroy of macOS and GTK. Windows has none.
func (o *object) Destroy(children []muda.MenuItemKind) {
	if o.b.style == "windows" {
		return
	}
	for _, child := range children {
		o.forget(child)
	}
}

// Close is Drop. The children field of Windows is dropped here.
func (o *object) Close() {
	for _, child := range o.children {
		child.Close()
	}
	o.b.open--
}

func (o *object) String() string               { return fmt.Sprintf("bitmap%d", o.id) }
func (o *object) Text() (string, bool)         { return "", false }
func (o *object) IsEnabled() (bool, bool)      { return false, false }
func (o *object) IsChecked() (bool, bool)      { return o.checked, true }
func (o *object) SetChecked(checked bool)      { o.checked = checked }
func (o *object) SetEnabled(bool)              {}
func (o *object) SetIcon(*muda.IconType) error { return nil }
func (o *object) SetText(string, *muda.MenuAccelerator) {
}
func (o *object) SetStyledText(string, []muda.StyledTextPart, *muda.MenuAccelerator) {}
func (o *object) SetAccelerator(string, *muda.MenuAccelerator) error                 { return nil }

// activate is handle_item_activate (Windows), NsMenuItem::action (macOS) and connect_activate (GTK).
func (o *object) activate() {
	switch o.action.Kind {
	case muda.MenuItemActionToggle:
		if state, ok := o.action.CheckState.Upgrade(); ok {
			defer state.Close()
			var checked bool
			state.Mut(func(s *muda.CheckMenuItemState) {
				s.Checked = !s.Checked
				checked = s.Checked
			})
			o.SetChecked(checked)
		}
		fallthrough
	case muda.MenuItemActionEmit:
		muda.SendMenuEvent(muda.MenuEvent{Id: o.action.ID})
	case muda.MenuItemActionPredefined:
		state, ok := o.action.Predef.Upgrade()
		if !ok {
			return
		}
		defer state.Close()
		var itemType muda.PredefinedMenuItemType
		state.Read(func(s *muda.PredefinedMenuItemState) { itemType = s.PredefinedItemType.Clone() })
		defer itemType.Close()
		if itemType.About != nil {
			o.b.about = *itemType.About.Name + " " + itemType.About.Icon.Inner().String()
		}
	}
}

func (o *object) show() string {
	var out []string
	for _, r := range o.rows {
		out = append(out, r.text)
	}
	return strings.Join(out, "\n")
}

func (b *backend) IconFromRGBA([]byte, uint32, uint32) (muda.PlatformIcon, muda.BadIcon) {
	return b.object(muda.MenuItemAction{}), nil
}

func events() (out []string) {
	for {
		event, ok := muda.MenuEventReceiver().TryRecv()
		if !ok {
			return out
		}
		out = append(out, event.ID().String())
	}
}

func check(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n%s\nwant:\n%s", what, got, want)
	}
}

func pointer[T any](v T) *T { return &v }

// tree is a menu as tauri builds it: items first, then the menu, then only the menu is kept.
func tree(t *testing.T, b *backend, os muda.TargetOS) *muda.Menu {
	icon, badIcon := muda.IconFromRGBA(b, []byte{1, 2, 3, 4}, 1, 1) // bitmap1
	if badIcon != nil {
		t.Fatal(badIcon)
	}
	defer icon.Close()
	open := muda.NewMenuItemWithID(b, muda.NewMenuId("open"), "&Open", true,
		pointer(muda.NewAccelerator(kt.ModifiersControl, kt.CodeKeyO)))
	defer open.Close()
	plus := muda.NewMenuItemBuilder().ID(muda.NewMenuId("plus")).Text("Plus").Enabled(false).
		KeyAccelerator(pointer(muda.NewKeyAccelerator(kt.ModifiersControl, kt.KeyCharacter{Value: "+"}))).
		StyledText([]muda.StyledTextPart{{Text: "Plus"}, {Text: " (one)", Style: muda.TextStyleSecondary}}).Build(b)
	defer plus.Close()
	bold := muda.NewCheckMenuItemWithID(b, muda.NewMenuId("bold"), "Bold", true, true, nil)
	defer bold.Close()
	picture := muda.NewIconMenuItemWithID(b, muda.NewMenuId("picture"), "Picture", true, &icon, nil)
	defer picture.Close()
	separator := muda.NewSeparator(b, os, 3)
	defer separator.Close()
	about := muda.NewAbout(b, os, 3, nil, &muda.AboutMetadata{Name: pointer("App"), Icon: &icon})
	defer about.Close()
	file, err := muda.NewSubmenuBuilder().ID(muda.NewMenuId("file")).Text("&File").
		NativeIcon(muda.NativeIconFromKind(muda.NativeIconFolder)).
		Items([]muda.IsMenuItem{open, separator, plus}).Build(b)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	menu, err := muda.NewMenuWithItems(b, []muda.IsMenuItem{file, bold, picture, about})
	if err != nil {
		t.Fatal(err)
	}
	return menu
}

func TestBackendsCanUseTheSharedCode(t *testing.T) {
	const items = "Bold checked\nPicture bitmap1\n(21) "
	for _, test := range []struct {
		style, want string
		os          muda.TargetOS
	}{
		{"windows", "> &File folder-symbolic\n" + items + "&About", muda.TargetOSWindows},
		{"macos", "> &File folder-symbolic [&Open\t8+KeyO, ----, Plus (one)\t8++ grayed <Plus:0> < (one):1>]\n" + items + "About App", muda.TargetOSMacOS},
		{"gtk", "> &File folder-symbolic\n" + items + "&About", muda.TargetOSLinux},
	} {
		t.Run(test.style, func(t *testing.T) {
			events()
			b := &backend{style: test.style, native: map[int]muda.PlatformItemRef{}}
			menu := tree(t, b, test.os)

			// tray-icon keeps a Box<dyn ContextMenu> and takes hpopupmenu, ns_menu or gtk_context_menu from it.
			var tray muda.ContextMenu = menu.CloneContextMenu()
			var native *object
			if err := tray.WithPlatform(func(p muda.PlatformContainer) { native = p.(*object) }); err != nil {
				t.Fatal(err)
			}
			check(t, "native menu", native.show(), test.want)

			// A click on each item, found through the native side. On Windows that is dispatch_selection.
			var clicked []*object
			for _, item := range tray.Items() {
				ref := item.Platform()
				clicked = append(clicked, ref.Item().(*object))
				ref.Close()
				item.Close()
			}
			for _, o := range clicked {
				o.activate()
			}
			check(t, "events", strings.Join(events(), " "), "file bold picture")
			check(t, "about", b.about, "App bitmap1")
			kinds := menu.Items()
			bold, _ := muda.AsCheckMenuItem(kinds[1])
			if bold.IsChecked() {
				t.Error("the click did not uncheck the item")
			}
			for _, kind := range kinds {
				kind.Close()
			}

			// The menu lives in the tray after the application let go of it.
			menu.Close()
			removed, ok := func() (muda.MenuItemKind, bool) { m, _ := tray.AsMenu(); return m.RemoveAt(1) }()
			if !ok {
				t.Fatal("nothing removed")
			}
			check(t, "native menu", native.show(), strings.Replace(test.want, "Bold checked\n", "", 1))
			tray.Close()
			if b.open != 1 {
				t.Errorf("%d native objects open, want only the removed item", b.open)
			}
			ref := removed.Platform()
			action := ref.Item().(*object).action
			ref.Close()
			removed.Close()
			if _, ok := action.CheckState.Upgrade(); ok || b.open != 0 || len(b.native) != 0 {
				t.Errorf("open: %d, native: %v, state alive: %t", b.open, b.native, ok)
			}
		})
	}
}

// ksniItem is a ksni::MenuItem.
type ksniItem struct {
	label    string
	children []ksniItem
	activate muda.SnapshotActivation
}

func (i ksniItem) close() {
	i.activate.Close()
	for _, child := range i.children {
		child.close()
	}
}

// intoKsni is into_ksni_menu of tray-icon. ksni runs it on a thread of its own, drops the snapshots at
// once and keeps the callbacks.
func intoKsni(items []muda.MenuItemKindSnapshot) (out []ksniItem) {
	icon := func(i *muda.SnapshotIcon) string {
		switch {
		case i == nil:
			return ""
		case i.Kind == muda.SnapshotIconKindNative:
			return " " + i.Native.FreedesktopName(false)
		default:
			return fmt.Sprintf(" %dx%d %v", i.Width, i.Height, i.RGBA)
		}
	}
	for _, item := range items {
		var k ksniItem
		switch s := item.(type) {
		case muda.MenuItemSnapshot:
			k = ksniItem{label: fmt.Sprintf("%s %t", s.Text(), s.IsEnabled()), activate: s.Activate.Clone()}
		case muda.CheckMenuItemSnapshot:
			k = ksniItem{label: fmt.Sprintf("%s %t %t", s.Text(), s.IsEnabled(), s.IsChecked()), activate: s.Activate.Clone()}
		case muda.IconMenuItemSnapshot:
			k = ksniItem{label: fmt.Sprintf("%s %t%s", s.Text(), s.IsEnabled(), icon(s.Icon())), activate: s.Activate.Clone()}
		case muda.SubmenuSnapshot:
			k = ksniItem{label: fmt.Sprintf("%s %t%s", s.Text(), s.IsEnabled(), icon(s.Icon())), children: intoKsni(s.Items())}
		case muda.PredefinedMenuItemSnapshot:
			k.label = "----"
			if !s.IsSeparator() {
				k.label = fmt.Sprintf("%s %t", s.Text(), s.IsEnabled())
			}
		}
		item.Close()
		out = append(out, k)
	}
	return out
}

func TestKsniCanUseSnapshots(t *testing.T) {
	events()
	b := &backend{}
	menu := tree(t, b, muda.TargetOSLinux)
	handle := menu.SnapshotHandle()
	done := make(chan []ksniItem)
	go func() { done <- intoKsni(handle.Items()) }()
	items := <-done
	var labels []string
	for _, item := range append(items, items[0].children...) {
		labels = append(labels, item.label)
	}
	check(t, "items", strings.Join(labels, "\n"), strings.Join([]string{
		"&File true folder-symbolic", "Bold true true", "Picture true 1x1 [1 2 3 4]", "&About true",
		"&Open true", "----", "Plus (one) false",
	}, "\n"))
	menu.Close()
	for _, item := range items {
		item.activate.Invoke()
	}
	items[0].children[0].activate.Invoke()
	check(t, "events", strings.Join(events(), " "), "bold picture open")
	for _, item := range items {
		item.close()
	}
	handle.Close()
	if b.open != 0 {
		t.Errorf("%d native objects open", b.open)
	}
}

// Every snapshot type can be cloned and read after the original is closed.
func TestSnapshotClones(t *testing.T) {
	b := &backend{}
	menu := tree(t, b, muda.TargetOSLinux)
	defer menu.Close()
	handle := menu.SnapshotHandle()
	defer handle.Close()
	items := handle.Items()
	clones := make([]muda.MenuItemKindSnapshot, len(items))
	for i, item := range items {
		clones[i] = item.CloneKind()
		item.Close()
	}
	got := intoKsni(clones)
	if len(got) != 4 || got[1].label != "Bold true true" || len(got[0].children) != 3 {
		t.Errorf("clones = %+v", got)
	}
	for _, item := range got {
		item.close()
	}
}
