// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macos

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
)

// The native calls of each operation, in order. "dealloc" is where the last reference went.

func submenu(b muda.PlatformBackend, name string) *muda.Submenu {
	return made(muda.NewSubmenuWithID(b, muda.NewMenuId(name), name, true))
}

func item(b muda.PlatformBackend, name string) *muda.MenuItem {
	return muda.NewMenuItemWithID(b, muda.NewMenuId(name), name, true, nil)
}

func normal(i *muda.MenuItem) muda.MenuItemKind { return muda.MenuItemKindNormal{Item: i} }

// native returns 0 if m is closed or busy.
func native(m muda.ContextMenu) id {
	nsMenu, _ := NSMenu(m)
	return id(nsMenu)
}

func TestMenuCalls(t *testing.T) {
	f := newFake(t)
	m := newMenu(f)
	f.expect("menu1 init", "menu1 setAutoenablesItems: false", "delegate1 init", "menu1 setDelegate: delegate1")
	a, c := item(f, "&A"), item(f, "C")
	f.expect()
	must(t, m.Append(a))
	created := func(n, title string) []string {
		return []string{n + ` initWithTitle:action:keyEquivalent: "` + title + `" customAction: ""`,
			n + " setKeyEquivalentModifierMask: 0", n + " setTarget: " + n, n + " setEnabled: true"}
	}
	f.expect(append(created("item1", "A"), "menu1 addItem: item1")...)
	must(t, m.Insert(c, 0))
	f.expect(append(created("item2", "C"), "menu1 insertItem:atIndex: item2 0")...)
	equal(t, "items", f.show(native(m)), "C A")
	must(t, m.Remove(a))
	f.expect("menu1 itemAtIndex: 1", "menu1 removeItemAtIndex: 1", "item1 dealloc")
	must(t, InitForNSApp(m))
	f.expect("app setMainMenu: menu1")
	a.Close()
	f.expect()
	m.Close()
	f.expect("app mainMenu", "app setMainMenu: nil", "menu1 cancelTrackingWithoutAnimation",
		"menu1 dealloc", "item2 dealloc", "delegate1 dealloc")
	c.Close()
	f.expect()
}

func TestSubmenuCalls(t *testing.T) {
	f := newFake(t)
	m, s, a := newMenu(f), submenu(f, "S"), item(f, "A")
	must(t, s.Append(a))
	f.take()
	must(t, m.Append(s))
	f.expect(`item2 initWithTitle:action:keyEquivalent: "S" no action ""`, "menu3 init", `menu3 setTitle: "S"`,
		"item2 setSubmenu: menu3", "menu3 setAutoenablesItems: false", "item2 setEnabled: true", "item2 setImage: nil",
		`item3 initWithTitle:action:keyEquivalent: "A" customAction: ""`, "item3 setKeyEquivalentModifierMask: 0",
		"item3 setTarget: item3", "item3 setEnabled: true", "menu3 addItem: item3", "delegate3 init", "menu3 setDelegate: delegate3",
		"menu1 addItem: item2")
	b := item(f, "B")
	must(t, s.Append(b))
	// The instance in the menu first, the one for context menus last.
	calls := strings.Join(f.take(), "\n")
	if first, second := strings.Index(calls, "menu3 addItem: item4"), strings.Index(calls, "menu2 addItem: item5"); first < 0 || second < first {
		t.Errorf("calls:\n%s", calls)
	}
	must(t, s.Remove(a))
	f.expect("menu3 itemAtIndex: 0", "menu3 removeItemAtIndex: 0", "item3 dealloc", "menu3 cancelTrackingWithoutAnimation",
		"menu2 itemAtIndex: 0", "menu2 removeItemAtIndex: 0", "item1 dealloc", "menu2 cancelTrackingWithoutAnimation")
	a.Close()
	must(t, m.Remove(s))
	f.expect("menu1 itemAtIndex: 0", "item2 submenu", "menu3 cancelTrackingWithoutAnimation", "delegate3 dealloc",
		"menu1 removeItemAtIndex: 0", "item2 dealloc", "menu3 dealloc", "item4 dealloc")
	s.Close()
	f.expect("menu2 cancelTrackingWithoutAnimation", "menu2 dealloc", "item5 dealloc", "delegate2 dealloc")
	b.Close()
	m.Close()
}

func TestSetterCalls(t *testing.T) {
	f := newFake(t)
	s, a := submenu(f, "S"), item(f, "A")
	must(t, s.Append(a))
	must(t, s.Append(a))
	f.take()
	a.SetText("B&b")
	f.expect("item1 setAttributedTitle: nil", `item1 setTitle: "Bb"`, "item1 submenu",
		"item2 setAttributedTitle: nil", `item2 setTitle: "Bb"`, "item2 submenu")
	equal(t, "text", a.Text(), "Bb")
	f.expect("item1 title")
	a.SetEnabled(false)
	f.expect("item1 setEnabled: false", "item2 setEnabled: false")
	equal(t, "enabled", a.IsEnabled(), false)
	f.expect("item1 isEnabled")

	key, _ := accelerator([]any{8.0, "code", "KeyC"})
	must(t, a.SetAccelerator(key))
	f.expect(`item1 setKeyEquivalent: "c"`, "item1 setKeyEquivalentModifierMask: 262144",
		`item2 setKeyEquivalent: "c"`, "item2 setKeyEquivalentModifierMask: 262144")
	bad, _ := accelerator([]any{0.0, "code", "AltLeft"})
	if a.SetAccelerator(bad) == nil {
		t.Error("no error for Alt as a key")
	}
	f.expect()

	a.SetStyledText([]muda.StyledTextPart{{Text: "&x🎉"}, {Text: "", Style: muda.TextStyleSecondary}, {Text: "y", Style: muda.TextStyleSecondary}})
	f.expect(`attributed1 initWithString: "x🎉y"`, "NSFont menuFontOfSize: 0",
		"attributed1 addAttribute:value:range: NSFontAttributeName menu font {0 4}", "NSColor secondaryLabelColor",
		"attributed1 addAttribute:value:range: NSForegroundColorAttributeName secondary color {3 1}",
		"item1 setAttributedTitle: attributed1", `item1 setTitle: "x🎉y"`, "item1 submenu",
		"item2 setAttributedTitle: attributed1", `item2 setTitle: "x🎉y"`, "item2 submenu")
	a.Close()
	s.Close()
}

// TestQuirkRemovedAcceleratorStays: upstream returns early for None.
func TestQuirkRemovedAcceleratorStays(t *testing.T) {
	f := newFake(t)
	key, _ := accelerator([]any{8.0, "code", "KeyC"})
	a := muda.NewMenuItemWithID(f, muda.NewMenuId("a"), "A", true, key)
	s := submenu(f, "S")
	must(t, s.Append(a))
	f.take()
	must(t, a.SetAccelerator(nil))
	f.expect()
	equal(t, "native key", f.objects[f.find("item1")].key, "c")
	// Another instance has none.
	must(t, s.Append(a))
	equal(t, "native key", f.objects[f.find("item2")].key, "")
	a.Close()
	s.Close()
}

func TestCheckItemCalls(t *testing.T) {
	f := newFake(t)
	s := submenu(f, "S")
	c := muda.NewCheckMenuItemWithID(f, muda.NewMenuId("c"), "C", true, true, nil)
	must(t, s.Append(c))
	f.take()
	c.SetChecked(false)
	equal(t, "checked", c.IsChecked(), false)
	c.SetChecked(true)
	equal(t, "checked", c.IsChecked(), true)
	f.expect("item1 setState: 0", "item1 state", "item1 setState: 1", "item1 state")
	s.Close()
	c.Close()
}

// The same assertions run against real NSMenuItems in appkit_darwin_test.go.
func checkModernMenuImages(t testing.TB, original *Backend) {
	t.Helper()
	b := original.WithMuda022Icons()
	if original.modernIcons {
		t.Fatal("changed other apps")
	}
	root := submenu(b, "root")
	defer root.Close()
	parent := submenu(b, "parent")
	defer parent.Close()
	tiny, e := muda.IconFromRGBA(b, make([]byte, 4*4*2), 4, 2)
	must(t, e)
	defer tiny.Close()
	tall, e := muda.IconFromRGBA(b, make([]byte, 4*40*20), 40, 20)
	must(t, e)
	defer tall.Close()
	action := muda.NewIconMenuItemWithID(b, muda.NewMenuId("id"), "Save", true, nil, nil)
	defer action.Close()
	must(t, parent.SetIconTemplated(&tiny))
	must(t, action.SetIconTemplated(&tall))
	must(t, parent.Append(action))
	must(t, root.Append(parent))
	get := func(menu id) id { return b.kit.send(menu, "itemAtIndex:", 0) }
	check := func(item id, size nsSize, template bool) {
		t.Helper()
		img := b.kit.send(item, "image")
		if img == 0 {
			t.Fatal("no image")
		}
		equal(t, "image size", b.kit.sendSize(img, "size"), size)
		equal(t, "template", b.kit.sendBool(img, "isTemplate"), template)
	}
	header := get(native(root))
	entry := get(b.kit.send(header, "submenu"))
	check(header, nsSize{4, 2}, true)
	check(entry, nsSize{36, 18}, true)
	check(get(native(parent)), nsSize{36, 18}, true)
	mirror := action.Clone()
	defer mirror.Close()
	equal(t, "shared flag", mirror.IconIsTemplate(), true)
	must(t, mirror.SetIcon(&tiny))
	equal(t, "reset flag", action.IconIsTemplate(), false)
	check(entry, nsSize{4, 2}, false)
	check(get(native(parent)), nsSize{4, 2}, false)
	must(t, parent.SetIconTemplated(nil))
	equal(t, "template without an image", parent.IconIsTemplate(), true)
	equal(t, "image removed", b.kit.send(header, "image"), id(0))
	must(t, parent.SetNativeIcon(nativeIcon("Folder")))
	equal(t, "native clears template", parent.IconIsTemplate(), false)
}

func TestIconMuda022(t *testing.T) {
	f := newFake(t)
	f.pool(func() {
		checkModernMenuImages(t, f.b)
		b := f.b.WithMuda022Icons()
		folder := f.shared("NSFolder image")
		folder.size = nsSize{64, 32}
		resized := b.nativeIconImage(*nativeIcon("Folder"))
		equal(t, "original", folder.size, nsSize{64, 32})
		equal(t, "copy", f.sendSize(resized, "size"), nsSize{36, 18})
		f.release(resized)
		folder.size = nsSize{12, 9}
		natural := b.nativeIconImage(*nativeIcon("Folder"))
		equal(t, "small image", natural, f.sharedID("NSFolder image"))
		equal(t, "dimensions", folder.size, nsSize{12, 9})
		f.release(natural)
	})
}

func TestIconCalls(t *testing.T) {
	f := newFake(t)
	w := newWorld(t, f.b, nil)
	s := submenu(f, "S")
	icon := w.icon([]any{4.0, 2.0})
	i := muda.NewIconMenuItemWithID(f, muda.NewMenuId("i"), "I", true, icon, nil)
	must(t, s.Append(i))
	calls := f.take()
	must(t, i.SetIcon(icon))
	// 18 points high, the width in proportion.
	f.expect("image2 initWithData: 4x2 png", "image2 setSize: {36 18}", "item1 setImage: image2", "image1 dealloc")
	if joined := strings.Join(calls, "\n"); !strings.HasSuffix(joined, "image1 setSize: {36 18}\nitem1 setImage: image1\nmenu1 addItem: item1") {
		t.Errorf("creation:\n%s", joined)
	}
	must(t, i.SetIcon(nil))
	f.expect("item1 setImage: nil", "image2 dealloc")
	must(t, i.SetNativeIcon(nativeIcon("Folder")))
	f.expect("NSImage imageNamed: NSImageNameFolder", "NSFolder image setSize: {18 18}", "item1 setImage: NSFolder image")
	must(t, i.SetNativeIcon(nativeIcon("no such icon")))
	f.expect(`NSImage imageNamed: "no such icon"`, "item1 setImage: nil")
	equal(t, "the shared image", f.shared("NSFolder image").size, nsSize{18, 18}) // quirk
	icon.Close()
	i.Close()
	s.Close()
}

// TestIconWithoutImage: upstream panics.
func TestIconWithoutImage(t *testing.T) {
	f := newFake(t)
	s := submenu(f, "S")
	empty, bad := muda.IconFromRGBA(f.b, nil, 0, 0)
	if bad != nil {
		t.Fatal(bad)
	}
	i := muda.NewIconMenuItemWithID(f, muda.NewMenuId("i"), "I", true, &empty, nil)
	if err := s.Append(i); err == nil || err.Error() != "an icon of 0 by 0 pixels cannot be an image" {
		t.Errorf("error = %v", err)
	}
	equal(t, "items", len(s.Items()), 0)
	must(t, i.SetIcon(nil))
	must(t, s.Append(i))
	f.take()
	if err := i.SetIcon(&empty); err == nil || err.Error() != "an icon of 0 by 0 pixels cannot be an image" {
		t.Errorf("error = %v", err)
	}
	f.expect()
	u := submenu(f, "U")
	must(t, u.SetIcon(&empty)) // it has no native item yet
	m := newMenu(f)
	if m.Append(u) == nil {
		t.Error("a submenu with an empty icon was added")
	}
	good := newWorld(t, f.b, nil).icon([]any{2.0, 2.0})
	f.badImages = true
	if err := i.SetIcon(good); err == nil || err.Error() != "AppKit does not accept the image of the icon" {
		t.Errorf("error = %v", err)
	}
	must(t, u.Append(i)) // without the icon that was refused

	// An item in several menus: a refused icon changes none of its native items, and the item keeps the old
	// one. A good one changes all of them, with one image.
	f.badImages = false
	must(t, i.SetIcon(good))
	old := f.objects[f.b.itemsOf(t, i)[0]].image
	f.take()
	f.badImages = true
	if i.SetIcon(good) == nil || i.SetIcon(&empty) == nil {
		t.Error("no error")
	}
	if calls := strings.Join(f.take(), "\n"); strings.Contains(calls, "setImage:") {
		t.Errorf("calls %s", calls)
	}
	f.badImages = false
	third := submenu(f, "third")
	must(t, third.Append(i))
	copies := f.b.itemsOf(t, i)
	equal(t, "native items", len(copies), 3)
	equal(t, "images that stayed", f.objects[copies[0]].image == old && f.objects[copies[1]].image == old, true)
	equal(t, "image of a new native item", f.objects[copies[2]].image != 0, true)
	f.take()
	must(t, i.SetIcon(good))
	equal(t, "images made", strings.Count(strings.Join(f.take(), "\n"), "initWithData:"), 1)
	for _, c := range copies {
		equal(t, "image", f.objects[c].image, f.objects[copies[0]].image)
	}
	third.Close()
	for _, c := range []interface{ Close() }{good, &empty, i, s, u, m} {
		c.Close()
	}
	if _, err := muda.IconFromRGBA(f.b, make([]byte, 5), 1, 1); err == nil {
		t.Error("no error for five bytes")
	}
	huge := &PlatformIcon{rgba: muda.RgbaIcon{Width: 1 << 31, Height: 1 << 31}}
	if _, err := huge.toPNG(); err == nil {
		t.Error("no error for an icon whose size overflows")
	}
	if icon, err := f.b.IconFromRGBA(nil, 1, 1); icon != nil || err == nil {
		t.Errorf("icon %v, error %v", icon, err)
	}
	equal(t, "String", (&PlatformIcon{rgba: muda.RgbaIcon{RGBA: []byte{1, 2, 3, 4}, Width: 1, Height: 1}}).String(),
		"PlatformIcon(RgbaIcon { rgba: [1, 2, 3, 4], width: 1, height: 1 })")
}

func TestPredefinedItemCalls(t *testing.T) {
	f := newFake(t)
	s := submenu(f, "S")
	f.take()
	add := func(p *muda.PredefinedMenuItem) {
		f.take() // the name of the application, which no other text needs either
		must(t, s.Append(p))
		p.Close()
	}
	add(muda.NewSeparator(f, testOS, 0))
	f.expect("NSMenuItem separatorItem", "item1 setEnabled: true", "menu1 addItem: item1")
	add(muda.NewSectionHeader(f, testOS, 0, "&Head"))
	f.expect(`NSMenuItem sectionHeaderWithTitle: "Head"`, "item2 setEnabled: false", "menu1 addItem: item2")
	f.macOS13 = true
	add(muda.NewSectionHeader(f, testOS, 0, "&Head"))
	f.expect(`item3 initWithTitle:action:keyEquivalent: "Head" no action ""`, "item3 setKeyEquivalentModifierMask: 0",
		"item3 setEnabled: false", "menu1 addItem: item3")
	add(muda.NewAbout(f, testOS, 0, ptr("About"), nil))
	f.expect(`item4 initWithTitle:action:keyEquivalent: "About" customShowAboutPanel: ""`, "item4 setKeyEquivalentModifierMask: 0",
		"item4 setTarget: item4", "item4 setEnabled: true", "menu1 addItem: item4")
	add(muda.NewServices(f, testOS, 0, nil))
	f.expect(`item5 initWithTitle:action:keyEquivalent: "Services" no action ""`, "item5 setKeyEquivalentModifierMask: 0",
		"item5 setEnabled: true", "menu2 init", "app setServicesMenu: menu2", "item5 setSubmenu: menu2", "menu1 addItem: item5")
	removeAt(t, s, 4)
	f.expect("menu1 itemAtIndex: 4", "item5 submenu", "app servicesMenu", "app setServicesMenu: nil",
		"menu1 removeItemAtIndex: 4", "item5 dealloc", "menu2 dealloc", "menu1 cancelTrackingWithoutAnimation")
	s.Close()
}

// TestServicesMenus: each instance has a menu of its own, and only the last one is that of the
// application. Removal of an older one leaves that slot alone.
func TestServicesMenus(t *testing.T) {
	f := newFake(t)
	m, s := newMenu(f), submenu(f, "S")
	p := muda.NewServices(f, testOS, 0, nil)
	must(t, s.Append(p))
	must(t, m.Append(s))
	slot := func() string { return f.nameOf(f.shared("app").slots["servicesMenu"]) }
	last := slot()
	must(t, s.Append(p))
	if slot() == last {
		t.Error("the new services item did not bring a menu")
	}
	last = slot()
	removeAt(t, s, 0)
	equal(t, "services menu", slot(), last)
	must(t, m.Remove(s))
	equal(t, "services menu", slot(), last)
	p.Close()
	s.Close()
	equal(t, "services menu", slot(), "nil")
	m.Close()
}

func TestMenusOfTheApplication(t *testing.T) {
	f := newFake(t)
	bar, other, s := newMenu(f), newMenu(f), submenu(f, "S")
	f.take()
	must(t, SetAsWindowsMenuForNSApp(s))
	f.expect("app mainMenu")
	must(t, InitForNSApp(bar))
	must(t, SetAsHelpMenuForNSApp(s))
	f.expect("app setMainMenu: menu1", "app mainMenu", "menu1 delegate")
	must(t, other.Append(s))
	must(t, bar.Append(s))
	must(t, bar.Append(s))
	f.take()
	must(t, SetAsWindowsMenuForNSApp(s))
	must(t, SetAsHelpMenuForNSApp(s))
	// menu3 is the context menu of s, menu4 the one in other.
	f.expect("app mainMenu", "menu1 delegate", "app setWindowsMenu: menu5", "app mainMenu", "menu1 delegate", "app setHelpMenu: menu5")

	must(t, RemoveForNSApp(other)) // quirk: it is not other that is the menu bar
	f.expect("app setMainMenu: nil")
	must(t, InitForNSApp(bar))

	// Not a menu of ours, as another library would have.
	theirs, _ := f.make("NSMenu", "menu", 1)
	f.pool(func() { f.send(f.sharedID("app"), "setMainMenu:", theirs) })
	f.take()
	must(t, SetAsWindowsMenuForNSApp(s))
	f.expect("app mainMenu", "menu7 delegate")
	delegate, _ := f.make("NSObject", "object", 1)
	f.objects[theirs].delegate = delegate
	must(t, SetAsWindowsMenuForNSApp(s))
	f.expect("app mainMenu", "menu7 delegate")
	f.release(delegate)
	f.release(theirs)
	f.take()

	s.Close() // Still in both menus, so this is not the end of it.
	f.expect()
	other.Close()
	bar.Close()
	// Quirk: s is gone, but not from the application, because it left the menu bar first.
	slots := f.shared("app").slots
	equal(t, "Windows menu", f.nameOf(slots["windowsMenu"]), "menu5")
	equal(t, "Help menu", f.nameOf(slots["helpMenu"]), "menu5")
	equal(t, "menu bar", slots["mainMenu"], theirs)
}

// TestSubmenuLeavesTheApplication: closing a submenu that is the Windows and Help menu clears the slots.
func TestSubmenuLeavesTheApplication(t *testing.T) {
	f := newFake(t)
	bar := newMenu(f)
	s := submenu(f, "S")
	must(t, bar.Append(s))
	must(t, InitForNSApp(bar))
	must(t, SetAsWindowsMenuForNSApp(s))
	must(t, SetAsHelpMenuForNSApp(s))
	f.take()
	// The destructor of the item runs while its instances are still there.
	kind := muda.MenuItemKindSubmenu{Item: s}
	ref := kind.Platform()
	ref.Item().Destroy(nil)
	ref.Close()
	f.expect("app windowsMenu", "app setWindowsMenu: nil", "app helpMenu", "app setHelpMenu: nil")
	s.Close()
	bar.Close()
}

// TestPlatformItemOnItsOwn has what the shared types never ask for.
func TestPlatformItemOnItsOwn(t *testing.T) {
	f := newFake(t)
	platform := func(kind muda.MenuItemKind) *PlatformMenuItem {
		ref := kind.Platform()
		defer ref.Close()
		return ref.Item().(*PlatformMenuItem)
	}
	m, s, a := newMenu(f), submenu(f, "S"), item(f, "a")
	c := muda.NewCheckMenuItemWithID(f, muda.NewMenuId("c"), "c", true, true, nil)
	pa, pc := platform(normal(a)), platform(muda.MenuItemKindCheck{Item: c})
	report := func(p *PlatformMenuItem) string {
		text, hasText := p.Text()
		enabled, hasEnabled := p.IsEnabled()
		checked, hasChecked := p.IsChecked()
		return fmt.Sprint(text, hasText, enabled, hasEnabled, checked, hasChecked)
	}
	equal(t, "without an instance", report(pc), "false false false false false")
	must(t, s.Append(a))
	must(t, s.Append(c))
	equal(t, "with one", report(pc), "ctrue true true true true")
	pa.Destroy(nil) // not a submenu
	must(t, m.Append(s))
	children := s.Items()
	platform(muda.MenuItemKindSubmenu{Item: s}).Destroy(children)
	equal(t, "instances of a child", len(pa.nsMenuItems), 0)
	for _, child := range children {
		child.Close()
	}
	for _, c := range []interface{ Close() }{m, s, a, c} {
		c.Close()
	}
}

// TestServicesItemWithoutMenu: something else took the menu away.
func TestServicesItemWithoutMenu(t *testing.T) {
	f := newFake(t)
	s, p := submenu(f, "S"), muda.NewServices(f, testOS, 0, nil)
	must(t, s.Append(p))
	f.pool(func() {
		f.send(f.find("item1"), "setSubmenu:", id(0))
		f.send(f.names["app"], "setServicesMenu:", id(0))
	})
	f.take()
	must(t, s.Remove(p))
	f.expect("menu1 itemAtIndex: 0", "item1 submenu", "menu1 removeItemAtIndex: 0", "item1 dealloc", "menu1 cancelTrackingWithoutAnimation")
	p.Close()
	s.Close()
}

// TestQuirkFailedChildLeaks: a submenu that has an item with a key AppKit does not know cannot be added.
// Upstream leaves the instances of the items before it behind. AppKit does not see them.
func TestQuirkFailedChildLeaks(t *testing.T) {
	f := newFake(t)
	m, s, a, b := newMenu(f), submenu(f, "S"), item(f, "A"), item(f, "B")
	must(t, s.Append(a))
	must(t, s.Append(b))
	bad, _ := accelerator([]any{0.0, "code", "AltLeft"})
	if b.SetAccelerator(bad) == nil {
		t.Error("no error")
	}
	if m.Append(s) == nil {
		t.Error("no error")
	}
	equal(t, "items", f.show(native(m)), "")
	must(t, m.Append(a))
	f.take()
	a.SetEnabled(false)
	// item4 is the one left behind.
	f.expect("item5 setEnabled: false", "item1 setEnabled: false", "item4 setEnabled: false")
	for _, c := range []interface{ Close() }{m, s, a, b} {
		c.Close()
	}
	f.leaks = 1
}

// TestPNG: the pixels of an opaque image, which still has an alpha channel, as the image crate writes it.
func TestPNG(t *testing.T) {
	pixels := []byte{1, 2, 3, 255, 4, 5, 6, 255, 7, 8, 9, 255, 10, 11, 12, 255}
	data, err := (&PlatformIcon{rgba: muda.RgbaIcon{RGBA: pixels, Width: 2, Height: 2}}).toPNG()
	must(t, err)
	const colorType, rgba = 25, 6
	equal(t, "colour type", data[colorType], byte(rgba))
	img, err := png.Decode(bytes.NewReader(data))
	must(t, err)
	equal(t, "pixels", fmt.Sprint(img.(*image.NRGBA).Pix), fmt.Sprint(pixels))
}

func TestAppName(t *testing.T) {
	f := newFake(t)
	if name, ok := f.b.AppName(); ok {
		t.Errorf("name %q", name)
	}
	f.shared("running application").text = "Notes"
	name, ok := f.b.AppName()
	equal(t, "name", name, "Notes")
	equal(t, "ok", ok, true)
}

func TestThreads(t *testing.T) {
	f := newFake(t)
	s, a := submenu(f, "S"), item(f, "A")
	f.offMainThread = true
	if err := s.Append(a); err == nil || err.Error() != "can only create menu item on the main thread" {
		t.Errorf("error %v", err)
	}
	m, err := muda.NewMenu(f)
	if m != nil || !errors.Is(err, errNotOnMainThread) {
		t.Errorf("menu %v, error %v", m, err)
	}
	x, err := muda.NewSubmenu(f, "x", true)
	if x != nil || !errors.Is(err, errNotOnMainThread) {
		t.Errorf("submenu %v, error %v", x, err)
	}
	ran := 0
	f.b.DispatchOnMainThread(func() { ran++ })
	equal(t, "ran at once", ran, 0)
	f.offMainThread = false
	f.drain()
	equal(t, "ran later", ran, 1)
	f.b.DispatchOnMainThread(func() { ran++; f.send(f.names["app"], "mainMenu") })
	equal(t, "ran at once", ran, 2)
	f.drain()
	equal(t, "ran once", ran, 2)
	a.Close()
	s.Close()
}

// TestStripsMnemonics is strips_mnemonics of util.rs.
func TestStripsMnemonics(t *testing.T) {
	for in, want := range map[string]string{"H&ello": "Hello", "H&&ello": "H&ello", "H&&&ello": "H&ello",
		"Settings && Preferences": "Settings & Preferences", "&File": "File", "Fi&le": "File",
		"Quit&": "Quit", "&&&x": "&x", "&&&&": "&&", "Größe &🎉": "Größe 🎉", "": ""} {
		equal(t, in, stripMnemonic(in), want)
	}
}

// TestFailedChildKeepsNothingElse: what does not answer clicks itself has no cycle, so closing the item
// frees also what was left behind.
func TestFailedChildKeepsNothingElse(t *testing.T) {
	f := newFake(t)
	m, s, inner, bad := newMenu(f), submenu(f, "S"), submenu(f, "Inner"), item(f, "bad")
	separator := muda.NewSeparator(f, testOS, 0)
	must(t, s.Append(separator))
	must(t, s.Append(inner))
	must(t, s.Append(bad))
	key, _ := accelerator([]any{0.0, "code", "AltLeft"})
	_ = bad.SetAccelerator(key)
	if m.Append(s) == nil {
		t.Error("no error")
	}
	for _, c := range []interface{ Close() }{m, s, bad, separator, inner} {
		c.Close()
	}
}
