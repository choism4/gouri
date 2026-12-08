//go:build gate4

package gate4

import (
	"runtime"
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
	Error       string `json:"error"`
}

// TestSetClosableBlocksNativeClose checks Window.setClosable against real
// input. With closable off, the native close control (the title-bar close
// button on macOS and Windows, the window manager's Alt+F4 on Linux) must not
// request a close. With closable back on, the same input must. It also checks
// that the is_* getters report what the set_* commands applied.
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

	since = a.Mark()
	closeByInput()
	if m, seen := a.ObsSeen(since, "second", "close.requested", 2500*time.Millisecond); seen {
		t.Fatalf("closable=false window still requested a close from native input: %+v", m)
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
