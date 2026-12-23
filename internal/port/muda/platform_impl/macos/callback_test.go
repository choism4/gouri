// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macos

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
)

// Code of AppKit and of the application that runs in the middle of something.

func received(t *testing.T, want ...string) {
	t.Helper()
	if got := receivedIDs(); !slices.Equal(got, want) {
		t.Errorf("events %q, want %q", got, want)
	}
}

// onMenuEvent calls fn for each event until the end of the test.
func onMenuEvent(t *testing.T, fn func(id string)) {
	onEvent = fn
	t.Cleanup(func() { onEvent = nil })
}

// removeAt does not keep the item that RemoveAt returns.
func removeAt(t *testing.T, menu container, position int) {
	t.Helper()
	removed, ok := menu.RemoveAt(position)
	if !ok {
		t.Fatalf("no item at %d", position)
	}
	removed.Close()
}

func TestClicks(t *testing.T) {
	f := newFake(t)
	receivedIDs()
	s, a := submenu(f, "S"), item(f, "a")
	c := muda.NewCheckMenuItemWithID(f, muda.NewMenuId("c"), "C", true, false, nil)
	must(t, s.Append(a))
	must(t, s.Append(c))
	must(t, s.Append(c))
	f.take()
	f.click(f.find("item1"))
	received(t, "a")
	f.expect()
	f.click(f.find("item2"))
	received(t, "c")
	equal(t, "checked", c.IsChecked(), true)
	f.expect("item2 setState: 1", "item3 setState: 1", "item2 state")
	f.click(f.find("item3"))
	received(t, "c")
	equal(t, "checked", c.IsChecked(), false)

	// AppKit may still have an item that is gone here.
	held := f.find("item2")
	f.retain(held)
	c.Close()
	removeAt(t, s, 2)
	removeAt(t, s, 1)
	if state, ok := f.b.owners[held].Item().(*PlatformMenuItem).click.CheckState.Upgrade(); ok {
		state.Close()
		t.Error("a click kept the state of the item")
	}
	f.take()
	f.click(held)
	received(t, "c")
	f.expect() // nothing left to check
	f.release(held)
	a.Close()
	s.Close()
}

// TestClickBeforeReady: upstream panics.
func TestClickBeforeReady(t *testing.T) {
	f := newFake(t)
	receivedIDs()
	s, a := submenu(f, "S"), item(f, "a")
	about := muda.NewAbout(f, testOS, 0, ptr("About"), nil)
	n := 0
	f.during = func(call string) {
		if strings.HasSuffix(call, "setKeyEquivalentModifierMask: 0") {
			n++
			item := f.find(strings.Fields(call)[0])
			f.b.nativeCustomAction(item)
			f.b.nativeCustomShowAboutPanel(item)
		}
	}
	notReady := `level=ERROR msg="muda: a menu item was clicked before it was ready"`
	logged(t, strings.Repeat("\n"+notReady, 4)[1:], func() {
		must(t, s.Append(a))
		must(t, s.Append(about))
	})
	equal(t, "clicks", n, 2)
	received(t)
	a.Close()
	about.Close()
	s.Close()
}

// TestHandlerChangesTheMenu: the handler removes and closes what was clicked.
func TestHandlerChangesTheMenu(t *testing.T) {
	f := newFake(t)
	m, s := newMenu(f), submenu(f, "S")
	c := muda.NewCheckMenuItemWithID(f, muda.NewMenuId("c"), "C", true, false, nil)
	must(t, m.Append(s))
	must(t, s.Append(c))
	calls := 0
	onMenuEvent(t, func(string) {
		calls++
		must(t, s.Remove(c))
		must(t, m.Remove(s))
		c.Close()
		s.Close()
		m.Close()
	})
	f.click(f.get(f.get(f.get(native(m), "menu").items[0], "item").submenu, "menu").items[0])
	equal(t, "calls", calls, 1)
}

// TestHandlerPanics: it must not unwind through AppKit.
func TestHandlerPanics(t *testing.T) {
	f := newFake(t)
	s, a := submenu(f, "S"), item(f, "a")
	must(t, s.Append(a))
	onMenuEvent(t, func(string) { panic("handler") })
	logged(t, `level=ERROR msg="muda: panic in a menu callback" callback=customAction: panic=handler stack=...`, func() { f.click(f.find("item1")) })
	about := muda.NewAbout(f, testOS, 0, ptr("About"), nil)
	must(t, s.Append(about))
	f.during = func(string) { panic("AppKit") }
	logged(t, `level=ERROR msg="muda: panic in a menu callback" callback=customShowAboutPanel: panic=AppKit stack=...`, func() { f.click(f.find("item2")) })
	f.during = nil
	about.Close()
	a.Close()
	s.Close()
}

// TestClickOnPredefinedAction: only the About item has a class method of its own.
func TestClickOnPredefinedAction(t *testing.T) {
	f := newFake(t)
	receivedIDs()
	s := submenu(f, "S")
	about := muda.NewAbout(f, testOS, 0, ptr("About"), nil)
	must(t, s.Append(about))
	f.take()
	logged(t, `level=ERROR msg="muda: predefined menu item used the generic click action"`, func() {
		f.pool(func() { f.b.nativeCustomAction(f.find("item1")) })
	})
	received(t)
	f.expect()
	about.Close()
	s.Close()
}

func TestAboutPanel(t *testing.T) {
	f := newFake(t)
	s := submenu(f, "S")
	plain := muda.NewAbout(f, testOS, 0, ptr("About"), nil)
	w := newWorld(t, f.b, nil)
	icon := w.icon([]any{4.0, 2.0})
	full := muda.NewAbout(f, testOS, 0, ptr("About"), &muda.AboutMetadata{Name: ptr("N"), Version: ptr("1.2"),
		ShortVersion: ptr("3"), Copyright: ptr("(c)"), Credits: ptr("Thanks"), Icon: icon, Comments: ptr("not on macOS")})
	empty, _ := muda.IconFromRGBA(f.b, nil, 0, 0)
	bad := muda.NewAbout(f, testOS, 0, ptr("About"), &muda.AboutMetadata{Icon: &empty})
	for _, i := range []*muda.PredefinedMenuItem{plain, full, bad} {
		must(t, s.Append(i))
	}
	icon.Close()
	empty.Close()
	panel := func(item string) []string {
		f.take()
		f.click(f.find(item))
		return f.take()
	}
	equal(t, "plain", strings.Join(panel("item1"), "\n"), "app orderFrontStandardAboutPanel: item1")
	// The icon in its own size, unlike that of a menu item.
	equal(t, "full", strings.Join(panel("item2"), "\n"), strings.Join([]string{"NSMutableDictionary dictionary",
		`options1 setObject:forKey: "N" NSAboutPanelOptionApplicationName`,
		`options1 setObject:forKey: "1.2" NSAboutPanelOptionApplicationVersion`,
		`options1 setObject:forKey: "3" NSAboutPanelOptionVersion`,
		`options1 setObject:forKey: "(c)" "Copyright"`,
		"image1 initWithData: 4x2 png", "image1 setSize: {4 2}", "options1 setObject:forKey: image1 NSAboutPanelOptionApplicationIcon",
		`attributed1 initWithString: "Thanks"`, "options1 setObject:forKey: attributed1 NSAboutPanelOptionCredits",
		"app orderFrontStandardAboutPanelWithOptions: options1",
		"NSAboutPanelOptionApplicationName=N", "NSAboutPanelOptionApplicationVersion=1.2", "NSAboutPanelOptionVersion=3",
		"Copyright=(c)", "NSAboutPanelOptionApplicationIcon=(4,2){4 2}", "NSAboutPanelOptionCredits=Thanks", "image1 dealloc", "attributed1 dealloc"}, "\n"))
	logged(t, `level=ERROR msg="muda: cannot show the icon in the About panel" error="an icon of 0 by 0 pixels cannot be an image"`, func() {
		equal(t, "without a usable icon", strings.Join(panel("item3"), "\n"),
			"NSMutableDictionary dictionary\napp orderFrontStandardAboutPanelWithOptions: options2")
	})

	held := f.find("item2")
	f.retain(held)
	removeAt(t, s, 1)
	full.Close()
	f.take()
	f.click(held)
	f.expect()
	f.release(held)
	f.take()
	plain.Close()
	bad.Close()
	s.Close()
}

// TestAttachWhileAttaching: upstream panics, because the item is borrowed.
func TestAttachWhileAttaching(t *testing.T) {
	f := newFake(t)
	m, other, s, a, b := newMenu(f), newMenu(f), submenu(f, "S"), item(f, "a"), item(f, "b")
	must(t, s.Append(a))
	var errs []error
	f.during = func(call string) {
		if strings.HasSuffix(call, `setTitle: "S"`) && errs == nil {
			errs = []error{}
			errs = append(errs, other.Append(s), s.Append(b))
		}
	}
	must(t, m.Append(s))
	f.during = nil
	for _, err := range errs {
		if !errors.Is(err, muda.ErrBusy) {
			t.Errorf("error %v", err)
		}
	}
	equal(t, "attempts", len(errs), 2)
	equal(t, "menu", f.show(native(m)), "S [a]")
	equal(t, "other", f.show(native(other)), "")
	must(t, other.Append(s)) // not busy any more
	must(t, s.Append(b))
	equal(t, "other", f.show(native(other)), "S [a b]")
	for _, c := range []interface{ Close() }{m, other, s, a, b} {
		c.Close()
	}
}

// TestAttachedWhileChildrenChange: an instance made now would not have the child that is just coming.
func TestAttachedWhileChildrenChange(t *testing.T) {
	f := newFake(t)
	m, s, a := newMenu(f), submenu(f, "S"), item(f, "a")
	attempts := 0
	f.during = func(call string) {
		if strings.HasPrefix(call, "menu2 addItem") || strings.HasPrefix(call, "menu2 removeItemAtIndex") {
			attempts++
			if err := m.Append(s); !errors.Is(err, muda.ErrBusy) {
				t.Errorf("error %v", err)
			}
		}
	}
	must(t, s.Append(a))
	must(t, s.Remove(a))
	equal(t, "attempts", attempts, 2)
	f.during = nil
	must(t, m.Append(s))
	equal(t, "menu", f.show(native(m)), "S []")
	a.Close()
	s.Close()
	m.Close()
}

// TestRemovedWhileAttaching: code that runs while an instance is made or added takes items away. Whatever
// it does, the native menus have what the lists have in the end.
func TestRemovedWhileAttaching(t *testing.T) {
	trigger := func(f *fakeAppKit, call string, fn func()) {
		f.during = func(got string) {
			if got == call {
				f.during = nil
				fn()
			}
		}
	}
	setup := func(t *testing.T) (*fakeAppKit, *muda.Menu, *muda.Submenu, *muda.MenuItem, *muda.MenuItem) {
		f := newFake(t)
		m, s, a, b := newMenu(f), submenu(f, "S"), item(f, "a"), item(f, "b")
		must(t, s.Append(a))
		must(t, s.Append(b))
		return f, m, s, a, b
	}
	finish := func(t *testing.T, f *fakeAppKit, closers ...interface{ Close() }) {
		if f.during != nil {
			t.Error("the call never came")
		}
		for _, c := range closers {
			c.Close()
		}
	}
	for _, call := range []string{"item3 setTitle", "menu3 addItem: item4", "menu3 addItem: item5", "menu3 setDelegate: delegate3"} {
		t.Run("child during "+call, func(t *testing.T) {
			f, m, s, a, b := setup(t)
			if call == "item3 setTitle" {
				call = `menu3 setTitle: "S"`
			}
			trigger(f, call, func() { must(t, s.Remove(a)) })
			must(t, m.Append(s))
			equal(t, "menu", f.show(native(m)), "S [b]")
			equal(t, "context menu", f.show(native(s)), "b")
			must(t, m.Append(s)) // nothing is removed again
			equal(t, "menu", f.show(native(m)), "S [b] S [b]")
			finish(t, f, m, s, a, b)
		})
	}
	t.Run("all children", func(t *testing.T) {
		f, m, s, a, b := setup(t)
		trigger(f, "menu3 addItem: item4", func() { must(t, s.Remove(a)); must(t, s.Remove(b)) })
		must(t, m.Append(s))
		equal(t, "menu", f.show(native(m)), "S []")
		finish(t, f, m, s, a, b)
	})
	t.Run("the menu of the submenu", func(t *testing.T) {
		f, m, s, a, b := setup(t)
		must(t, m.Append(s))
		c := item(f, "c")
		// c goes into the menu in m, then into the context menu. m loses s in the first of these.
		trigger(f, "menu3 addItem: item6", func() { must(t, m.Remove(s)) })
		must(t, s.Append(c))
		equal(t, "menu", f.show(native(m)), "")
		equal(t, "context menu", f.show(native(s)), "a b c")
		f.take()
		c.SetEnabled(true)
		equal(t, "instances of c", len(f.take()), 1)
		finish(t, f, m, s, a, b, c)
	})
	t.Run("the menu before the item is in it", func(t *testing.T) {
		f, m, s, a, b := setup(t)
		must(t, m.Append(s))
		c := item(f, "c")
		trigger(f, "item6 setEnabled: true", func() { must(t, m.Remove(s)) })
		must(t, s.Append(c))
		equal(t, "context menu", f.show(native(s)), "a b c")
		f.take()
		c.SetEnabled(true)
		equal(t, "instances of c", len(f.take()), 1)
		finish(t, f, m, s, a, b, c)
	})
	t.Run("the next menu of the submenu", func(t *testing.T) {
		f, m, s, a, b := setup(t)
		must(t, m.Append(s))
		must(t, m.Append(s))
		c := item(f, "c")
		trigger(f, "menu3 addItem: item9", func() { removeAt(t, m, 1) })
		must(t, s.Append(c))
		equal(t, "menu", f.show(native(m)), "S [a b c]")
		equal(t, "context menu", f.show(native(s)), "a b c")
		finish(t, f, m, s, a, b, c)
	})
}

// TestSetterWhileInstanceGoes: a notification of setTitle: removes the item from a menu that the setter
// has not come to yet.
func TestSetterWhileInstanceGoes(t *testing.T) {
	f := newFake(t)
	s, u, a := submenu(f, "S"), submenu(f, "U"), item(f, "a")
	must(t, s.Append(a))
	must(t, u.Append(a))
	f.take()
	f.during = func(call string) {
		if call == `item1 setTitle: "x"` {
			must(t, s.Remove(a))
			must(t, u.Remove(a))
		}
	}
	a.SetText("x")
	equal(t, "text", a.Text(), "x")
	a.SetText("nothing native left")
	equal(t, "text", a.Text(), "nothing native left")
	f.during = nil
	a.Close()
	s.Close()
	u.Close()
}

func TestContextMenus(t *testing.T) {
	f := newFake(t)
	s, a := submenu(f, "S"), item(f, "a")
	must(t, s.Append(a))
	view, viewObject := f.make("NSView", "view", 1)
	defer func() { f.release(view) }()
	f.take()
	if selected, err := ShowContextMenuForNSView(s, uintptr(view), nil); selected || err == nil || err.Error() != "view must be installed in a window" {
		t.Errorf("error %v", err)
	}
	f.expect("view1 window")

	window, windowObject := f.make("NSWindow", "window", 1)
	defer func() { f.release(window) }()
	viewObject.window, viewObject.size, windowObject.size.width = window, nsSize{400, 300}, 2
	f.mouse = nsPoint{50, 60}
	selected, err := ShowContextMenuForNSView(s, uintptr(view), nil)
	must(t, err)
	equal(t, "selected", selected, false)
	f.expect("view1 window", "window1 backingScaleFactor", "NSEvent mouseLocation", "window1 screen", "menu1 popUpMenuPositioningItem:atLocation:inView: nil {50 60} nil")

	screen, screenObject := f.make("NSScreen", "screen", -1)
	screenObject.size = nsSize{1000, 800}
	f.screen, f.objects[native(s)].size = screen, nsSize{100, 200}
	f.tracking = func() bool { return true }
	selected, err = ShowContextMenuForNSView(s, uintptr(view), dpi.PhysicalPosition{X: 20, Y: 30})
	must(t, err)
	equal(t, "selected", selected, true)
	// 10, 15 from the top is 10, 285 in the view, 11, 286 in the window, 111, 386 on the screen.
	f.expect("view1 window", "window1 backingScaleFactor", "view1 frame", "view1 convertPoint:toView: {10 285} nil",
		"window1 convertPointToScreen: {11 286}", "window1 screen", "menu1 size", "screen1 visibleFrame",
		"window1 convertPointFromScreen: {111 386}", "view1 convertPoint:fromView: {11 286} nil",
		"menu1 popUpMenuPositioningItem:atLocation:inView: nil {10 285} view1")

	windowObject.size.width = math.NaN()
	if selected, err = ShowContextMenuForNSView(s, uintptr(view), dpi.PhysicalPosition{}); selected || err == nil {
		t.Error("no error for a scale factor that is not a number")
	}
	f.take()

	// Everything happens while the menu is open, as with a timer of the application. Its items cannot
	// change, those of its submenu can.
	m := newMenu(f)
	must(t, m.Append(a))
	must(t, m.Append(s))
	receivedIDs()
	open := id(NSMenu(m))
	f.tracking = func() bool {
		tracking := f.tracking
		f.tracking = func() bool { t.Error("the menu opened twice"); return true }
		_, again := ShowContextMenuForNSView(m, uintptr(view), nil)
		f.tracking = tracking
		for _, err := range []error{again, m.Append(a), m.Remove(s), InitForNSApp(m)} {
			if !errors.Is(err, muda.ErrBusy) {
				t.Errorf("error %v while the menu is open", err)
			}
		}
		if _, ok := m.RemoveAt(0); ok {
			t.Error("removed an item of an open menu")
		}
		equal(t, "NSMenu of an open menu", NSMenu(m), 0)
		if NSMenu(s) == 0 {
			t.Error("a submenu of an open menu has no NSMenu")
		}
		equal(t, "menu", f.show(open), "a S [a]")
		must(t, s.Append(a))
		a.SetText("b")
		equal(t, "menu", f.show(open), "b S [b b]")
		f.click(f.get(open, "menu").items[0])
		viewObject.window = 0
		f.release(window)
		window = 0
		s.Close()
		m.Close()
		return true
	}
	selected, err = ShowContextMenuForNSView(m, uintptr(view), nil)
	must(t, err)
	equal(t, "selected", selected, true)
	received(t, "a")
	a.Close()
	if selected, err := ShowContextMenuForNSView(m, uintptr(view), nil); selected || !errors.Is(err, muda.ErrClosed) {
		t.Errorf("error %v", err)
	}
	if NSMenu(m) != 0 || NSMenu(s) != 0 {
		t.Error("a closed menu has an NSMenu")
	}
}

func TestClosedMenus(t *testing.T) {
	f := newFake(t)
	m, s := newMenu(f), submenu(f, "S")
	m.Close()
	s.Close()
	for _, err := range []error{InitForNSApp(m), RemoveForNSApp(m), SetAsWindowsMenuForNSApp(s), SetAsHelpMenuForNSApp(s)} {
		if !errors.Is(err, muda.ErrClosed) {
			t.Errorf("error %v", err)
		}
	}
}

// otherBackend makes menus that are not from here.
type otherBackend struct{ *Backend }

type foreign struct{ muda.PlatformMenuItem }

func (foreign) RemoveAt(int, muda.MenuItemKind) {}
func (foreign) Destroy([]muda.MenuItemKind)     {}
func (foreign) Close()                          {}

type foreignMenu struct{ muda.PlatformMenu }

func (foreignMenu) Destroy([]muda.MenuItemKind) {}
func (foreignMenu) Close()                      {}

func (otherBackend) NewMenu() (muda.PlatformMenu, error) { return foreignMenu{}, nil }
func (otherBackend) NewSubmenu(muda.MenuItemAction) (muda.PlatformMenuItem, error) {
	return foreign{}, nil
}
func (otherBackend) NewMenuItem(muda.MenuItemAction) muda.PlatformMenuItem { return foreign{} }

func TestForeignMenus(t *testing.T) {
	f := newFake(t)
	m, s := newMenu(otherBackend{f.b}), submenu(f, "S")
	theirs := made(muda.NewSubmenu(otherBackend{f.b}, "x", true))
	if s.Append(theirs) == nil {
		t.Error("no error for an item of another backend")
	}
	for _, err := range []error{InitForNSApp(m), SetAsHelpMenuForNSApp(theirs)} {
		if err == nil || err.Error() != "the menu does not belong to the macOS backend" {
			t.Errorf("error %v", err)
		}
	}
	m.Close()
	theirs.Close()
	s.Close()
}

// TestFitAnchor has the two tests of mod.rs, and the other edges.
func TestFitAnchor(t *testing.T) {
	visible := nsRect{nsPoint{0, 0}, nsSize{1000, 800}}
	for _, c := range []struct{ anchor, want nsPoint }{
		{nsPoint{100, 700}, nsPoint{100, 700}},
		{nsPoint{100, 100}, nsPoint{100, 304}},
		{nsPoint{950, 700}, nsPoint{750, 700}},
		{nsPoint{800, 300}, nsPoint{800, 300}},
		{nsPoint{801, 299}, nsPoint{601, 304}},
		{nsPoint{100, 900}, nsPoint{100, 800}},
	} {
		equal(t, "anchor", fitAnchor(c.anchor, nsSize{200, 300}, visible), c.want)
	}
	upstream := nsRect{nsPoint{0, 50}, nsSize{1440, 825}}
	equal(t, "fit_anchor_handles_bottom_and_right_overflow", fitAnchor(nsPoint{1400, 150}, nsSize{180, 300}, upstream), nsPoint{1220, 354})
	equal(t, "fit_anchor_leaves_fitting_menu_alone", fitAnchor(nsPoint{200, 700}, nsSize{180, 300}, upstream), nsPoint{200, 700})
	// A menu as high as the screen starts at its top.
	equal(t, "anchor", fitAnchor(nsPoint{0, 100}, nsSize{200, 800}, visible), nsPoint{0, 800})
	// A screen left of and below the first one.
	equal(t, "anchor", fitAnchor(nsPoint{-100, -700}, nsSize{200, 300}, nsRect{nsPoint{-1000, -800}, nsSize{1000, 700}}), nsPoint{-300, -496})
}
