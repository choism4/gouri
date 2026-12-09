//go:build gate4

package gate4

import (
	"encoding/json"
	"runtime"
	"testing"
	"time"
)

// TestAppModuleCommands drives @tauri-apps/api/app from the page. It checks
// getIdentifier against the config and supportsMultipleWindows. On macOS,
// hide() and show() change NSApp's hidden state and setDockVisibility
// switches the activation policy (read from AppKit). Elsewhere those three
// are macOS only and resolve without doing anything, as in Tauri.
func TestAppModuleCommands(t *testing.T) {
	a := LaunchWithoutInput(t)
	type result struct {
		OK       bool            `json:"ok"`
		Value    json.RawMessage `json:"value"`
		Rejected string          `json:"rejected"`
		Error    string          `json:"error"`
	}
	call := func(cmd string, args any) result {
		t.Helper()
		var out result
		a.Page("main", "appInvoke", map[string]any{"cmd": cmd, "args": args}, &out)
		if out.Error != "" {
			t.Fatalf("%s: %s", cmd, out.Error)
		}
		return out
	}
	if r := call("identifier", nil); !r.OK || string(r.Value) != `"io.github.choism4.gouri.gate4"` {
		t.Fatalf("getIdentifier() = %+v", r)
	}
	if r := call("supports_multiple_windows", nil); !r.OK || string(r.Value) != "true" {
		t.Fatalf("supportsMultipleWindows() = %+v", r)
	}

	if runtime.GOOS != "darwin" {
		for _, c := range []struct {
			cmd  string
			args any
		}{{"app_hide", nil}, {"app_show", nil}, {"set_dock_visibility", map[string]bool{"visible": false}}} {
			if r := call(c.cmd, c.args); !r.OK {
				t.Fatalf("%s = %+v, want it to resolve as in Tauri", c.cmd, r)
			}
		}
		a.AssertAlive()
		return
	}

	type appState struct {
		Hidden           bool `json:"hidden"`
		ActivationPolicy int  `json:"activationPolicy"`
		AllCanHide       bool `json:"allCanHide"`
		HasKeyWindow     bool `json:"hasKeyWindow"`
	}
	state := func() appState {
		t.Helper()
		var s appState
		if err := json.Unmarshal(a.MustCall("main", "app-state", nil), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	mustOK := func(cmd string, args any) {
		t.Helper()
		if r := call(cmd, args); !r.OK {
			t.Fatalf("%s rejected: %s", cmd, r.Rejected)
		}
	}
	mustOK("app_hide", nil)
	Eventually(t, 5*time.Second, "hide() hides the application", func() bool { return state().Hidden })
	mustOK("app_show", nil)
	Eventually(t, 5*time.Second, "show() unhides the application", func() bool { return !state().Hidden })
	focusedBefore := state().HasKeyWindow
	mustOK("set_dock_visibility", map[string]bool{"visible": false})
	Eventually(t, 5*time.Second, "setDockVisibility(false) makes the app an accessory", func() bool { return state().ActivationPolicy == 1 })
	if focusedBefore {
		// Tauri's set_dock_visibility refocuses the window that was focused.
		Eventually(t, 5*time.Second, "the focused window is focused again after hiding the Dock icon", func() bool { return state().HasKeyWindow })
	}
	if state().AllCanHide {
		t.Fatal("setDockVisibility(false) left windows that can hide; tao sets canHide NO so they stay on screen")
	}
	mustOK("set_dock_visibility", map[string]bool{"visible": true})
	Eventually(t, 5*time.Second, "setDockVisibility(true) restores the Dock icon", func() bool { return state().ActivationPolicy == 0 })
	// tao ignores a hide within a second of a show (DOCK_SHOW_TIMEOUT): the
	// foreground transform is asynchronous and a quick hide/show burst leaves
	// extra Dock icons.
	mustOK("set_dock_visibility", map[string]bool{"visible": false})
	time.Sleep(300 * time.Millisecond)
	if p := state().ActivationPolicy; p != 0 {
		t.Fatalf("setDockVisibility(false) right after a show changed the policy to %d; tao ignores it", p)
	}
	time.Sleep(time.Second)
	mustOK("set_dock_visibility", map[string]bool{"visible": false})
	Eventually(t, 5*time.Second, "setDockVisibility(false) a second after the show hides the Dock icon", func() bool { return state().ActivationPolicy == 1 })
	mustOK("set_dock_visibility", map[string]bool{"visible": true})
	Eventually(t, 5*time.Second, "setDockVisibility(true) restores the Dock icon again", func() bool { return state().ActivationPolicy == 0 })
	a.AssertAlive()
}
