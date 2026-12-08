//go:build gate4

package gate4

import (
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/internal/guitest"
)

type windowFlags struct {
	Resizable   bool   `json:"resizable"`
	Decorated   bool   `json:"decorated"`
	AlwaysOnTop bool   `json:"always_on_top"`
	Maximizable bool   `json:"maximizable"`
	Minimizable bool   `json:"minimizable"`
	Closable    bool   `json:"closable"`
	Enabled     bool   `json:"enabled"`
	Error       string `json:"error"`
}

// TestSetClosableBlocksNativeClose checks Window.setClosable against real
// input. On macOS and Windows, with closable off, the title-bar close button
// must not request a close. On Linux closable is a window-manager hint (GTK
// deletable / MWM functions) and tao emits CloseRequested for every
// delete-event, so the scenario checks instead that the window's
// _MOTIF_WM_HINTS removes close, maximize and minimize. With
// closable back on, the same input (close button, or the window manager's
// Alt+F4 on Linux) must request a close. It also checks that the is_*
// getters report what the set_* commands applied.
func TestSetClosableBlocksNativeClose(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	since := a.Mark()
	a.Click("main", "#btn-open-second", osinput.Left, 1)
	a.WaitObsSince(since, "second", "ready", nil, 15*time.Second)
	var armed struct {
		Armed bool
		Error string
	}
	a.Page("second", "armClose", nil, &armed)
	if !armed.Armed {
		t.Fatalf("arming the close listener failed: %s", armed.Error)
	}

	flags := func() windowFlags {
		t.Helper()
		var f windowFlags
		a.Page("second", "windowFlags", nil, &f)
		if f.Error != "" {
			t.Fatalf("is_* rejected: %s", f.Error)
		}
		return f
	}
	set := func(flag string, value bool) {
		t.Helper()
		var out struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		a.Page("second", "setWindowFlag", map[string]any{"flag": flag, "value": value}, &out)
		if !out.OK {
			t.Fatalf("set_%s(%v) rejected: %s", flag, value, out.Error)
		}
	}

	if f := flags(); !f.Decorated || f.AlwaysOnTop || !f.Maximizable || !f.Minimizable || !f.Closable {
		t.Fatalf("initial flags = %+v, want decorated, maximizable, minimizable, closable and not always on top", f)
	}

	// Find the close button while it is enabled; its position does not move.
	var btn struct{ X, Y float64 }
	if runtime.GOOS != "linux" {
		if err := jsonInto(a.MustCall("second", "close-button", nil), &btn); err != nil {
			t.Fatal(err)
		}
	}
	closeByInput := func() {
		t.Helper()
		if runtime.GOOS == "linux" {
			a.Foreground("second")
			if err := a.In.Press(osinput.KeyF4, osinput.Alt); err != nil {
				t.Fatal(err)
			}
			return
		}
		if err := a.In.Move(btn.X, btn.Y); err != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond) // let the button's hover state settle
		if err := a.In.Click(osinput.Left, btn.X, btn.Y, 1); err != nil {
			t.Fatal(err)
		}
	}

	set("maximizable", false)
	set("minimizable", false)
	set("closable", false)
	if f := flags(); f.Maximizable || f.Minimizable || f.Closable || !f.Decorated {
		t.Fatalf("flags after set_*(false) = %+v, want maximizable, minimizable and closable off", f)
	}

	if runtime.GOOS == "linux" {
		id := x11WindowByTitle(t, "Gate4 Second")
		Eventually(t, 5*time.Second, "_MOTIF_WM_HINTS removes close, maximize and minimize", func() bool {
			c, mx, mn := mwmFunctions(t, id)
			return !c && !mx && !mn
		})
		set("maximizable", true)
		set("minimizable", true)
		set("closable", true)
		Eventually(t, 5*time.Second, "_MOTIF_WM_HINTS allows close, maximize and minimize again", func() bool {
			c, mx, mn := mwmFunctions(t, id)
			return c && mx && mn
		})
	} else {
		since = a.Mark()
		closeByInput()
		if m, seen := a.ObsSeen(since, "second", "close.requested", 2500*time.Millisecond); seen {
			t.Fatalf("closable=false window still requested a close from native input: %+v", m)
		}
	}

	// Positive control: the same input closes once closable is back on.
	set("closable", true)
	if f := flags(); !f.Closable {
		t.Fatalf("is_closable after set_closable(true) = false")
	}
	since = a.Mark()
	closeByInput()
	a.WaitObsSince(since, "second", "close.requested", nil, 8*time.Second)

	a.Page("second", "destroy", nil, nil)
	Eventually(t, 8*time.Second, "second window destroyed", func() bool {
		var ls []string
		_ = jsonInto(a.MustCall("main", "windows", nil), &ls)
		return len(ls) == 1 && ls[0] == "main"
	})
	a.StayAlive(time.Second)
}

// mwmFunctions decodes the functions of window id's _MOTIF_WM_HINTS, the
// hint GTK (gtk_window_set_deletable, gdk_window_set_functions) and tao use
// for closable, maximizable and minimizable on X11. Window managers decide
// whether to honour it (Openbox, for one, ignores the functions).
func mwmFunctions(t *testing.T, id string) (closable, maximizable, minimizable bool) {
	t.Helper()
	const (
		hintsFunctions = 1 << 0
		funcAll        = 1 << 0
		funcMinimize   = 1 << 3
		funcMaximize   = 1 << 4
		funcClose      = 1 << 5
	)
	out := x11Prop(t, id, "_MOTIF_WM_HINTS")
	_, values, ok := strings.Cut(out, "=")
	if !ok {
		return true, true, true // no hint: the window manager allows everything
	}
	var f []uint64
	for _, v := range strings.Split(values, ",") {
		n, err := strconv.ParseUint(strings.TrimSpace(v), 0, 32)
		if err != nil {
			t.Fatalf("_MOTIF_WM_HINTS %q: %v", out, err)
		}
		f = append(f, n)
	}
	if len(f) < 2 || f[0]&hintsFunctions == 0 {
		return true, true, true
	}
	has := func(bit uint64) bool {
		if f[1]&funcAll != 0 {
			return f[1]&bit == 0 // ALL minus the listed functions
		}
		return f[1]&bit != 0
	}
	return has(funcClose), has(funcMaximize), has(funcMinimize)
}

// TestIgnoreCursorEventsAndSetEnabledBlockClicks clicks the page with a real
// mouse while setIgnoreCursorEvents(true), then while setEnabled(false), is in
// force: neither click may reach the page. Undoing each must let the same
// click through again.
func TestIgnoreCursorEventsAndSetEnabledBlockClicks(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	p := a.Locate("main", "#click-target")
	click := func() {
		t.Helper()
		if err := a.In.Click(osinput.Left, p.X, p.Y, 1); err != nil {
			t.Fatal(err)
		}
	}
	set := func(flag string, value bool) {
		t.Helper()
		var out struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		a.Page("main", "setWindowFlag", map[string]any{"flag": flag, "value": value}, &out)
		if !out.OK {
			t.Fatalf("set_%s(%v) rejected: %s", flag, value, out.Error)
		}
	}
	clickArrives := func() {
		t.Helper()
		a.Foreground("main")
		since := a.Mark()
		click()
		a.WaitObsSince(since, "main", "mouse.click", nil, 5*time.Second)
	}

	clickArrives()

	for _, c := range []struct {
		flag           string
		block, unblock bool
	}{
		{"ignore_cursor_events", true, false},
		{"enabled", false, true},
	} {
		set(c.flag, c.block)
		if c.flag == "enabled" {
			var f windowFlags
			a.Page("main", "windowFlags", nil, &f)
			if f.Error != "" || f.Enabled {
				t.Fatalf("is_enabled after set_enabled(false) = %+v, want false", f)
			}
		}
		since := a.Mark()
		click()
		if m, seen := a.ObsSeen(since, "main", "mouse.click", 2500*time.Millisecond); seen {
			t.Fatalf("set_%s(%v): a real click still reached the page: %+v", c.flag, c.block, m)
		}
		set(c.flag, c.unblock)
		clickArrives()
	}
	a.StayAlive(500 * time.Millisecond)
}
