//go:build darwin

package tray

import (
	"fmt"
	"github.com/choism4/gouri/internal/guitest"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/plugin/menu"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func init() {
	// Keep the main goroutine on the process main thread for the AppKit run loop.
	runtime.LockOSThread()
}

// TestMain runs NSApplication on the real macOS main thread so status items, button
// target/action dispatch and menu tracking behave as in an app.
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

func newDarwinTestTray(t *testing.T, showMenuOnLeftClick bool) (*TrayIcon, *menu.Menu, chan Event) {
	t.Helper()
	m := menu.New(menu.MenuOptions{Items: []menu.Item{
		menu.NewMenuItem(menu.MenuItemOptions{ID: "open", Text: "Open"}),
	}})
	onLeft := showMenuOnLeftClick
	icon, err := New(Options{Title: "T", Menu: m, MenuOnLeftClick: &onLeft})
	if err != nil {
		t.Fatalf("tray New: %v", err)
	}
	events := make(chan Event, 4)
	icon.OnClick(func(ev Event) { events <- ev })
	t.Cleanup(func() {
		_ = icon.Remove()
		_ = m.Destroy()
	})
	return icon, m, events
}

func trayHandle(icon *TrayIcon) pureobjc.ID {
	icon.mu.RLock()
	defer icon.mu.RUnlock()
	return pureobjc.ID(icon.handle)
}

// closeOpenMenuSoon dismisses a menu opened by the click after d. The GCD main queue
// is not reliably drained while a menu tracks, so the cancel is a run-loop perform
// registered for NSEventTrackingRunLoopMode (and the default modes); the perform
// retains the menu until it fires, even if the test destroys it first.
func closeOpenMenuSoon(m *menu.Menu, d time.Duration) {
	handle, _ := m.NativeHandle()
	nsMenu := pureobjc.ID(handle)
	objc.DispatchMainSync(func() {
		modes := objc.NSArray(
			objc.NSString("NSEventTrackingRunLoopMode"),
			objc.NSString("kCFRunLoopDefaultMode"),
			objc.NSString("NSModalPanelRunLoopMode"),
		)
		nsMenu.Send(objc.Sel("performSelector:withObject:afterDelay:inModes:"),
			objc.Sel("cancelTrackingWithoutAnimation"), pureobjc.ID(0), d.Seconds(), modes)
	})
}

// clickTrayButton presses the status bar button through AppKit (performClick:), which
// takes the same target/action path as a mouse click on the menu bar icon.
func clickTrayButton(item pureobjc.ID) time.Duration {
	start := time.Now()
	objc.DispatchMainSync(func() {
		item.Send(objc.Sel("button")).Send(objc.Sel("performClick:"), pureobjc.ID(0))
	})
	return time.Since(start)
}

func waitTrayEvent(t *testing.T, events <-chan Event) Event {
	t.Helper()
	select {
	case ev := <-events:
		return ev
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for a tray Click event")
	}
	return Event{}
}

// Before the fix the menu was installed permanently with -[NSStatusItem setMenu:], so
// AppKit opened it on every click and the button action (and therefore every tray
// Click event) never fired while a menu was attached.
func TestDarwinTrayClickWithMenuStillEmitsClickEvent(t *testing.T) {
	guitest.Require(t)
	icon, m, events := newDarwinTestTray(t, false)
	item := trayHandle(icon)

	var installed pureobjc.ID
	objc.DispatchMainSync(func() { installed = item.Send(objc.Sel("menu")) })
	if installed != 0 {
		t.Fatal("NSStatusItem.menu is set permanently; clicks would never reach the tray target")
	}

	time.Sleep(300 * time.Millisecond)          // let the menu bar lay out the new status item
	closeOpenMenuSoon(m, 1500*time.Millisecond) // only matters if a menu wrongly opens
	elapsed := clickTrayButton(item)
	ev := waitTrayEvent(t, events)
	if ev.Type != EventClick || ev.Button != "Left" || ev.ButtonState != "Up" {
		t.Fatalf("tray event = %+v, want Left/Up Click", ev)
	}
	if ev.Rect == nil || ev.Rect.Size.Width <= 0 || ev.Rect.Size.Height <= 0 || ev.Position == nil {
		t.Fatalf("tray event lacks position/rect: %+v pos=%+v rect=%+v", ev, ev.Position, ev.Rect)
	}
	if elapsed > time.Second {
		t.Fatalf("left click opened the menu although showMenuOnLeftClick=false (click took %v)", elapsed)
	}
}

func TestDarwinTrayLeftClickOpensMenuWhenEnabled(t *testing.T) {
	guitest.Require(t)
	icon, m, events := newDarwinTestTray(t, true)
	item := trayHandle(icon)

	closeOpenMenuSoon(m, 400*time.Millisecond)
	elapsed := clickTrayButton(item)
	t.Logf("left click with menu took %v", elapsed)
	waitTrayEvent(t, events)
	if elapsed < 300*time.Millisecond {
		t.Fatalf("left click returned after %v; the tray menu did not open", elapsed)
	}
	var installed pureobjc.ID
	objc.DispatchMainSync(func() { installed = item.Send(objc.Sel("menu")) })
	if installed != 0 {
		t.Fatal("tray menu stayed attached to the status item after it closed")
	}

	if err := icon.SetShowMenuOnLeftClick(false); err != nil {
		t.Fatalf("SetShowMenuOnLeftClick: %v", err)
	}
	closeOpenMenuSoon(m, 1500*time.Millisecond)
	elapsed = clickTrayButton(item)
	t.Logf("left click without menu took %v", elapsed)
	if elapsed > time.Second {
		t.Fatalf("menu opened after SetShowMenuOnLeftClick(false) (click took %v)", elapsed)
	}
	waitTrayEvent(t, events)
}

func TestTrayIconSizeKeepsAspectRatio(t *testing.T) {
	cases := []struct{ in, want objc.NSSize }{
		{objc.NSMakeSize(16, 16), objc.NSMakeSize(16, 16)},
		{objc.NSMakeSize(32, 32), objc.NSMakeSize(22, 22)},
		{objc.NSMakeSize(64, 32), objc.NSMakeSize(44, 22)},
		{objc.NSMakeSize(30, 18), objc.NSMakeSize(30, 18)},
	}
	for _, tc := range cases {
		w, h := trayIconSize(tc.in)
		if w != tc.want.Width || h != tc.want.Height {
			t.Fatalf("trayIconSize(%v) = %vx%v, want %v", tc.in, w, h, tc.want)
		}
	}
}

// Tauri emits TrayIconEvent::Enter/Move/Leave on macOS (tray-icon installs an
// NSTrackingArea on the status bar button). Before the fix the button had no tracking
// area and the target had no mouseEntered:/mouseMoved:/mouseExited: handlers, so these
// events were never emitted. The test checks the tracking area AppKit will use and then
// sends the three callbacks the way AppKit does, without moving the real pointer.
func TestDarwinTrayHoverEmitsEnterMoveLeave(t *testing.T) {
	guitest.Require(t)
	icon, _, clicks := newDarwinTestTray(t, true)
	events := make(chan Event, 8)
	icon.OnEvent(func(ev Event) { events <- ev })
	item := trayHandle(icon)
	time.Sleep(300 * time.Millisecond) // let the status bar lay out the button

	var owner pureobjc.ID
	var options uintptr
	objc.DispatchMainSync(func() {
		areas := item.Send(objc.Sel("button")).Send(objc.Sel("trackingAreas"))
		n := objc.SendUintptr(areas, objc.Sel("count"))
		for i := uintptr(0); i < n; i++ {
			area := areas.Send(objc.Sel("objectAtIndex:"), i)
			o := area.Send(objc.Sel("owner"))
			if o == 0 || !objc.SendBoolWithUintptr(o, objc.Sel("respondsToSelector:"), uintptr(objc.Sel("gouriTrayIconClicked:"))) {
				continue
			}
			owner, options = o, objc.SendUintptr(area, objc.Sel("options"))
		}
	})
	if owner == 0 {
		t.Fatal("status bar button has no tracking area owned by the tray target")
	}
	want := nsTrackingMouseEnteredAndExited | nsTrackingMouseMoved | nsTrackingActiveAlways | nsTrackingInVisibleRect
	if options&want != want {
		t.Fatalf("tracking area options = %#x, want %#x set", options, want)
	}

	for _, step := range []struct {
		sel  string
		want EventType
	}{{"mouseEntered:", EventEnter}, {"mouseMoved:", EventMove}, {"mouseExited:", EventLeave}} {
		objc.DispatchMainSync(func() {
			if !objc.SendBoolWithUintptr(owner, objc.Sel("respondsToSelector:"), uintptr(objc.Sel(step.sel))) {
				t.Errorf("tray target does not implement %s", step.sel)
				return
			}
			owner.Send(objc.Sel(step.sel), pureobjc.ID(0))
		})
		if t.Failed() {
			return
		}
		ev := waitTrayEvent(t, events)
		if ev.Type != step.want || ev.ID != icon.ID() {
			t.Fatalf("%s: event = %+v, want type %s for %q", step.sel, ev, step.want, icon.ID())
		}
		if ev.Button != "" || ev.ButtonState != "" {
			t.Errorf("%s: pointer event carries button %q/%q, want none", step.sel, ev.Button, ev.ButtonState)
		}
		if ev.Rect == nil || ev.Rect.Size.Width <= 0 || ev.Rect.Size.Height <= 0 || ev.Position == nil {
			t.Errorf("%s: event geometry = position %v rect %v, want both set", step.sel, ev.Position, ev.Rect)
		}
	}
	select {
	case ev := <-clicks:
		t.Fatalf("OnClick received a pointer event: %+v", ev)
	case <-time.After(200 * time.Millisecond):
	}
}
