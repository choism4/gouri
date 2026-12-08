//go:build gate4

package gate4

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestAppModuleCommands drives @tauri-apps/api/app from the page. It checks
// getIdentifier against the config and supportsMultipleWindows. On macOS,
// hide() and show() change NSApp's hidden state and setDockVisibility
// switches the activation policy (read from AppKit). Elsewhere those three
// reject with ERR_UNSUPPORTED, as Tauri documents them macOS only.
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
			if r := call(c.cmd, c.args); r.OK || !strings.Contains(r.Rejected, "ERR_UNSUPPORTED") {
				t.Fatalf("%s = %+v, want ERR_UNSUPPORTED", c.cmd, r)
			}
		}
		a.AssertAlive()
		return
	}

	type appState struct {
		Hidden           bool `json:"hidden"`
		ActivationPolicy int  `json:"activationPolicy"`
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
	mustOK("set_dock_visibility", map[string]bool{"visible": false})
	Eventually(t, 5*time.Second, "setDockVisibility(false) makes the app an accessory", func() bool { return state().ActivationPolicy == 1 })
	mustOK("set_dock_visibility", map[string]bool{"visible": true})
	Eventually(t, 5*time.Second, "setDockVisibility(true) restores the Dock icon", func() bool { return state().ActivationPolicy == 0 })
	a.AssertAlive()
}
