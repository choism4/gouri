//go:build gate4 && darwin

package gate4

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/internal/guitest"
)

// macOS plugin scenarios: the tray icon (menu bar status item), its menu, and
// global shortcuts, driven with real pointer and keyboard input.

// createTray creates the harness tray icon and returns the centre of the status
// item in input coordinates, once the menu bar has laid it out and macOS sends the
// app pointer events for it. The pointer ends on the page's click target.
func createTray(t *testing.T, a *App, showMenuOnLeftClick bool) Point {
	t.Helper()
	a.trayPointer() // starts the count
	a.MustCall("main", "tray-create", map[string]any{"showMenuOnLeftClick": showMenuOnLeftClick})
	p := trayCentre(t, a)
	wakeTrayItem(t, a, p)
	return trayCentre(t, a)
}

// wakeTrayItem waits until macOS sends the app a mouseEntered for its new status
// item, and then moves the pointer off it again.
//
// On macOS 26 another process (Control Center) shows status items. About one new
// item in six gets no pointer events there, however often the pointer crosses it,
// until the menu bar is laid out again; a Tauri app has the same (#428). A new title
// makes the menu bar do that. The wait ends on AppKit's own event, not on a tray
// event of the runtime: what the runtime makes of it is for the scenario to check,
// once.
func wakeTrayItem(t *testing.T, a *App, p Point) {
	t.Helper()
	away := a.Locate("main", "#click-target")
	movePath(t, a, away.X, away.Y, p.X, p.Y)
	titles := []string{"G5", "G4"}
	deadline := time.Now().Add(5 * time.Second)
	for n := 0; ; n++ {
		a.MustCall("main", "tray-title", map[string]any{"title": titles[n%len(titles)]})
		for next := time.Now().Add(500 * time.Millisecond); time.Now().Before(next); time.Sleep(20 * time.Millisecond) {
			if a.trayPointer().Entered == 0 {
				continue
			}
			movePath(t, a, p.X, p.Y, away.X, away.Y)
			Eventually(t, 5*time.Second, "macOS to report the pointer off the tray icon", func() bool {
				c := a.trayPointer()
				return c.Exited >= c.Entered
			})
			t.Logf("macOS serves the tray icon after %d title changes", n+1)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("macOS sent the app no mouseEntered for its status item at (%.0f,%.0f) after %d title changes; the runtime had nothing to report", p.X, p.Y, n+1)
		}
	}
}

// trayPointerCount is how often macOS told the app that the pointer entered and
// left its status item, read from AppKit without the runtime.
type trayPointerCount struct{ Entered, Exited int }

func (a *App) trayPointer() trayPointerCount {
	a.t.Helper()
	var c trayPointerCount
	if err := jsonInto(a.MustCall("main", "tray-pointer", nil), &c); err != nil {
		a.t.Fatal(err)
	}
	return c
}

// trayCentre waits for the status item's final place and returns its centre.
func trayCentre(t *testing.T, a *App) Point {
	t.Helper()
	// The menu bar places a new status item, then may move it as it settles; wait until
	// two reads 100ms apart agree.
	var r, prev Rect
	Eventually(t, 5*time.Second, "tray icon laid out in the menu bar", func() bool {
		raw, err := a.Call("main", "tray-rect", nil)
		if err != nil || json.Unmarshal(raw, &struct {
			X, Y, W, H *float64
		}{&r.X, &r.Y, &r.W, &r.H}) != nil {
			return false
		}
		// Before macOS puts the icon into the menu bar, its place is below the screen.
		stable := r.W > 0 && r.H > 0 && r.Y < r.H && r == prev
		prev = r
		if !stable {
			time.Sleep(100 * time.Millisecond)
		}
		return stable
	})
	return Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
}

// trayClickTarget starts each app outside the menu bar. The previous app
// can leave the pointer at exactly the spot the next status item occupies.
// Require an entry and a move from the runtime before the first press. The
// click itself is sent once and must produce a fresh event.
func trayClickTarget(t *testing.T, a *App, menuOnLeft bool) Point {
	t.Helper()
	away := a.Locate("main", "#click-target")
	if err := a.In.Move(away.X, away.Y); err != nil {
		t.Fatal(err)
	}
	p := createTray(t, a, menuOnLeft)
	since := a.Mark()
	movePath(t, a, away.X, away.Y, p.X-2, p.Y)
	trayEvent(a, since, "Enter", "")
	since = a.Mark()
	if err := a.In.Move(p.X, p.Y); err != nil {
		t.Fatal(err)
	}
	trayEvent(a, since, "Move", "")
	return p
}

// trayEvent waits for a native tray event of type typ (and button, if set).
func trayEvent(a *App, since int, typ, button string) Msg {
	a.t.Helper()
	m, ok := a.waitMsg(since, func(m Msg) bool {
		return m.Kind == "native" && m.Event == "tray" && strField(m, "type") == typ && (button == "" || strField(m, "button") == button)
	}, 5*time.Second)
	if !ok {
		a.AssertAlive()
		c := a.trayPointer()
		a.t.Fatalf("timed out after 5s waiting for tray event %s %s; so far macOS sent the app %d mouseEntered and %d mouseExited for its status item", typ, button, c.Entered, c.Exited)
	}
	return m
}

// chooseTrayItem picks the n-th item (1-based) of the open tray menu with the
// keyboard, which only reaches the menu while it is open, and waits for its event.
func chooseTrayItem(t *testing.T, a *App, since, n int, wantID string) {
	t.Helper()
	time.Sleep(400 * time.Millisecond) // let the menu start tracking
	for i := 0; i < n; i++ {
		if err := a.In.Press(osinput.KeyDown, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.In.Press(osinput.KeyReturn, 0); err != nil {
		t.Fatal(err)
	}
	a.WaitNative(since, "tray-menu", func(m Msg) bool { return strField(m, "id") == wantID }, 5*time.Second)
}

// A real left click on a tray icon whose menu opens on left click must both emit
// a Click event (with position and rect) and open the menu. Before #8 the menu was
// installed permanently on the status item, so AppKit swallowed every click.
func TestTrayClickEmitsClickAndOpensMenu(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	p := trayClickTarget(t, a, true)
	since := a.Mark()
	if err := a.In.Click(osinput.Left, p.X, p.Y, 1); err != nil {
		t.Fatal(err)
	}
	m := trayEvent(a, since, "Click", "Left")
	var ev struct {
		Position *struct{ X, Y float64 }
		Rect     *struct {
			Size struct{ Width, Height float64 }
		}
	}
	if err := m.Decode(&ev); err != nil || ev.Position == nil || ev.Rect == nil || ev.Rect.Size.Width <= 0 {
		t.Fatalf("Click event without position/rect: %s", m)
	}
	chooseTrayItem(t, a, since, 1, "tray-open")
	a.StayAlive(500 * time.Millisecond)
}

// With showMenuOnLeftClick=false a left click only emits Click; a right click
// emits Click and opens the menu.
func TestTrayLeftClickWithoutMenuThenRightClickMenu(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	p := trayClickTarget(t, a, false)
	since := a.Mark()
	if err := a.In.Click(osinput.Left, p.X, p.Y, 1); err != nil {
		t.Fatal(err)
	}
	trayEvent(a, since, "Click", "Left")
	time.Sleep(400 * time.Millisecond)
	// If the menu had opened, Down+Return would choose its first item.
	_ = a.In.Press(osinput.KeyDown, 0)
	_ = a.In.Press(osinput.KeyReturn, 0)
	if m, chosen := nativeSeen(a, since, "tray-menu", 800*time.Millisecond); chosen {
		t.Fatalf("left click opened the tray menu despite showMenuOnLeftClick=false: %s", m)
	}

	since = a.Mark()
	if err := a.In.Click(osinput.Right, p.X, p.Y, 1); err != nil {
		t.Fatal(err)
	}
	trayEvent(a, since, "Click", "Right")
	chooseTrayItem(t, a, since, 1, "tray-open")
	a.StayAlive(500 * time.Millisecond)
}

// Rebuilding the installed tray menu and then choosing items with the real menu
// must deliver their events. Before #8 a rebuild released the click target the
// status item's menu still pointed at, and choosing an item crashed the app.
func TestTrayMenuWorksAfterRebuild(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	p := trayClickTarget(t, a, true)
	a.MustCall("main", "tray-prepend", map[string]any{"id": "tray-new", "text": "Gate4 New"})
	for i, want := range []string{"tray-new", "tray-open"} {
		since := a.Mark()
		if err := a.In.Click(osinput.Left, p.X, p.Y, 1); err != nil {
			t.Fatal(err)
		}
		trayEvent(a, since, "Click", "Left")
		chooseTrayItem(t, a, since, i+1, want)
		a.AssertAlive()
	}
	a.StayAlive(500 * time.Millisecond)
}

// Choosing a check item in the real menu toggles its checked state each time.
func TestTrayCheckItemToggles(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	p := trayClickTarget(t, a, true)
	for _, want := range []bool{true, false} {
		since := a.Mark()
		if err := a.In.Click(osinput.Left, p.X, p.Y, 1); err != nil {
			t.Fatal(err)
		}
		trayEvent(a, since, "Click", "Left")
		chooseTrayItem(t, a, since, 2, "tray-check")
		var st struct{ Checked bool }
		if err := json.Unmarshal(a.MustCall("main", "tray-check-state", nil), &st); err != nil {
			t.Fatal(err)
		}
		if st.Checked != want {
			t.Fatalf("check item checked = %v, want %v", st.Checked, want)
		}
	}
	a.StayAlive(300 * time.Millisecond)
}

// Moving the real pointer onto, across and off the tray icon emits Enter, Move and
// Leave like Tauri's TrayIconEvent (fixed by #35).
// movePath moves the pointer from (x0,y0) to (x1,y1) in small steps with no button
// held: hover tracking areas ignore drags.
func movePath(t *testing.T, a *App, x0, y0, x1, y1 float64) {
	t.Helper()
	const steps = 20
	for i := 1; i <= steps; i++ {
		f := float64(i) / steps
		if err := a.In.Move(x0+(x1-x0)*f, y0+(y1-y0)*f); err != nil {
			t.Fatal(err)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestTrayHoverEnterMoveLeave(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	p := createTray(t, a, false)
	away := a.Locate("main", "#click-target")
	if err := a.In.Move(away.X, away.Y); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	since := a.Mark()
	movePath(t, a, away.X, away.Y, p.X, p.Y)
	trayEvent(a, since, "Enter", "")
	if err := a.In.Move(p.X+2, p.Y); err != nil {
		t.Fatal(err)
	}
	trayEvent(a, since, "Move", "")
	movePath(t, a, p.X+2, p.Y, away.X, away.Y)
	trayEvent(a, since, "Leave", "")
	a.StayAlive(300 * time.Millisecond)
}

const shortcutMods = osinput.Ctrl | osinput.Alt | osinput.Shift | osinput.Meta

// shortcutStates returns the states of native shortcut events for shortcut since.
func shortcutStates(a *App, since int, shortcut string, want int, timeout time.Duration) []string {
	deadline := time.Now().Add(timeout)
	for {
		var states []string
		for _, m := range a.msgsSince(since) {
			if m.Kind == "native" && m.Event == "shortcut" && strField(m, "shortcut") == shortcut {
				states = append(states, strField(m, "state"))
			}
		}
		if len(states) >= want || time.Now().After(deadline) {
			return states
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Real key presses of a registered global shortcut deliver Pressed/Released
// strictly alternating, with no duplicates (fixed by #9).
func TestGlobalShortcutPressReleaseOrder(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	const shortcut = "Control+Alt+Shift+Super+F12"
	a.MustCall("main", "shortcut-register", map[string]any{"shortcut": shortcut})
	defer func() { _, _ = a.Call("main", "shortcut-unregister", map[string]any{"shortcut": shortcut}) }()
	since := a.Mark()
	const presses = 10
	for i := 0; i < presses; i++ {
		if err := a.In.Press(osinput.KeyF12, shortcutMods); err != nil {
			t.Fatal(err)
		}
	}
	states := shortcutStates(a, since, shortcut, 2*presses, 5*time.Second)
	if len(states) != 2*presses {
		t.Fatalf("got %d shortcut events %v, want %d", len(states), states, 2*presses)
	}
	for i, s := range states {
		want := "Pressed"
		if i%2 == 1 {
			want = "Released"
		}
		if s != want {
			t.Fatalf("event %d = %s, want %s (all: %v)", i, s, want, states)
		}
	}
	a.StayAlive(300 * time.Millisecond)
}

// F13 and numpad keys register and fire like in global-hotkey (fixed by #38).
func TestGlobalShortcutExtendedKeys(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	for _, c := range []struct {
		name string
		key  osinput.Key
	}{{"F13", osinput.KeyF13}, {"Numpad7", osinput.KeyNumpad7}} {
		shortcut := "Control+Alt+Shift+Super+" + c.name
		if _, err := a.Call("main", "shortcut-register", map[string]any{"shortcut": shortcut}); err != nil {
			t.Fatalf("register %s: %v", shortcut, err)
		}
		since := a.Mark()
		if err := a.In.Press(c.key, shortcutMods); err != nil {
			t.Fatal(err)
		}
		if states := shortcutStates(a, since, shortcut, 2, 5*time.Second); fmt.Sprint(states) != "[Pressed Released]" {
			t.Fatalf("%s events = %v, want [Pressed Released]", shortcut, states)
		}
		_, _ = a.Call("main", "shortcut-unregister", map[string]any{"shortcut": shortcut})
	}
	a.StayAlive(300 * time.Millisecond)
}

// nativeSeen reports whether a native event arrived since mark within timeout.
func nativeSeen(a *App, since int, event string, timeout time.Duration) (Msg, bool) {
	return a.waitMsg(since, func(m Msg) bool { return m.Kind == "native" && m.Event == event }, timeout)
}

// msgsSince returns a copy of the messages received after cursor since.
func (a *App) msgsSince(since int) []Msg {
	a.mu.Lock()
	defer a.mu.Unlock()
	if since >= len(a.msgs) {
		return nil
	}
	return append([]Msg(nil), a.msgs[since:]...)
}
