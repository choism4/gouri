// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
)

// Windows destroys the menu bar with the window. What is in it goes too, except what a row or another
// window still has: that menu loses its number and opens nothing, but the menus in it stay. The numbers
// that are free then belong to others.
func TestWindowDestroyedFirst(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w, second := s.newWindow(), s.newWindow()
	inner := newItem(b, "inner")
	sub := newSub(b, "sub", inner)
	item := newItem(b, "item")
	menu := newMenuOf(b, sub, item)
	defer closeEach(menu, sub, item, inner)
	must(t, InitForHwnd(menu, w.number))
	must(t, InitForHwnd(menu, second.number))
	m, _ := native(menu)
	_, n := native(sub)
	bar, inSub := m.hmenu.handle, n.hmenu.handle
	s.destroyWindow(w.number)
	s.take()

	// The other window has the bar, so only its number is gone.
	equal(t, "bar and menu of the submenu alive", [2]bool{m.hmenu.alive(), n.hmenu.alive()}, [2]bool{false, true})
	must(t, inner.SetEnabled(false))
	s.expect("EnableMenuItem(menu1, item, 2)", "EnableMenuItem(popup1, item, 2)")
	must(t, item.SetText("new"))
	s.expect(`SetMenuItemInfo(popup2, item, "new")`, "DrawMenuBar(window2)")
	equal(t, "popup", s.shape(Hpopupmenu(menu)), "[sub[inner!] new]")

	// Now nobody has the bar. The popup menu has the row of the submenu.
	s.destroyWindow(second.number)
	stranger, next := s.make("menu"), s.newWindow()
	equal(t, "numbers", [2]uintptr{stranger.number, next.number}, [2]uintptr{bar, second.number})
	next.messages = func(msg uint32, _, _ uintptr) uintptr {
		if msg != WM_NCDESTROY { // the end of the test
			t.Errorf("message %#x to another window", msg)
		}
		return 0
	}
	equal(t, "IsVisibleOnHwnd", IsVisibleOnHwnd(menu, next.number), false)
	for _, call := range []func(*muda.Menu, HWND) error{RemoveForHwnd, HideForHwnd, ShowForHwnd} {
		equal(t, "the window with the old number", call(menu, next.number), muda.ErrNotInitialized)
	}
	s.expect()
	must(t, inner.SetEnabled(true))
	s.expect("EnableMenuItem(popup1, item, 0)")
	must(t, sub.SetText("sub 2"))
	equal(t, "text of the submenu", sub.Text(), "sub 2")
	equal(t, "text of its item", inner.Text(), "inner")
	equal(t, "text of the item", item.Text(), "new")
	late := newItem(b, "late")
	defer late.Close()
	must(t, menu.Append(late))
	must(t, sub.Insert(late, 0))
	s.take()
	must(t, InitForHwnd(menu, next.number)) // as upstream, where SetMenu fails
	s.expect("SetWindowSubclass(window3, 200)", "DrawMenuBar(window3)")
	equal(t, "IsVisibleOnHwnd", IsVisibleOnHwnd(menu, next.number), false)
	must(t, RemoveForHwnd(menu, next.number))
	must(t, sub.Remove(late))

	// With its row the menu of the submenu goes too, and the submenu is an ordinary row from then on.
	must(t, menu.Remove(sub))
	strangerSub := s.make("menu")
	equal(t, "number", strangerSub.number, inSub)
	must(t, menu.Append(sub))
	equal(t, "popup", s.shape(Hpopupmenu(menu)), "[new late sub 2]")
	menu.Close()
	fresh := newMenuOf(b, sub)
	equal(t, "new menu", s.shape(Hpopupmenu(fresh)), "[sub 2]")
	fresh.Close()
	closeEach(sub, item, inner, late)
	equal(t, "rows of the menus of someone else", len(stranger.rows)+len(strangerSub.rows), 0)
	equal(t, "they are alive", stranger.dead || strangerSub.dead, false)
	s.destroyMenu(stranger)
	s.destroyMenu(strangerSub)
}

// A submenu in a submenu outlives the bar, as the popup menu still has the menu that it is in.
func TestNestedSubmenuSurvivesTheWindow(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	item := newItem(b, "item")
	inner := newSub(b, "inner", item)
	outer := newSub(b, "outer", inner)
	menu := newMenuOf(b, outer)
	must(t, InitForHwnd(menu, w.number))
	s.destroyWindow(w.number)
	_, o := native(outer)
	_, i := native(inner)
	equal(t, "outer and inner alive", [2]bool{o.hmenu.alive(), i.hmenu.alive()}, [2]bool{false, true})
	must(t, item.SetText("new"))
	equal(t, "popup of the outer submenu", s.shape(Hpopupmenu(outer)), "[inner[new]]")
	must(t, menu.Remove(outer))
	equal(t, "inner alive", i.hmenu.alive(), false)
	equal(t, "popup of the outer submenu", s.shape(Hpopupmenu(outer)), "[inner(dead)]")
	closeEach(menu, outer, inner, item)
}

// The text of an item whose first menu is gone comes from there upstream too, so it is the one the
// shared code remembers.
func TestHiddenMenuSurvivesItsWindow(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	item := newItem(b, "item")
	menu := newMenuOf(b, item)
	defer closeEach(menu, item)
	must(t, InitForHwnd(menu, w.number))
	must(t, HideForHwnd(menu, w.number))
	s.destroyWindow(w.number)
	next := s.newWindow()
	equal(t, "number of the new window", next.number, w.number)
	must(t, InitForHwnd(menu, next.number))
	equal(t, "menu bar", s.shape(s.GetMenu(next.number)), "[item]")
}

// The row of a dead submenu is found by the number that its menu had. A new submenu in the same menu
// must not have it.
func TestNumberOfADeadSubmenu(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	dead := newSub(b, "dead")
	menu := newMenuOf(b, dead)
	must(t, InitForHwnd(menu, w.number))
	s.destroyWindow(w.number)
	must(t, menu.Remove(dead)) // Windows gives up the number,
	must(t, menu.Append(dead)) // and this row has it.
	s.take()
	inner := newItem(b, "inner")
	alive := newSub(b, "alive", inner)
	equal(t, "calls", strings.Join(s.take(), " "), "Create(menu3) Create(menu4) Create(menu5) DestroyMenu(menu3) DestroyMenu(menu4) "+
		`Create(popup3) Create(popup4) Create(popup5) DestroyMenu(popup3) DestroyMenu(popup4) AppendMenu(menu5, 0x0, item, "inner") AppendMenu(popup5, 0x0, item, "inner")`)
	must(t, menu.Insert(alive, 0))
	must(t, alive.SetText("changed"))
	equal(t, "popup", s.shape(Hpopupmenu(menu)), "[changed[inner] dead]")
	must(t, menu.Remove(dead))
	equal(t, "popup", s.shape(Hpopupmenu(menu)), "[changed[inner]]")
	closeEach(menu, dead)

	// With the last owner of the dead submenu, its number is free again.
	free := newSub(b, "free")
	equal(t, "numbers that are not used", len(s.free["menu"]) > 0, true)
	closeEach(free, alive, inner)
}

// Quirk: an item that is also in a submenu can leave its row behind. If that is the row of a submenu,
// DestroyMenu would destroy a menu that belongs to someone else.
func TestLeftoverRowOfASubmenu(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	item := newItem(b, "item")
	shared := newSub(b, "shared", item)
	outer := newSub(b, "outer", shared)
	menu := newMenuOf(b, outer, shared)
	must(t, menu.Remove(shared))
	m, _ := native(menu)
	equal(t, "bar", s.shape(m.hmenu.handle), "[outer[] shared[item]]")
	menu.Close()
	equal(t, "submenu", s.shape(Hpopupmenu(shared)), "[item]")
	_, n := native(shared)
	equal(t, "menu of the submenu", s.shape(n.hmenu.handle), "[item]")
	closeEach(outer, shared, item)
}

// Any handle a menu could not get leaves a menu that does nothing, as upstream.
func TestNoMenuFromWindows(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	s.refuseMenus = 4
	item := newItem(b, "item")
	sub := newSub(b, "sub", item)
	menu := newMenuOf(b, sub)
	must(t, InitForHwnd(menu, w.number))
	equal(t, "ShowContextMenuForHwnd", ShowContextMenuForHwnd(menu, w.number, nil), false)
	equal(t, "Hpopupmenu", Hpopupmenu(menu), 0)
	must(t, item.SetText("new"))
	equal(t, "text", item.Text(), "new")
	must(t, menu.Remove(sub))
	closeEach(menu, sub, item)
}

// Watching ends with the last menu on the window, not before.
func TestWatchingAWindow(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	m1, m2 := newMenuOf(b), newMenuOf(b)
	defer closeEach(m1, m2)
	watching := func() bool { return w.subclass(&watchSubclassProc, watchSubclassID) != nil }
	must(t, InitForHwnd(m1, w.number))
	AttachMenuSubclassForHwnd(m2, w.number)
	must(t, RemoveForHwnd(m1, w.number))
	equal(t, "watching", watching(), true)
	DetachMenuSubclassFromHwnd(m2, w.number)
	equal(t, "watching", watching(), false)
	must(t, InitForHwnd(m1, w.number))
	m1.Close()
	equal(t, "watching", watching(), false)
}

// stage is a menu with everything, on two windows.
type stage struct {
	t            *testing.T
	s            *fakeSys
	w1, w2       *fakeWindow
	menu         *muda.Menu
	sub          *muda.Submenu
	item         *muda.MenuItem
	check        *muda.CheckMenuItem
	icon         *muda.IconMenuItem
	closeWindow  *muda.PredefinedMenuItem
	minimize     *muda.PredefinedMenuItem
	extra        *muda.MenuItem
	replacements []*fakeWindow
}

func newStage(t *testing.T) *stage {
	s := newFakeSys(t)
	b := s.backend()
	st := &stage{
		t: t, s: s, w1: s.newWindow(), w2: s.newWindow(),
		item: newItem(b, "item"), extra: newItem(b, "extra"),
		check:       muda.NewCheckMenuItemWithID(b, muda.NewMenuId("check"), "check", true, false, nil),
		icon:        muda.NewIconMenuItemWithNativeIcon(b, "icon", true, ptr(muda.NativeIconFromKind(muda.NativeIconFolder)), nil),
		closeWindow: muda.NewCloseWindow(b, muda.TargetOSWindows, 0, nil),
		minimize:    muda.NewMinimize(b, muda.TargetOSWindows, 0, nil),
	}
	st.sub = newSub(b, "sub", st.item, st.check, st.icon, st.minimize)
	st.menu = newMenuOf(b, st.sub, st.check, st.closeWindow)
	must(t, InitForHwndWithTheme(st.menu, st.w1.number, muda.MenuThemeDark))
	must(t, InitForHwndWithTheme(st.menu, st.w2.number, muda.MenuThemeDark))
	id := int32(platformItemOf(st.menu, 1).id)
	s.track = func(HMENU) int32 { return id }
	return st
}

func (st *stage) close() {
	closeEach(st.menu, st.sub, st.item, st.check, st.icon, st.closeWindow, st.minimize, st.extra)
}

// destroy destroys a window, and another program gets its numbers at once. No message may reach it.
func (st *stage) destroy(w *fakeWindow) {
	if w.dead {
		return
	}
	st.s.destroyWindow(w.number)
	next := st.s.newWindow()
	next.stranger = true
	next.messages = func(msg uint32, _, _ uintptr) uintptr {
		if msg != WM_NCDESTROY { // the end of the test
			st.t.Errorf("message %#x to a new window with an old number", msg)
		}
		return 0
	}
	st.replacements = append(st.replacements, next)
}

// TestCloseInsideEveryCall does every operation, and inside every call in which Windows may run other
// code, everything that such code may do. Nothing may be used after its end, nobody else's window or
// menu may be touched, and nothing may stay behind; fakeSys checks that.
func TestCloseInsideEveryCall(t *testing.T) {
	operations := map[string]func(*stage){
		"init":          func(st *stage) { _ = InitForHwnd(st.menu, st.s.newWindow().number) },
		"remove":        func(st *stage) { _ = RemoveForHwnd(st.menu, st.w1.number) },
		"hide and show": func(st *stage) { _ = HideForHwnd(st.menu, st.w1.number); _ = ShowForHwnd(st.menu, st.w1.number) },
		"theme":         func(st *stage) { _ = SetThemeForHwnd(st.menu, st.w1.number, muda.MenuThemeLight); st.s.pump() },
		"append":        func(st *stage) { _ = st.menu.Append(st.extra) },
		"append icon":   func(st *stage) { _ = st.menu.Append(st.icon) },
		"remove item":   func(st *stage) { _ = st.menu.Remove(st.check) },
		"remove sub":    func(st *stage) { _ = st.menu.Remove(st.sub) },
		"text":          func(st *stage) { _ = st.check.SetText("new") },
		"enabled":       func(st *stage) { _ = st.sub.SetEnabled(false) },
		"checked":       func(st *stage) { _ = st.check.SetChecked(true) },
		"icon":          func(st *stage) { _ = st.sub.SetNativeIcon(ptr(muda.NativeIconFromKind(muda.NativeIconInfo))) },
		"accelerator": func(st *stage) {
			a, _ := muda.ParseAcceleratorFor("F5", muda.TargetOSWindows)
			_ = st.check.SetAccelerator(&a)
		},
		"click check":  func(st *stage) { st.s.click(st.w1, Hpopupmenu(st.menu), 1) },
		"click close":  func(st *stage) { st.s.click(st.w1, Hpopupmenu(st.menu), 2) },
		"context menu": func(st *stage) { ShowContextMenuForHwnd(st.menu, st.w1.number, dpi.PhysicalPosition{}) },
		"context sub":  func(st *stage) { ShowContextMenuForHwnd(st.sub, st.w1.number, nil) },
		"context minimize": func(st *stage) {
			ref := st.minimize.Kind().(muda.MenuItemKindPredefined)
			item := ref.Platform()
			ref.Close()
			id := platformItem(item).id
			item.Close()
			st.s.track = func(HMENU) int32 { return int32(id) }
			ShowContextMenuForHwnd(st.sub, st.w1.number, nil)
		},
		"paint":        func(st *stage) { st.s.send(st.w1, WM_NCPAINT, 1, 0) },
		"close menu":   func(st *stage) { st.menu.Close() },
		"close window": func(st *stage) { st.destroy(st.w1) },
	}
	actions := map[string]func(*stage){
		"close the menu":       func(st *stage) { st.menu.Close() },
		"close everything":     func(st *stage) { st.close() },
		"destroy both windows": func(st *stage) { st.destroy(st.w1); st.destroy(st.w2) },
		"destroy and close":    func(st *stage) { st.destroy(st.w1); st.close() },
		"close and destroy":    func(st *stage) { st.close(); st.destroy(st.w1); st.destroy(st.w2) },
		"remove from windows":  func(st *stage) { _ = RemoveForHwnd(st.menu, st.w1.number); _ = RemoveForHwnd(st.menu, st.w2.number) },
		"empty the menu":       func(st *stage) { emptyMenu(st.menu) },
		"empty and drop items": func(st *stage) { emptyMenu(st.menu); closeEach(st.check, st.sub, st.icon, st.item) },
		"change the same item": func(st *stage) {
			_ = st.check.SetText("inside")
			_ = st.sub.SetIcon(nil)
			_ = st.check.SetAccelerator(nil)
		},
		"put it on another":     func(st *stage) { _ = InitForHwnd(st.menu, st.s.newWindow().number) },
		"replace on one window": func(st *stage) { _ = RemoveForHwnd(st.menu, st.w1.number); _ = InitForHwnd(st.menu, st.w1.number) },
	}
	for operation, do := range operations {
		for action, inside := range actions {
			// The calls are not known before, so each round goes one further.
			for n := 1; ; n++ {
				reached := false
				t.Run(fmt.Sprintf("%s/%s/%d", operation, action, n), func(t *testing.T) {
					st := newStage(t)
					defer st.close()
					calls := 0
					hook := func(string) {
						if calls++; calls == n {
							reached = true
							st.s.during = nil
							inside(st)
						}
					}
					message := func(w *fakeWindow) func(msg uint32, _, _ uintptr) uintptr {
						return func(msg uint32, _, _ uintptr) uintptr {
							if msg == WM_CLOSE {
								st.destroy(w)
							} else if msg != WM_NCDESTROY {
								hook("")
							}
							return 0
						}
					}
					st.w1.messages, st.w2.messages = message(st.w1), message(st.w2)
					st.s.during = hook
					do(st)
					st.s.during = nil
					events()
				})
				if !reached {
					break
				}
			}
		}
	}
}

func emptyMenu(menu *muda.Menu) {
	for {
		removed, err := menu.RemoveAt(0)
		if err != nil || removed == nil {
			return
		}
		removed.Close()
	}
}

// Upstream panics for each of these.
func TestNestedChangeIsBusy(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	item := newItem(b, "item")
	menu := newMenuOf(b, item)
	defer closeEach(menu, item)
	must(t, InitForHwnd(menu, w.number))
	s.during = func(string) {
		s.during = nil
		key, err := muda.ParseAcceleratorFor("KeyB", muda.TargetOSWindows)
		must(t, err)
		equal(t, "SetAccelerator", item.SetAccelerator(&key), muda.ErrBusy)
		equal(t, "SetText", item.SetText("inside"), muda.ErrBusy)
		equal(t, "SetEnabled", item.SetEnabled(false), muda.ErrBusy)
	}
	setKey(t, item, "KeyA")
	equal(t, "keys", s.keys(menu), "41")
	text, _ := platformItemOf(menu, 0).Text()
	equal(t, "text", text, "item")
}

// Departure: a click on a check item that is being changed does nothing and is logged. Upstream panics.
func TestClickOnABusyCheckItem(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	check := muda.NewCheckMenuItemWithID(b, muda.NewMenuId("check"), "check", true, false, nil)
	menu := newMenuOf(b, check)
	defer closeEach(menu, check)
	must(t, InitForHwnd(menu, w.number))
	s.during = func(string) {
		s.during = nil
		s.click(w, Hpopupmenu(menu), 0)
	}
	var log strings.Builder
	defaultLog := slog.Default()
	defer slog.SetDefault(defaultLog)
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	must(t, check.SetText("new"))
	slog.SetDefault(defaultLog)
	equal(t, "logged", strings.Contains(log.String(), "a check item was clicked while it was being changed"), true)
	equalList(t, "events", events())
	equal(t, "IsChecked", check.IsChecked(), false)

	// The click holds the item too.
	s.during = func(string) {
		s.during = nil
		equal(t, "SetChecked inside a click", check.SetChecked(false), muda.ErrBusy)
	}
	s.click(w, Hpopupmenu(menu), 0)
	equalList(t, "events", events(), "check")
	equal(t, "IsChecked", check.IsChecked(), true)
}

// The handler of an event runs inside the click, and may close all of it. A process can set a handler
// once, so this one gets a process of its own.
func TestCloseFromTheEventHandler(t *testing.T) {
	const child = "MUDA_EVENT_HANDLER_TEST"
	if os.Getenv(child) == "" {
		run := exec.Command(os.Args[0], "-test.run=^TestCloseFromTheEventHandler$")
		run.Env = append(os.Environ(), child+"=1")
		if out, err := run.CombinedOutput(); err != nil {
			t.Errorf("%v\n%s", err, out)
		}
		return
	}
	st := newStage(t)
	defer st.close()
	calls := 0
	muda.SetMenuEventHandler(func(muda.MenuEvent) { calls++; st.close(); st.destroy(st.w1) })
	st.s.click(st.w1, Hpopupmenu(st.menu), 1)
	equal(t, "events", calls, 1)
}

// What tells an old handle from a new one is never used twice.
func TestTagsAreUnique(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	sub := newSub(b, "sub")
	menu := newMenuOf(b, sub)
	defer closeEach(menu, sub)
	must(t, InitForHwnd(menu, w.number))
	m, _ := native(menu)
	_, i := native(sub)
	seen := map[uintptr]bool{}
	for _, tag := range []uintptr{m.data, m.hmenu.tag, m.hpopupmenu.tag, i.data, i.hmenu.tag, i.hpopupmenu.tag, handles.windows[handleKey{s, w.number}].data} {
		if tag == 0 || seen[tag] {
			t.Errorf("tag %d is used twice", tag)
		}
		seen[tag] = true
	}
}

// Items forget a menu that is closed, whichever comes first.
func TestItemsForgetClosedMenus(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	item := newItem(b, "item")
	setKey(t, item, "KeyI")
	sub := newSub(b, "sub", item)
	menu := newMenuOf(b, sub, item)
	defer closeEach(item)
	native := platformItemOf(menu, 1)
	equal(t, "parents", len(native.parents), 4)
	table := s.objects[Haccel(menu)]
	menu.Close()
	equal(t, "parents without the menu", len(native.parents), 2)
	equal(t, "accelerator table of the menu destroyed", table.dead, true)
	equal(t, "tables that the item is in", len(native.acceleratorTables), 0)
	s.take()
	sub.Close()
	s.expect("RemoveMenu(menu1, item)", "RemoveMenu(popup1, item)", "DestroyMenu(menu1)", "DestroyMenu(popup1)")
	equal(t, "parents without the submenu", len(native.parents), 0)

	must(t, newMenuOfClosed(b, item))
	equal(t, "parents after the next menu", len(native.parents), 0)
}

func newMenuOfClosed(b muda.PlatformBackend, item muda.IsMenuItem) error {
	menu := newMenuOf(b, item)
	defer menu.Close()
	return menu.Remove(item)
}

// A menu that is closed takes its subclass off a window that has only the context menu.
func TestSubclassesOfContextMenus(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	sub := newSub(b, "sub")
	menu := newMenuOf(b)
	AttachMenuSubclassForHwnd(menu, w.number)
	AttachMenuSubclassForHwnd(menu, w.number)
	AttachMenuSubclassForHwnd(sub, w.number)
	equal(t, "subclasses", len(w.subclasses), 3)
	DetachMenuSubclassFromHwnd(sub, w.number)
	_, i := native(sub)
	equal(t, "windows of the submenu", len(i.subclassedWindows), 0)
	AttachMenuSubclassForHwnd(sub, w.number)
	closeEach(menu, sub)
	equal(t, "subclasses", len(w.subclasses), 0)
}

func TestDispatchOnMainThread(t *testing.T) {
	var queued []func()
	ran := false
	NewBackend(newFakeSys(t), func(fn func()) { queued = append(queued, fn) }).DispatchOnMainThread(func() { ran = true })
	equal(t, "functions in the queue", len(queued), 1)
	equal(t, "ran", ran, false)
}

// The numbers of the menu bar and of the window belong to others before the package asks for them the
// next time. Of two menus on a window, the first does not hear of the end of the window by itself.
func TestNumbersAreReusedAtOnce(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	item := newItem(b, "item")
	first, second := newMenuOf(b, item), newMenuOf(b)
	defer closeEach(first, second, item)
	must(t, InitForHwnd(first, w.number))
	must(t, InitForHwnd(second, w.number))
	must(t, ShowForHwnd(first, w.number))
	m, _ := native(first)
	bar := m.hmenu.handle
	s.destroyWindow(w.number)
	stranger, next := s.make("menu"), s.newWindow()
	equal(t, "numbers", [2]uintptr{stranger.number, next.number}, [2]uintptr{bar, w.number})
	s.take()
	must(t, item.SetText("new"))
	s.expect(`SetMenuItemInfo(popup1, item, "new")`)
	equal(t, "IsVisibleOnHwnd", IsVisibleOnHwnd(first, next.number), false)
	equal(t, "HideForHwnd", HideForHwnd(first, next.number), muda.ErrNotInitialized)
	must(t, InitForHwnd(first, next.number))
	first.Close()
	equal(t, "menu of someone else alive", stranger.dead, false)
	s.destroyMenu(stranger)
}

// Every list has a window once, and none after the window is gone.
func TestWindowsAreListedOnce(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	sub := newSub(b, "sub")
	menu := newMenuOf(b)
	defer closeEach(menu, sub)
	must(t, InitForHwnd(menu, w.number))
	must(t, SetThemeForHwnd(menu, w.number, muda.MenuThemeDark))
	must(t, SetThemeForHwnd(menu, w.number, muda.MenuThemeLight))
	AttachMenuSubclassForHwnd(menu, w.number)
	AttachMenuSubclassForHwnd(sub, w.number)
	AttachMenuSubclassForHwnd(sub, w.number)
	m, _ := native(menu)
	_, i := native(sub)
	lists := func(what string, want int) {
		t.Helper()
		equal(t, "windows of the menu bar "+what, len(m.windows.entries), want)
		equal(t, "subclasses of the menu "+what, len(m.subclassedWindows), want)
		equal(t, "subclasses of the submenu "+what, len(i.subclassedWindows), want)
	}
	lists("", 1)
	s.pump()
	s.destroyWindow(w.number)
	lists("without the window", 0)
}

// The handle that an item had its first row in belongs to another menu now, which has a row with the
// same command id.
func TestStateOfADeadMenu(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	check := muda.NewCheckMenuItem(b, "check", true, true, nil)
	menu := newMenuOf(b, check)
	defer closeEach(menu, check)
	must(t, InitForHwnd(menu, w.number))
	i := platformItemOf(menu, 0)
	bar := i.parents[0].menu.handle
	s.destroyWindow(w.number)
	stranger := s.CreateMenu()
	defer s.DestroyMenu(stranger)
	equal(t, "number used again", stranger, bar)
	s.AppendMenuW(stranger, MF_STRING, uintptr(i.commandID()), encodeWide("stranger"))
	_, known := i.IsChecked()
	equal(t, "state known", known, false)
}

// The tag is a step that upstream does not have. If Windows refuses it for either menu, none is left.
func TestMenuWithoutATag(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	menus := func() (n int) {
		for _, o := range s.objects {
			if o.kind == "menu" || o.kind == "popup" {
				n++
			}
		}
		return n
	}
	for _, kind := range []string{"menu", "submenu"} {
		for first := range 2 {
			s.skipTags, s.refuseTags = first, 1
			var err error
			if kind == "menu" {
				_, err = muda.NewMenu(b)
			} else {
				_, err = muda.NewSubmenu(b, "sub", true)
			}
			equal(t, "error", errors.Is(err, ErrMenuNotMarked), true)
			equal(t, "menus left", menus(), 0)
			checkNothingLeft(t, s)
		}
	}
	menu := newMenuOf(b)
	equal(t, "menus", menus(), 2)
	menu.Close()
}

// A menu whose tag cannot be read is neither used nor given up.
func TestTagThatCannotBeRead(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w, second := s.newWindow(), s.newWindow()
	item, other := newItem(b, "item"), newItem(b, "other")
	sub := newSub(b, "sub")
	menu := newMenuOf(b, item, sub)
	must(t, InitForHwnd(menu, w.number))
	s.take()

	s.refuseInfo = true
	equal(t, "InitForHwnd", InitForHwnd(menu, second.number), ErrMenuNotChecked)
	equal(t, "watching", second.subclass(&watchSubclassProc, watchSubclassID) != nil, false)
	equal(t, "ShowForHwnd", ShowForHwnd(menu, w.number), ErrMenuNotChecked)
	equal(t, "ShowContextMenuForHwnd", ShowContextMenuForHwnd(menu, w.number, nil), false)
	equal(t, "Append", menu.Append(other), ErrMenuNotChecked)
	equal(t, "parents", len(platformItemOf(menu, 0).parents), 2)
	equal(t, "text", other.Text(), "other")
	s.take()
	must(t, item.SetText("left out"))
	s.expect("DrawMenuBar(window1)")

	// The same with the menu of the submenu only.
	s.refuseInfo = false
	_, n := native(sub)
	fresh := newMenuOf(b)
	s.refuseInfoOf = n.hmenu.handle
	equal(t, "Append of a submenu", fresh.Append(sub), ErrMenuNotChecked)
	equal(t, "popup", s.shape(Hpopupmenu(fresh)), "[]")
	s.refuseInfoOf = 0
	must(t, fresh.Append(sub))
	fresh.Close()

	// It works again, and nothing was lost.
	must(t, InitForHwnd(menu, second.number))
	must(t, menu.Append(other))
	must(t, item.SetText("new"))
	equal(t, "menu bar", s.shape(s.GetMenu(second.number)), "[new sub[] other]")

	// Closed meanwhile, the menus stay until the next one is made. Submenus in them are not destroyed.
	m, _ := native(menu)
	bar, popup := s.objects[m.hmenu.handle], s.objects[m.hpopupmenu.handle]
	s.refuseInfo = true
	menu.Close()
	equal(t, "destroyed", bar.dead || popup.dead, false)
	still := newMenuOf(b)
	equal(t, "destroyed", bar.dead || popup.dead, false)
	s.refuseInfo = false
	next := newMenuOf(b)
	equal(t, "destroyed", bar.dead && popup.dead, true)
	equal(t, "the submenu is alive", n.hmenu.alive(), true)
	closeEach(still, next, sub, item, other)
	checkNothingLeft(t, s)
}

// The row of a menu that is left out would keep the old bitmap, which is deleted. So SetNativeIcon changes
// nothing if Windows does not tell the tag of one of the menus. DeleteObject of the fake Windows fails the
// test for a bitmap that a row still has.
func TestIconOfAMenuThatCannotBeChecked(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	icon := func(kind muda.NativeIcon) *muda.NativeIconValue { return ptr(muda.NativeIconFromKind(kind)) }
	item := muda.NewIconMenuItemWithNativeIcon(b, "item", true, icon(muda.NativeIconFolder), nil)
	menu, second := newMenuOf(b, item), newMenuOf(b, item)
	must(t, InitForHwnd(menu, w.number))
	i := platformItemOf(menu, 0)
	bitmaps := func() (all []HBITMAP) {
		for _, parent := range i.parents {
			all = append(all, s.objects[parent.menu.handle].rows[0].bitmap)
		}
		return all
	}
	old := bitmaps()
	equal(t, "menus", len(old), 4)
	for n := 1; n <= len(old); n++ {
		s.take()
		s.refuseInfoAt = n
		equal(t, fmt.Sprintf("SetNativeIcon with call %d refused", n), item.SetNativeIcon(icon(muda.NativeIconUser)), ErrMenuNotChecked)
		s.expect()
		equal(t, "the rows keep their bitmap", slices.Equal(bitmaps(), old), true)
		equal(t, "the item keeps its bitmap", i.hbitmap.get(), old[0])
	}
	s.refuseInfoAt = len(old) + 1 // nothing is asked a second time
	must(t, item.SetNativeIcon(icon(muda.NativeIconUser)))
	for _, bitmap := range bitmaps() {
		equal(t, "new bitmap", bitmap == i.hbitmap.get() && bitmap != old[0], true)
	}
	s.refuseInfoAt = 0
	closeEach(menu, second, item)
	checkNothingLeft(t, s)
}

// A row that could not be removed keeps its bitmap, also when the item gets another icon or is closed.
func TestIconOfARowThatStays(t *testing.T) {
	for _, in := range []string{"menu", "submenu"} {
		for n := 1; n <= 2; n++ {
			s := newFakeSys(t)
			b := s.backend()
			w := s.newWindow()
			item := muda.NewIconMenuItemWithNativeIcon(b, "item", true, ptr(muda.NativeIconFromKind(muda.NativeIconFolder)), nil)
			sub := newSub(b, "sub")
			menu, other := newMenuOf(b, sub), newMenuOf(b)
			remove := func() error { return menu.Remove(item) }
			if in == "menu" {
				must(t, menu.Append(item))
			} else {
				must(t, sub.Append(item))
				remove = func() error { return sub.Remove(item) }
			}
			must(t, InitForHwnd(menu, w.number))
			s.refuseInfoAt = n
			must(t, remove())
			s.refuseInfoAt = 0
			must(t, other.Append(item))
			must(t, item.SetNativeIcon(ptr(muda.NativeIconFromKind(muda.NativeIconUser))))
			closeEach(other, item)
			left := 0
			for _, o := range s.objects {
				for _, row := range o.rows {
					if row.bitmap != 0 {
						left++
						equal(t, "bitmap deleted", s.objects[row.bitmap].dead, false)
					}
				}
			}
			equal(t, "rows left with a bitmap", left, 1)
			closeEach(menu, sub)
			checkNothingLeft(t, s)
		}
	}
}

// Quirk: the menu is shown, but its items do nothing. The window is not watched for nothing.
func TestQuirkRefusedSubclass(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	item := newItem(b, "item")
	menu := newMenuOf(b, item)
	watching := func() bool { return w.subclass(&watchSubclassProc, watchSubclassID) != nil }
	s.refuseSubclass = true
	AttachMenuSubclassForHwnd(menu, w.number)
	equal(t, "watching without a menu bar", watching(), false)
	must(t, InitForHwnd(menu, w.number))
	equal(t, "menu bar", s.shape(s.GetMenu(w.number)), "[item]")
	s.click(w, s.GetMenu(w.number), 0)
	equalList(t, "events", events())
	equal(t, "watching", watching(), true)
	must(t, RemoveForHwnd(menu, w.number))
	equal(t, "watching after RemoveForHwnd", watching(), false)
	closeEach(menu, item)
	checkNothingLeft(t, s)
}
