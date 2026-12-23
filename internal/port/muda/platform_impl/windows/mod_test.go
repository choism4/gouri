// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
)

func newItem(b muda.PlatformBackend, id string) *muda.MenuItem {
	return muda.NewMenuItemWithID(b, muda.NewMenuId(id), id, true, nil)
}

func newSub(b muda.PlatformBackend, id string, items ...muda.IsMenuItem) *muda.Submenu {
	return made(muda.NewSubmenuWithIDAndItems(b, muda.NewMenuId(id), id, true, items))
}

func newMenuOf(b muda.PlatformBackend, items ...muda.IsMenuItem) *muda.Menu {
	return made(muda.NewMenuWithItems(b, items))
}

func made[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func closeEach(closers ...interface{ Close() }) {
	for _, c := range closers {
		c.Close()
	}
}

func native(menu muda.ContextMenu) (m *PlatformMenu, i *PlatformMenuItem) {
	_ = menu.WithPlatform(func(c muda.PlatformContainer) {
		m, _ = c.(*PlatformMenu)
		i, _ = c.(*PlatformMenuItem)
	})
	return m, i
}

// rowOf returns the command id of a row.
func (s *fakeSys) rowOf(menu HMENU, position int) uintptr {
	return uintptr(s.objects[menu].rows[position].id)
}

func (s *fakeSys) click(w *fakeWindow, menu HMENU, position int) {
	s.send(w, WM_COMMAND, s.rowOf(menu, position), 0)
}

func events() (out []string) {
	for {
		e, ok := muda.MenuEventReceiver().TryRecv()
		if !ok {
			return out
		}
		out = append(out, e.ID().String())
	}
}

func equal[T comparable](t testing.TB, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func equalList(t testing.TB, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

func TestAttach(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	menu := made(muda.NewMenu(b))
	defer menu.Close()
	s.expect("Create(menu1)", "Create(popup1)")
	must(t, InitForHwndWithTheme(menu, w.number, muda.MenuThemeLight))
	s.expect("SetWindowSubclass(window1, 200)", "SetMenu(window1, menu1)", "DrawMenuBar(window1)")

	sub := made(muda.NewSubmenu(b, "&Sub", false))
	defer sub.Close()
	s.expect("Create(menu2)", "Create(popup2)")
	must(t, menu.Append(sub))
	s.expect(`AppendMenu(menu1, 0x11, menu2, "&Sub")`, `AppendMenu(popup1, 0x11, menu2, "&Sub")`, "DrawMenuBar(window1)")

	accelerator, err := muda.ParseAcceleratorFor("Ctrl+Shift+A", muda.TargetOSWindows)
	must(t, err)
	check := muda.NewCheckMenuItem(b, "Check", false, true, &accelerator)
	defer check.Close()
	must(t, menu.Insert(check, 0))
	s.expect("CreateAcceleratorTable(d+41)",
		`InsertMenu(menu1, 0, 0x409, item, "Check\tCtrl+Shift+A")`, `InsertMenu(popup1, 0, 0x409, item, "Check\tCtrl+Shift+A")`,
		"DrawMenuBar(window1)")

	separator := muda.NewSeparator(b, muda.TargetOSWindows, 0)
	defer separator.Close()
	must(t, sub.Append(separator))
	s.expect(`AppendMenu(menu2, 0x800, item, "")`, `AppendMenu(popup2, 0x800, item, "")`) // no window is redrawn

	icon := muda.NewIconMenuItemWithNativeIcon(b, "Icon", true, ptr(muda.NativeIconFromKind(muda.NativeIconFolder)), nil)
	defer icon.Close()
	must(t, sub.Append(icon))
	s.expect(`AppendMenu(menu2, 0x0, item, "Icon")`, `AppendMenu(popup2, 0x0, item, "Icon")`,
		"SHGetStockIconInfo(3, 0x101)", "CreateDIBSection(bitmap1)", "DrawIcon(icon1, 0, 0, 16, 16, 3)", "DestroyIcon(icon1)",
		"SetMenuItemInfo(menu2, item, bitmap1)", "SetMenuItemInfo(popup2, item, bitmap1)")
	must(t, menu.Append(icon))
	s.expect(`AppendMenu(menu1, 0x0, item, "Icon")`, `AppendMenu(popup1, 0x0, item, "Icon")`, // the bitmap is there already
		"SetMenuItemInfo(menu1, item, bitmap1)", "SetMenuItemInfo(popup1, item, bitmap1)", "DrawMenuBar(window1)")

	m, _ := native(menu)
	want := "[Check\tCtrl+Shift+A+! &Sub![--- Icon*] Icon]" // see TestQuirkItemInMenuAndSubmenu
	equal(t, "bar", s.shape(m.hmenu.handle), want)
	equal(t, "popup", s.shape(Hpopupmenu(menu)), want)

	removed, err := menu.RemoveAt(0)
	if err != nil || removed == nil {
		t.Fatalf("removed %v, %v", removed, err)
	}
	removed.Close()
	s.expect("RemoveMenu(menu1, item)", "RemoveMenu(popup1, item)", "DrawMenuBar(window1)", "DestroyAcceleratorTable(table1)")
	must(t, sub.Remove(separator))
	s.expect("RemoveMenu(menu2, item)", "RemoveMenu(popup2, item)")
}

func TestMenuBarOfAWindow(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w, other := s.newWindow(), s.newWindow()
	menu := newMenuOf(b)
	defer menu.Close()
	s.take()

	for name, call := range map[string]func(*muda.Menu, HWND) error{
		"RemoveForHwnd": RemoveForHwnd, "HideForHwnd": HideForHwnd, "ShowForHwnd": ShowForHwnd,
		"SetThemeForHwnd": func(m *muda.Menu, w HWND) error { return SetThemeForHwnd(m, w, muda.MenuThemeDark) },
	} {
		equal(t, name, call(menu, w.number), muda.ErrNotInitialized)
	}
	equal(t, "IsVisibleOnHwnd", IsVisibleOnHwnd(menu, w.number), false)
	s.expect()

	must(t, InitForHwnd(menu, w.number))
	s.expect("SetWindowSubclass(window1, 200)", "SetMenu(window1, menu1)", "DrawMenuBar(window1)")
	equal(t, "second InitForHwnd", InitForHwnd(menu, w.number), muda.ErrAlreadyInitialized)
	equal(t, "IsVisibleOnHwnd", IsVisibleOnHwnd(menu, w.number), true)
	equal(t, "IsVisibleOnHwnd of the other window", IsVisibleOnHwnd(menu, other.number), false)
	s.expect()
	must(t, HideForHwnd(menu, w.number))
	s.expect("SetMenu(window1, 0)", "DrawMenuBar(window1)")
	equal(t, "IsVisibleOnHwnd", IsVisibleOnHwnd(menu, w.number), false)
	must(t, ShowForHwnd(menu, w.number))
	s.expect("SetMenu(window1, menu1)", "DrawMenuBar(window1)")

	// One menu can be on several windows. All of them are redrawn.
	must(t, InitForHwnd(menu, other.number))
	s.take()
	item := newItem(b, "item")
	defer item.Close()
	must(t, menu.Append(item))
	s.expect(`AppendMenu(menu1, 0x0, item, "item")`, `AppendMenu(popup1, 0x0, item, "item")`, "DrawMenuBar(window1)", "DrawMenuBar(window2)")
	must(t, RemoveForHwnd(menu, w.number))
	s.expect("RemoveWindowSubclass(window1, 200)", "SetMenu(window1, 0)", "DrawMenuBar(window1)")

	menu.Close()
	s.expect("RemoveWindowSubclass(window2, 200)", "SetMenu(window2, 0)", "DrawMenuBar(window2)",
		"RemoveMenu(popup1, item)", "RemoveMenu(menu1, item)", "DestroyMenu(menu1)", "DestroyMenu(popup1)")
	equal(t, "InitForHwnd of a closed menu", InitForHwnd(menu, w.number), muda.ErrClosed)
}

// Upstream shows a menu there whose items do nothing.
func TestWindowOfAnotherThread(t *testing.T) {
	s := newFakeSys(t)
	w := s.newWindow()
	w.foreign = true
	item := newItem(s.backend(), "item")
	menu := newMenuOf(s.backend(), item)
	defer closeEach(menu, item)
	s.take()
	equal(t, "InitForHwnd", InitForHwnd(menu, w.number), ErrNotAWindowOfThisThread)
	AttachMenuSubclassForHwnd(menu, w.number)
	equal(t, "ShowContextMenuForHwnd", ShowContextMenuForHwnd(menu, w.number, nil), false)
	s.expect()
}

// Quirk: root menus share the subclass of a window. The second takes it over, and removing either of
// them removes it.
func TestQuirkTwoMenusOnOneWindow(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	first, second := newItem(b, "first"), newItem(b, "second")
	m1, m2 := newMenuOf(b, first), newMenuOf(b, second)
	m3 := newMenuOf(b)
	defer closeEach(m1, m2, m3, first, second)
	must(t, InitForHwnd(m1, w.number))
	must(t, InitForHwnd(m2, w.number))
	s.click(w, Hpopupmenu(m1), 0)
	s.click(w, Hpopupmenu(m2), 0)
	equalList(t, "events", events(), "second")
	equal(t, "commands that reached the window", len(w.take()), 1)

	// The theme goes to the menu that has the subclass.
	must(t, SetThemeForHwnd(m1, w.number, muda.MenuThemeDark))
	n1, _ := native(m1)
	n2, _ := native(m2)
	equal(t, "IsVisibleOnHwnd for a menu that is not on the window", IsVisibleOnHwnd(m3, w.number), false)
	equal(t, "theme of the first menu", n1.windows.get(w.number).theme, muda.MenuThemeAuto)
	equal(t, "theme of the second menu", n2.windows.get(w.number).theme, muda.MenuThemeDark)

	must(t, RemoveForHwnd(m1, w.number))
	equal(t, "IsVisibleOnHwnd of the second menu", IsVisibleOnHwnd(m2, w.number), false)
	s.click(w, Hpopupmenu(m2), 0)
	equalList(t, "events", events())
}

func TestTextAndState(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	accelerator, err := muda.ParseAcceleratorFor("F5", muda.TargetOSWindows)
	must(t, err)
	item := muda.NewMenuItem(b, "x\ty", false, nil)
	check := muda.NewCheckMenuItem(b, "&Check", true, false, &accelerator)
	defer closeEach(item, check)
	equal(t, "text before it is in a menu", item.Text(), "x\ty")
	equal(t, "IsEnabled before it is in a menu", item.IsEnabled(), false)
	equal(t, "IsChecked before it is in a menu", check.IsChecked(), false)
	menu := newMenuOf(b, item, check)
	sub := newSub(b, "sub", check)
	defer closeEach(sub, menu)
	s.take()
	equal(t, "text with a tab", item.Text(), "x")
	equal(t, "text with an accelerator", check.Text(), "&Check")
	equal(t, "IsEnabled", item.IsEnabled(), false)
	s.expect()

	must(t, item.SetText("new"))
	s.expect(`SetMenuItemInfo(menu1, item, "new")`, `SetMenuItemInfo(popup1, item, "new")`)
	must(t, item.SetEnabled(true))
	s.expect("EnableMenuItem(menu1, item, 0)", "EnableMenuItem(popup1, item, 0)")
	equal(t, "IsEnabled", item.IsEnabled(), true)
	must(t, item.SetEnabled(false)) // not grayed, unlike the state it was attached with
	s.expect("EnableMenuItem(menu1, item, 2)", "EnableMenuItem(popup1, item, 2)")
	equal(t, "IsEnabled", item.IsEnabled(), false)

	must(t, check.SetText("other"))
	s.expect(`SetMenuItemInfo(menu1, item, "other\tF5")`, `SetMenuItemInfo(popup1, item, "other\tF5")`,
		`SetMenuItemInfo(menu2, item, "other\tF5")`, `SetMenuItemInfo(popup2, item, "other\tF5")`)
	equal(t, "IsChecked", check.IsChecked(), false)
	must(t, check.SetChecked(true))
	s.expect("CheckMenuItem(menu1, item, 8)", "CheckMenuItem(popup1, item, 8)", "CheckMenuItem(menu2, item, 8)", "CheckMenuItem(popup2, item, 8)")
	equal(t, "IsChecked", check.IsChecked(), true)
	must(t, check.SetChecked(false))
	equal(t, "IsChecked", check.IsChecked(), false)
	s.take()

	must(t, check.SetAccelerator(nil))
	s.expect(`SetMenuItemInfo(menu1, item, "other")`, `SetMenuItemInfo(popup1, item, "other")`,
		`SetMenuItemInfo(menu2, item, "other")`, `SetMenuItemInfo(popup2, item, "other")`, "DestroyAcceleratorTable(table1)")
	must(t, check.SetStyledText([]muda.StyledTextPart{{Text: "sty"}, {Text: "led"}}))
	equal(t, "styled text", check.Text(), "styled")
}

// Quirk: Windows looks for a command id in the submenu of a row before the rows that follow. So for an
// item that is in both, everything changes the one in the submenu, and the other is even left behind.
func TestQuirkItemInMenuAndSubmenu(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	item := newItem(b, "item")
	sub := newSub(b, "sub", item)
	menu := newMenuOf(b, sub, item)
	defer closeEach(item, sub, menu)
	m, _ := native(menu)
	must(t, item.SetText("new"))
	equal(t, "bar", s.shape(m.hmenu.handle), "[sub[new] item]")
	must(t, menu.Remove(item))
	equal(t, "bar after the removal", s.shape(m.hmenu.handle), "[sub[] item]")
	equal(t, "popup of the submenu", s.shape(Hpopupmenu(sub)), "[new]")
}

func (s *fakeSys) keys(menu *muda.Menu) string {
	table := Haccel(menu)
	if table == 0 {
		return ""
	}
	var keys []string
	for _, a := range s.get("Haccel", table, "table").accels {
		keys = append(keys, fmt.Sprintf("%x", a.Key))
	}
	return strings.Join(keys, " ")
}

func setKey(t testing.TB, item *muda.MenuItem, key string) {
	t.Helper()
	a, err := muda.ParseAcceleratorFor(key, muda.TargetOSWindows)
	must(t, err)
	must(t, item.SetAccelerator(&a))
}

// The tables of the root menus follow items into and out of submenus.
func TestAcceleratorTables(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	i, j := newItem(b, "i"), newItem(b, "j")
	setKey(t, i, "KeyI")
	setKey(t, j, "KeyJ")
	inner := newSub(b, "inner", j, i)
	outer := newSub(b, "outer", inner, i)
	menu, other := newMenuOf(b, outer), newMenuOf(b)
	defer closeEach(menu, other, outer, inner, i, j)
	equal(t, "menu", s.keys(menu), "49 4a") // the older item first
	equal(t, "other", s.keys(other), "")
	must(t, other.Append(inner))
	equal(t, "other", s.keys(other), "49 4a")

	made := s.counts["table"]
	must(t, menu.Append(i)) // the third way to i
	equal(t, "new tables for an item that is in it already", s.counts["table"]-made, 0)
	must(t, menu.Remove(i))
	must(t, outer.Remove(i))
	equal(t, "menu, as i is still in inner", s.keys(menu), "49 4a")
	must(t, inner.Remove(i))
	equal(t, "menu", s.keys(menu), "4a")
	equal(t, "other", s.keys(other), "4a")

	setKey(t, j, "KeyK")
	equal(t, "menu", s.keys(menu), "4b")
	equal(t, "other", s.keys(other), "4b")
	must(t, j.SetEnabled(false))
	equal(t, "menu", s.keys(menu), "4b")

	super, err := muda.ParseAcceleratorFor("Super+KeyL", muda.TargetOSWindows)
	must(t, err)
	s.take()
	if err := j.SetAccelerator(&super); err == nil || !strings.Contains(err.Error(), `"Windows accelerator modifier: Modifiers(META)"`) {
		t.Errorf("SetAccelerator with the Windows key: %v", err)
	}
	s.expect()
	equal(t, "menu", s.keys(menu), "4b")

	must(t, menu.Remove(outer))
	equal(t, "menu", s.keys(menu), "")
	must(t, j.SetAccelerator(nil))
	equal(t, "other", s.keys(other), "")
	setKey(t, j, "KeyM")
	must(t, menu.Append(outer))
	other.Close() // j is still in menu
	equal(t, "menu", s.keys(menu), "4d")
}

func TestAttachWithAnUnsupportedAccelerator(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	accelerator, err := muda.ParseAcceleratorFor("Super+KeyL", muda.TargetOSWindows)
	must(t, err)
	item := muda.NewMenuItem(b, "item", true, &accelerator)
	menu := newMenuOf(b)
	defer closeEach(menu, item)
	s.take()
	if err := menu.Append(item); err == nil {
		t.Error("no error")
	}
	s.expect()
	equal(t, "items", len(menu.Items()), 0)
}

func TestCommands(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	item := newItem(b, "item")
	check := muda.NewCheckMenuItemWithID(b, muda.NewMenuId("check"), "check", true, false, nil)
	sub := newSub(b, "sub", check)
	menu := newMenuOf(b, item, sub)
	defer closeEach(menu, sub, check, item)
	must(t, InitForHwnd(menu, w.number))
	popup := Hpopupmenu(menu)
	s.click(w, popup, 0)
	s.click(w, Hpopupmenu(sub), 0)
	equalList(t, "events", events(), "item", "check")
	equal(t, "IsChecked", check.IsChecked(), true)
	s.click(w, Hpopupmenu(sub), 0)
	equal(t, "IsChecked", check.IsChecked(), false)
	equalList(t, "events", events(), "check")
	equal(t, "messages that reached the window", len(w.take()), 0)

	s.send(w, WM_COMMAND, 7, 0)
	equalList(t, "messages that reached the window", w.take(), "0x111 7")

	// Quirk: only 16 bits of the id come back.
	_, _ = menu, sub
	s.send(w, WM_COMMAND, s.rowOf(popup, 0)|0x10000, 0) // the high word says that it was an accelerator
	equalList(t, "events", events(), "item")

	must(t, RemoveForHwnd(menu, w.number))
	s.click(w, popup, 0)
	equal(t, "messages that reached the window", len(w.take()), 1)

	// Without a menu bar, for example for a tray icon. A submenu has a subclass of its own.
	AttachMenuSubclassForHwnd(sub, w.number)
	s.click(w, Hpopupmenu(sub), 0)
	s.click(w, popup, 0)
	AttachMenuSubclassForHwnd(menu, w.number)
	AttachMenuSubclassForHwnd(menu, w.number)
	s.click(w, popup, 0)
	equalList(t, "events", events(), "check", "item")
	s.take()
	DetachMenuSubclassFromHwnd(menu, w.number)
	DetachMenuSubclassFromHwnd(sub, w.number)
	s.expect("RemoveWindowSubclass(window1, 200)", "RemoveWindowSubclass(window1, 202)")
	s.click(w, popup, 0)
	equalList(t, "events", events())
}

func TestQuirkCommandIDsHave16Bits(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	item := newItem(b, "item")
	menu := newMenuOf(b, item)
	defer closeEach(menu, item)
	AttachMenuSubclassForHwnd(menu, w.number)
	menu.Items()[0].Close()
	ref := platformItemOf(menu, 0)
	defer func(id uint32) { ref.id = id }(ref.id)
	ref.id |= 0x10000 // as if 65536 items had been made before
	s.send(w, WM_COMMAND, uintptr(ref.id), 0)
	equalList(t, "events", events())
	equal(t, "messages that reached the window", len(w.take()), 1)
}

func platformItemOf(menu *muda.Menu, position int) *PlatformMenuItem {
	m, _ := native(menu)
	return platformItem(m.children[position])
}

func TestPredefinedItems(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	type maker = func(muda.PlatformBackend, muda.TargetOS, int, *string) *muda.PredefinedMenuItem
	for _, c := range []struct {
		name string
		make maker
		want []string
	}{
		{"copy", muda.NewCopy, []string{"SendInput(+11 +43 -43 -11)"}},
		{"cut", muda.NewCut, []string{"SendInput(+11 +58 -58 -11)"}},
		{"paste", muda.NewPaste, []string{"SendInput(+11 +56 -56 -11)"}},
		{"select all", muda.NewSelectAll, []string{"SendInput(+11 +41 -41 -11)"}},
		{"undo", muda.NewUndo, []string{"SendInput(+11 +5a -5a -11)"}},
		{"redo", muda.NewRedo, []string{"SendInput(+11 +59 -59 -11)"}},
		{"minimize", muda.NewMinimize, []string{"ShowWindow(window1, 6)"}},
		{"maximize", muda.NewMaximize, []string{"ShowWindow(window1, 3)"}},
		{"hide", muda.NewHide, []string{"ShowWindow(window1, 0)"}},
		{"quit", muda.NewQuit, []string{"PostQuitMessage(0)"}},
		{"fullscreen", muda.NewFullscreen, nil},
		{"services", muda.NewServices, nil},
		{"about without metadata", func(b muda.PlatformBackend, os muda.TargetOS, gtk int, text *string) *muda.PredefinedMenuItem {
			return muda.NewAbout(b, os, gtk, text, nil)
		}, nil},
		{"close window", muda.NewCloseWindow, []string{"SendMessage(window1, 0x10, 0, 0)"}},
	} {
		item := c.make(b, muda.TargetOSWindows, 0, nil)
		menu := newMenuOf(b, item)
		AttachMenuSubclassForHwnd(menu, w.number)
		id := s.rowOf(Hpopupmenu(menu), 0)
		s.take()
		s.send(w, WM_COMMAND, id, 0)
		if got := s.take(); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		closeEach(menu, item)
	}
	equalList(t, "events", events())
	equal(t, "window destroyed by close window", w.dead, true)
}

func TestAbout(t *testing.T) {
	full := &muda.AboutMetadata{
		Name: ptr("App"), Version: ptr("1.2"), ShortVersion: ptr("34"), Authors: []string{"One", "Two"}, Comments: ptr("Comments"),
		Copyright: ptr("Copyright"), License: ptr("License"), Website: ptr("https://example.com"), WebsiteLabel: ptr("Label"),
	}
	rgba, badIcon := muda.IconFromRGBA(newFakeSys(t).backend(), make([]byte, 4), 1, 1)
	if badIcon != nil {
		t.Fatal(badIcon)
	}
	defer rgba.Close()
	full.Icon = &rgba // not shown, but it has to be let go
	text := "Name: App\nVersion: 1.2 (34)\nAuthors: One, Two\nLicense: License\nWebsite: Label https://example.com\n\nComments\n\nCopyright\n"
	for _, c := range []struct {
		name       string
		metadata   *muda.AboutMetadata
		taskDialog bool
		gone       bool
		want       []string
	}{
		{"all of it", full, true, false, []string{fmt.Sprintf("TaskDialog(window1, %q, %q)", "About App", text)}},
		{"without version 6 of comctl32", full, false, false, []string{fmt.Sprintf("MessageBox(window1, %q, %q, 0x40)", text, "About App")}},
		{"only a website", &muda.AboutMetadata{Website: ptr("w")}, true, false, []string{`TaskDialog(window1, "About ", "Website: w\n")`}},
		{"only a label", &muda.AboutMetadata{WebsiteLabel: ptr("l")}, true, false, []string{`TaskDialog(window1, "About ", "Website: l\n")`}},
		{"window destroyed before the thread runs", full, true, true, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newFakeSys(t)
			s.taskDialog = c.taskDialog
			b := s.backend()
			w := s.newWindow()
			item := muda.NewAbout(b, muda.TargetOSWindows, 0, nil, c.metadata)
			menu := newMenuOf(b, item)
			AttachMenuSubclassForHwnd(menu, w.number)
			s.click(w, Hpopupmenu(menu), 0)
			closeEach(menu, item) // the dialog does not need them
			if c.gone {
				s.destroyWindow(w.number)
				equal(t, "number of the next window", s.newWindow().number, w.number)
			}
			s.take()
			s.runThreads()
			s.expect(c.want...)
		})
	}
}

func TestContextMenu(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	inside := newItem(b, "inside")
	sub := newSub(b, "sub", inside)
	menu := newMenuOf(b, sub)
	defer closeEach(menu, sub, inside)
	s.take()
	s.cursor = POINT{X: 7, Y: 8}
	s.dpi = 144

	show := func(menu muda.ContextMenu, position dpi.Position, want bool, calls ...string) {
		t.Helper()
		equal(t, "selected", ShowContextMenuForHwnd(menu, w.number, position), want)
		s.expect(calls...)
	}
	show(menu, nil, false, "SetForegroundWindow(window1)", "TrackPopupMenu(popup2, 0x100, 7, 8, window1)")
	equalList(t, "events", events())
	s.track = func(HMENU) int32 { return int32(platformID(inside)) }
	show(menu, dpi.PhysicalPosition{X: 10, Y: 20}, true, "SetForegroundWindow(window1)", "TrackPopupMenu(popup2, 0x100, 110, 220, window1)")
	show(sub, dpi.LogicalPosition{X: 10, Y: 21}, true, "SetForegroundWindow(window1)", "TrackPopupMenu(popup1, 0x100, 115, 232, window1)")
	equalList(t, "events", events(), "inside", "inside")

	s.track = func(HMENU) int32 { return 3 } // nobody's id
	show(menu, nil, false, "SetForegroundWindow(window1)", "TrackPopupMenu(popup2, 0x100, 7, 8, window1)")

	menu.Close()
	equal(t, "selected in a closed menu", ShowContextMenuForHwnd(menu, w.number, nil), false)
}

func platformID(item *muda.MenuItem) uint32 {
	kind := item.Kind()
	defer kind.Close()
	ref := kind.(muda.MenuItemKindNormal).Platform()
	defer ref.Close()
	return platformItem(ref).id
}

func TestHwndDPI(t *testing.T) {
	s := newFakeSys(t)
	w := s.newWindow()
	s.dpi = 120
	equal(t, "Windows 10", hwndDPI(s, w.number), 120)
	s.dpi = 0
	equal(t, "Windows 10, no such window", hwndDPI(s, w.number), 96)
	s.dpi, s.noWindowDPI = 144, true
	equal(t, "Windows 8.1", hwndDPI(s, w.number), 144)
	s.noMonitorDPI, s.dpiAware = true, true
	equal(t, "Windows 8", hwndDPI(s, w.number), 144)
	s.dpiAware = false
	equal(t, "Windows 8, not aware", hwndDPI(s, w.number), 96)
	for _, o := range s.objects { // quirk: upstream does not release these two
		if o.kind == "dc" {
			s.ReleaseDC(0, o.number)
		}
	}
}

func TestIconsOfItems(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	rgba := []byte{1, 2, 3, 255, 4, 5, 6, 0}
	icon, badIcon := muda.IconFromRGBA(b, rgba, 2, 1)
	if badIcon != nil {
		t.Fatal(badIcon)
	}
	defer icon.Close()
	s.expect("CreateIcon(2, 1, 1, 32, 0001, 030201ff06050400)")
	equal(t, "first pixel of the caller", rgba[0], 1)

	item := muda.NewIconMenuItem(b, "item", true, nil, nil)
	menu := newMenuOf(b, item)
	defer closeEach(menu, item)
	must(t, InitForHwnd(menu, w.number))
	s.take()
	must(t, item.SetIcon(&icon))
	s.expect("CreateDIBSection(bitmap1)", "DrawIcon(icon1, 0, 0, 16, 16, 3)",
		"SetMenuItemInfo(menu1, item, bitmap1)", "SetMenuItemInfo(popup1, item, bitmap1)", "DrawMenuBar(window1)")
	must(t, item.SetNativeIcon(ptr(muda.NativeIconFromKind(muda.NativeIconInfo))))
	s.expect("SHGetStockIconInfo(79, 0x101)", "CreateDIBSection(bitmap2)", "DrawIcon(icon2, 0, 0, 16, 16, 3)", "DestroyIcon(icon2)",
		"SetMenuItemInfo(menu1, item, bitmap2)", "SetMenuItemInfo(popup1, item, bitmap2)", "DeleteObject(bitmap1)", "DrawMenuBar(window1)")
	s.refuseIcon = true
	must(t, item.SetNativeIcon(ptr(muda.NativeIconFromID(5))))
	s.expect("SHGetStockIconInfo(5, 0x101)",
		"SetMenuItemInfo(menu1, item, 0)", "SetMenuItemInfo(popup1, item, 0)", "DeleteObject(bitmap2)", "DrawMenuBar(window1)")
	for _, none := range []muda.NativeIconValue{muda.NativeIconFromKind(muda.NativeIconAdd), muda.NativeIconFromID(-1), muda.NativeIconFromID(181)} {
		must(t, item.SetNativeIcon(&none))
		s.expect("SetMenuItemInfo(menu1, item, 0)", "SetMenuItemInfo(popup1, item, 0)", "DrawMenuBar(window1)")
	}
	must(t, item.SetIcon(nil))
	s.take()

	// An item that has its icon before it is in a menu.
	early := muda.NewIconMenuItem(b, "early", true, &icon, nil)
	must(t, menu.Append(early))
	must(t, menu.Remove(early))
	early.Close()
	s.take()

	// The bitmap goes with the item, and after the last menu that shows it.
	must(t, item.SetIcon(&icon))
	s.take()
	item.Close()
	s.expect()
	menu.Close()
	s.expect("RemoveWindowSubclass(window1, 200)", "SetMenu(window1, 0)", "DrawMenuBar(window1)", "RemoveMenu(popup1, item)", "RemoveMenu(menu1, item)",
		"DestroyMenu(menu1)", "DestroyMenu(popup1)", "DeleteObject(bitmap4)")
}

func TestIconFiles(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	for _, size := range []*[2]uint32{nil, {32, 48}} {
		icon, err := b.IconFromPath("é.ico", size)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "String", icon.Inner().(*PlatformIcon).String()[:18], "RaiiIcon { handle:")
		icon.Close()
		icon, err = b.IconFromResource(9, size)
		if err != nil {
			t.Fatal(err)
		}
		icon.Close()
		icon.Close()
	}
	s.expect(`LoadImage(0, "é.ico", 0, 1, 0, 0, 0x50)`, "DestroyIcon(icon1)", `LoadImage(42, "", 9, 1, 0, 0, 0x40)`, "DestroyIcon(icon2)",
		`LoadImage(0, "é.ico", 0, 1, 32, 48, 0x50)`, "DestroyIcon(icon3)", `LoadImage(42, "", 9, 1, 32, 48, 0x40)`, "DestroyIcon(icon4)")
	s.refuseIcon = true
	want := `OS error when instantiating the icon: Os { code: 87, kind: InvalidInput, message: "The parameter is incorrect." }`
	for _, load := range []func() (muda.Icon, muda.BadIcon){
		func() (muda.Icon, muda.BadIcon) { return b.IconFromPath("x", nil) },
		func() (muda.Icon, muda.BadIcon) { return b.IconFromResource(1, nil) },
		func() (muda.Icon, muda.BadIcon) { return muda.IconFromRGBA(b, make([]byte, 4), 1, 1) },
	} {
		if _, err := load(); err == nil || err.Error() != want {
			t.Errorf("error = %v, want %s", err, want)
		}
	}
	if _, err := muda.IconFromRGBA(b, make([]byte, 5), 1, 1); err == nil {
		t.Error("no error for 5 bytes")
	}
}

func TestStockIcons(t *testing.T) {
	for kind := range muda.NativeIconRaw {
		id, ok := stockIconID(muda.NativeIconFromKind(kind))
		if ok != (id != 0) || id < 0 || id >= SIID_MAX_ICONS {
			t.Errorf("icon %d: %d, %v", kind, id, ok)
		}
	}
	for id, want := range map[int32]bool{-1: false, 0: true, 180: true, 181: false} {
		if got, ok := stockIconID(muda.NativeIconFromID(id)); ok != want || ok && got != id {
			t.Errorf("icon number %d: %d, %v", id, got, ok)
		}
	}
}

func TestCheckingRedrawsTheMenuBar(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	check := muda.NewCheckMenuItem(b, "check", true, false, nil)
	menu := newMenuOf(b, check)
	defer closeEach(menu, check)
	must(t, InitForHwnd(menu, w.number))
	s.take()
	must(t, check.SetChecked(true))
	s.expect("CheckMenuItem(menu1, item, 8)", "CheckMenuItem(popup1, item, 8)", "DrawMenuBar(window1)")
}

// CreateIcon reads rows of 16 bits from the mask.
func TestMaskOfANarrowIcon(t *testing.T) {
	s := newFakeSys(t)
	icon, err := muda.IconFromRGBA(s.backend(), []byte{1, 2, 3, 255, 4, 5, 6, 0, 7, 8, 9, 255}, 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer icon.Close()
	s.expect("CreateIcon(1, 3, 1, 32, 000100000000, 030201ff06050400090807ff)")
}

func TestDisablingRedrawsTheMenuBar(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	item := newItem(b, "item")
	menu := newMenuOf(b, item)
	defer closeEach(menu, item)
	must(t, InitForHwnd(menu, w.number))
	s.take()
	must(t, item.SetEnabled(false))
	s.expect("EnableMenuItem(menu1, item, 2)", "EnableMenuItem(popup1, item, 2)", "DrawMenuBar(window1)")
}

// The state comes from the first menu the item is in, and there is none without a menu.
func TestStateComesFromWindows(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	check := muda.NewCheckMenuItem(b, "check", true, true, nil)
	menu := newMenuOf(b, check)
	defer closeEach(menu, check)
	native := platformItemOf(menu, 0)
	state := func(what string, enabled, checked, known bool) {
		t.Helper()
		gotEnabled, ok := native.IsEnabled()
		equal(t, what+": enabled", gotEnabled, enabled)
		equal(t, what+": enabled is known", ok, known)
		gotChecked, ok := native.IsChecked()
		equal(t, what+": checked", gotChecked, checked)
		equal(t, what+": checked is known", ok, known)
	}
	state("attached", true, true, true)
	s.EnableMenuItem(native.parents[0].menu.handle, native.commandID(), MF_DISABLED)
	s.CheckMenuItem(native.parents[0].menu.handle, native.commandID(), MF_UNCHECKED)
	state("changed by someone else", false, false, true)
	must(t, menu.Remove(check))
	state("removed", false, false, false)
}

// An item that comes back into a menu is a new member of its accelerator table.
func TestRemoveAndAppendAgain(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	item := newItem(b, "item")
	setKey(t, item, "KeyI")
	menu := newMenuOf(b, item)
	other := newMenuOf(b, item) // keeps the item known
	defer closeEach(menu, other, item)
	m, _ := native(menu)
	i := platformItemOf(menu, 0)
	for range 3 {
		equal(t, "owners of the table", m.acceleratorTable.owners, 2)
		must(t, menu.Remove(item))
		equal(t, "owners of the table without the item", m.acceleratorTable.owners, 1)
		equal(t, "tables of the item", len(i.acceleratorTables), 1)
		must(t, menu.Append(item))
	}
}

// A closed menu also leaves the items in its submenus.
func TestCloseReachesNestedItems(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	item := newItem(b, "item")
	setKey(t, item, "KeyI")
	sub := newSub(b, "sub", item)
	menu := newMenuOf(b, sub)
	defer closeEach(sub, item)
	i := platformItem(platformItemOf(menu, 0).children[0])
	equal(t, "tables of the item", len(i.acceleratorTables), 1)
	menu.Close()
	equal(t, "tables of the item without the menu", len(i.acceleratorTables), 0)
}

// A click does not keep the state of a check item alive.
func TestClickLetsGoOfTheState(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	check := muda.NewCheckMenuItem(b, "check", true, false, nil)
	menu := newMenuOf(b, check)
	must(t, InitForHwnd(menu, w.number))
	i := platformItemOf(menu, 0)
	s.click(w, Hpopupmenu(menu), 0)
	equal(t, "checked", check.IsChecked(), true)
	closeEach(menu, check)
	if state, ok := i.click.CheckState.Upgrade(); ok {
		state.Close()
		t.Error("the state still has an owner")
	}
	events()
}

// The window goes away while the first kind of dialog fails, so the second has no window to belong to.
func TestAboutWithoutItsWindow(t *testing.T) {
	s := newFakeSys(t)
	s.taskDialog = false
	w := s.newWindow()
	item := muda.NewAbout(s.backend(), muda.TargetOSWindows, 0, nil, &muda.AboutMetadata{})
	menu := newMenuOf(s.backend(), item)
	defer closeEach(menu, item)
	AttachMenuSubclassForHwnd(menu, w.number)
	s.click(w, Hpopupmenu(menu), 0)
	s.take()
	s.during = func(call string) {
		if call == "TaskDialogIndirect" {
			s.destroyWindow(w.number)
		}
	}
	s.runThreads()
	s.expect()
}

// Upstream panics where a handler changes a menu that is borrowed.
func TestCallsFromInsideACall(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w, other := s.newWindow(), s.newWindow()
	item, extra := newItem(b, "item"), newItem(b, "extra")
	setKey(t, item, "KeyI")
	menu := newMenuOf(b, item)
	defer closeEach(menu, item, extra)
	inside := func(in string, do func(), check func()) {
		t.Helper()
		reached := false
		s.during = func(call string) {
			if strings.HasPrefix(call, in) && !reached {
				reached = true
				check()
			}
		}
		do()
		s.during = nil
		equal(t, "messages in "+in, reached, true)
	}

	inside("SetMenu", func() { must(t, InitForHwnd(menu, w.number)) }, func() {
		equal(t, "InitForHwnd inside", InitForHwnd(menu, other.number), muda.ErrBusy)
		equal(t, "RemoveForHwnd inside", RemoveForHwnd(menu, w.number), muda.ErrBusy)
		equal(t, "HideForHwnd inside", HideForHwnd(menu, w.number), muda.ErrBusy)
		equal(t, "SetThemeForHwnd inside", SetThemeForHwnd(menu, w.number, muda.MenuThemeDark), muda.ErrBusy)
		equal(t, "IsVisibleOnHwnd inside", IsVisibleOnHwnd(menu, w.number), false)
		equal(t, "Haccel inside", Haccel(menu), 0)
		equal(t, "ShowContextMenuForHwnd inside", ShowContextMenuForHwnd(menu, w.number, nil), false)
		equal(t, "Append inside", menu.Append(extra), muda.ErrBusy)
		must(t, item.SetText("changed inside"))
	})
	text, _ := platformItemOf(menu, 0).Text()
	equal(t, "text", text, "changed inside")

	inside("SetMenu", func() { must(t, HideForHwnd(menu, w.number)) }, func() {
		equal(t, "ShowForHwnd inside", ShowForHwnd(menu, w.number), nil)
		equal(t, "Haccel inside", Haccel(menu) != 0, true)
		equal(t, "RemoveForHwnd inside", RemoveForHwnd(menu, w.number), muda.ErrBusy)
	})
	inside("TrackPopupMenu", func() { ShowContextMenuForHwnd(menu, w.number, nil) }, func() {
		equal(t, "Append while the menu is open", menu.Append(extra), muda.ErrBusy)
	})
	must(t, menu.Append(extra))
}
