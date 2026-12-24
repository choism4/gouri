//go:build darwin && !ios && !gouri_port

package menu

import (
	"fmt"
	"github.com/choism4/gouri/internal/guitest"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func init() {
	// Keep the main goroutine on the process main thread so TestMain can run the
	// AppKit event loop there while the tests execute on other goroutines.
	runtime.LockOSThread()
}

// TestMain runs NSApplication on the real macOS main thread so objc.DispatchMainSync,
// NSMenu target/action dispatch and menu validation behave exactly as in an app.
func TestMain(m *testing.M) {
	if !guitest.Enabled() {
		// No AppKit run loop without GUI tests; the tests that need it skip.
		os.Exit(m.Run())
	}
	if err := objc.LoadFrameworks(); err != nil {
		fmt.Fprintf(os.Stderr, "LoadFrameworks: %v\n", err)
		os.Exit(1)
	}
	nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
	nsApp.Send(objc.Sel("setActivationPolicy:"), uintptr(1)) // accessory: no Dock icon

	go func() {
		os.Exit(m.Run())
	}()
	nsApp.Send(objc.Sel("run"))
}

func darwinMenuItemCount(handle uintptr) int {
	var n int
	objc.DispatchMainSync(func() {
		n = int(objc.SendUintptr(pureobjc.ID(handle), objc.Sel("numberOfItems")))
	})
	return n
}

func waitMenuEvent(t *testing.T, ch <-chan Event, want string) Event {
	t.Helper()
	select {
	case ev := <-ch:
		if ev.ID != want {
			t.Fatalf("menu event id = %q, want %q", ev.ID, want)
		}
		return ev
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for menu event %q", want)
	}
	return Event{}
}

// Appending to a menu that is already installed (tray, app menu bar) must update that
// same NSMenu. Before the fix SyncMenu built a new NSMenu and released the old target,
// so the installed NSMenu kept stale items whose weak target pointed at freed memory and
// the next click on them crashed the process.
func TestDarwinMenuRebuildKeepsInstalledNSMenuUsable(t *testing.T) {
	guitest.Require(t)
	events := make(chan Event, 4)
	m := New(MenuOptions{ID: "rebuild", Items: []Item{
		NewMenuItem(MenuItemOptions{ID: "first", Text: "First"}),
	}})
	m.OnEvent(func(ev Event) { events <- ev })
	defer func() { _ = m.Destroy() }()

	installed, err := m.NativeHandle()
	if err != nil {
		t.Fatalf("NativeHandle: %v", err)
	}

	if err := m.Append(NewMenuItem(MenuItemOptions{ID: "second", Text: "Second"})); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if again, err := m.NativeHandle(); err != nil || again != installed {
		t.Fatalf("NativeHandle after Append = %#x (%v), want the installed NSMenu %#x", again, err, installed)
	}
	if n := darwinMenuItemCount(installed); n != 2 {
		t.Fatalf("installed NSMenu has %d items after Append, want 2", n)
	}

	// performActionForItemAtIndex: goes through AppKit's own target/action dispatch,
	// the same path a real click takes.
	for i, want := range []string{"first", "second"} {
		objc.DispatchMainSync(func() {
			pureobjc.ID(installed).Send(objc.Sel("performActionForItemAtIndex:"), i)
		})
		waitMenuEvent(t, events, want)
	}
}

// Destroying a menu that AppKit still retains elsewhere must not leave items whose
// weak target is freed.
func TestDarwinMenuDestroyDetachesItemsFromReleasedTarget(t *testing.T) {
	guitest.Require(t)
	m := New(MenuOptions{ID: "destroy", Items: []Item{
		NewMenuItem(MenuItemOptions{ID: "only", Text: "Only"}),
	}})
	handle, err := m.NativeHandle()
	if err != nil {
		t.Fatalf("NativeHandle: %v", err)
	}
	objc.DispatchMainSync(func() { objc.Retain(pureobjc.ID(handle)) }) // e.g. held by NSStatusItem
	defer objc.DispatchMainSync(func() { objc.Release(pureobjc.ID(handle)) })

	if err := m.Destroy(); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if n := darwinMenuItemCount(handle); n != 0 {
		t.Fatalf("destroyed NSMenu still has %d items pointing at the released target", n)
	}
}

func TestDarwinCheckMenuItemClickTogglesNativeState(t *testing.T) {
	guitest.Require(t)
	events := make(chan Event, 2)
	chk := NewCheckMenuItem(CheckMenuItemOptions{ID: "chk", Text: "Check"})
	m := New(MenuOptions{ID: "check", Items: []Item{chk}})
	m.OnEvent(func(ev Event) { events <- ev })
	defer func() { _ = m.Destroy() }()
	handle, err := m.NativeHandle()
	if err != nil {
		t.Fatalf("NativeHandle: %v", err)
	}
	objc.DispatchMainSync(func() {
		pureobjc.ID(handle).Send(objc.Sel("performActionForItemAtIndex:"), 0)
	})
	ev := waitMenuEvent(t, events, "chk")
	if ev.Checked == nil || !*ev.Checked {
		t.Fatalf("check event = %+v, want checked=true", ev)
	}
	var state uintptr
	objc.DispatchMainSync(func() {
		item := pureobjc.ID(handle).Send(objc.Sel("itemAtIndex:"), 0)
		state = objc.SendUintptr(item, objc.Sel("state"))
	})
	if state != 1 {
		t.Fatalf("NSMenuItem state = %d after toggle, want 1 (on)", state)
	}
}

// UpdateItem used to read the per-menu maps off the main thread while SyncMenu
// rebuilt them on it. Run with -race.
func TestDarwinMenuConcurrentUpdateAndRebuild(t *testing.T) {
	guitest.Require(t)
	item := NewMenuItem(MenuItemOptions{ID: "racy", Text: "Racy"})
	m := New(MenuOptions{ID: "race", Items: []Item{item}})
	defer func() { _ = m.Destroy() }()
	if _, err := m.NativeHandle(); err != nil {
		t.Fatalf("NativeHandle: %v", err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			_ = item.SetText(fmt.Sprintf("Racy %d", i))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			_ = m.Append(Separator())
		}
	}()
	wg.Wait()
	if n := darwinMenuItemCount(m.nativeHandleForTest()); n != 51 {
		t.Fatalf("menu has %d items, want 51", n)
	}
}

func (m *Menu) nativeHandleForTest() uintptr {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.nativeHandle
}

// Services, BringAllToFront and Submenu.SetAsNSAppMenu must wire the menu into
// NSApplication the way muda does: the Services item owns NSApp.servicesMenu, Bring All
// to Front sends arrangeInFront:, and the Window/Help submenus become NSApp.windowsMenu
// and NSApp.helpMenu, including after the menu is rebuilt.
func TestDarwinServicesWindowAndHelpMenusAreWiredIntoNSApp(t *testing.T) {
	guitest.Require(t)
	window := NewSubmenu(SubmenuOptions{ID: "window", Text: "Window", Items: []Item{
		NewPredefinedMenuItem(PredefinedMinimize, ""),
		NewPredefinedMenuItem(PredefinedBringAllToFront, ""),
	}})
	help := NewSubmenu(SubmenuOptions{ID: "help", Text: "Help", Items: []Item{
		NewMenuItem(MenuItemOptions{ID: "docs", Text: "Docs"}),
	}})
	app := NewSubmenu(SubmenuOptions{ID: "app", Text: "App", Items: []Item{
		NewPredefinedMenuItem(PredefinedServices, ""),
	}})
	m := New(MenuOptions{ID: "nsapp-roles", Items: []Item{app, window, help}})
	defer func() { _ = m.Destroy() }()

	if _, err := m.NativeHandle(); err != nil {
		t.Fatalf("NativeHandle: %v", err)
	}
	if err := window.SetAsNSAppMenu(NSAppWindowsMenu); err != nil {
		t.Fatalf("SetAsNSAppMenu(windows): %v", err)
	}
	if err := help.SetAsNSAppMenu(NSAppHelpMenu); err != nil {
		t.Fatalf("SetAsNSAppMenu(help): %v", err)
	}

	check := func(stage string) {
		t.Helper()
		handle, err := m.NativeHandle()
		if err != nil {
			t.Fatalf("%s: NativeHandle: %v", stage, err)
		}
		objc.DispatchMainSync(func() {
			root := pureobjc.ID(handle)
			nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
			submenuTitled := func(parent pureobjc.ID, title string) pureobjc.ID {
				item := parent.Send(objc.Sel("itemWithTitle:"), objc.NSString(title))
				if item == 0 {
					return 0
				}
				return item.Send(objc.Sel("submenu"))
			}
			windowMenu := submenuTitled(root, "Window")
			helpMenu := submenuTitled(root, "Help")
			appMenu := submenuTitled(root, "App")
			if windowMenu == 0 || helpMenu == 0 || appMenu == 0 {
				t.Errorf("%s: missing native submenus window=%#x help=%#x app=%#x", stage, windowMenu, helpMenu, appMenu)
				return
			}
			if got := nsApp.Send(objc.Sel("windowsMenu")); got != windowMenu {
				t.Errorf("%s: NSApp.windowsMenu = %#x, want Window submenu %#x", stage, got, windowMenu)
			}
			if got := nsApp.Send(objc.Sel("helpMenu")); got != helpMenu {
				t.Errorf("%s: NSApp.helpMenu = %#x, want Help submenu %#x", stage, got, helpMenu)
			}
			services := submenuTitled(appMenu, "Services")
			if services == 0 {
				t.Errorf("%s: Services item has no submenu", stage)
			} else if got := nsApp.Send(objc.Sel("servicesMenu")); got != services {
				t.Errorf("%s: NSApp.servicesMenu = %#x, want Services submenu %#x", stage, got, services)
			}
			front := windowMenu.Send(objc.Sel("itemWithTitle:"), objc.NSString("Bring All to Front"))
			if front == 0 {
				t.Errorf("%s: Bring All to Front item missing", stage)
				return
			}
			if got, want := uintptr(front.Send(objc.Sel("action"))), uintptr(objc.Sel("arrangeInFront:")); got != want {
				t.Errorf("%s: Bring All to Front action = %#x, want arrangeInFront: %#x", stage, got, want)
			}
		})
	}

	check("initial")
	if err := help.Append(NewMenuItem(MenuItemOptions{ID: "about-help", Text: "About Help"})); err != nil {
		t.Fatalf("Append: %v", err)
	}
	check("after rebuild")
}

// menu.popup(at, window) must position the menu in the window it names, like muda,
// not in whichever window happens to be key. The runtime sets the window label as the
// NSWindow identifier; these windows are never ordered on screen.
func TestDarwinPopupAnchorsToTheRequestedWindow(t *testing.T) {
	guitest.Require(t)
	var a, b, viewA, viewB, gotA, gotB pureobjc.ID
	objc.DispatchMainSync(func() {
		mk := func(label string) pureobjc.ID {
			w := pureobjc.ID(objc.Class("NSWindow")).Send(objc.Sel("alloc")).Send(
				objc.Sel("initWithContentRect:styleMask:backing:defer:"),
				objc.NSMakeRect(0, 0, 200, 100), uintptr(1), uintptr(2), true)
			w.Send(objc.Sel("setReleasedWhenClosed:"), false)
			w.Send(objc.Sel("setIdentifier:"), objc.NSString(label))
			return w
		}
		a, b = mk("popup-anchor-a"), mk("popup-anchor-b")
		viewA, viewB = a.Send(objc.Sel("contentView")), b.Send(objc.Sel("contentView"))
		gotA = darwinPopupAnchorViewOnMain("popup-anchor-a")
		gotB = darwinPopupAnchorViewOnMain("popup-anchor-b")
	})
	defer objc.DispatchMainSync(func() {
		objc.Release(a)
		objc.Release(b)
	})
	if gotA != viewA || gotB != viewB {
		t.Fatalf("anchor views = %#x, %#x; want window a %#x and window b %#x", gotA, gotB, viewA, viewB)
	}
}
