//go:build gate4

package gate4

import (
	"math"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestWindowTitleReadsNativeTitle checks Window.title() (plugin:window|title)
// against the native title: a title set natively by the runtime, not through
// the page, must come back from the page's title() call, and a title set with
// @tauri-apps/api's set_title arguments ({label, value}) must too.
func TestWindowTitleReadsNativeTitle(t *testing.T) {
	a := LaunchWithoutInput(t)

	readTitle := func() string {
		t.Helper()
		var out struct {
			Title string `json:"title"`
			Error string `json:"error"`
		}
		a.Page("main", "windowTitle", nil, &out)
		if out.Error != "" {
			t.Fatalf("title() rejected: %s", out.Error)
		}
		return out.Title
	}

	native := "Gate4 native title é世"
	a.MustCall("main", "set-title", map[string]string{"title": native})
	Eventually(t, 5*time.Second, "title() returns the natively set title", func() bool { return readTitle() == native })

	viaAPI := "Gate4 title via set_title"
	var set struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	a.Page("main", "setTitleViaApi", map[string]string{"title": viaAPI}, &set)
	if !set.OK {
		t.Fatalf("set_title {label, value} rejected: %s", set.Error)
	}
	Eventually(t, 5*time.Second, "title() returns the title set with {label, value}", func() bool { return readTitle() == viaAPI })
	a.AssertAlive()
}

// TestCursorPositionFollowsPointer moves the real pointer to two points over
// the window and checks cursorPosition() (plugin:window|cursor_position)
// against them: physical pixels, top-left origin of the primary display
// (tao cursor_position). Input coordinates are physical pixels on Windows and
// X11 and Quartz points on macOS, scaled here by the display scale factor.
func TestCursorPositionFollowsPointer(t *testing.T) {
	a := Launch(t)
	unit := 1.0
	if runtime.GOOS == "darwin" {
		unit = a.Geometry("main").Scale
	}
	for _, sel := range []string{"#list-a", "#text"} {
		p := a.Locate("main", sel)
		if err := a.In.Move(p.X, p.Y); err != nil {
			t.Fatalf("move pointer to %s: %v", sel, err)
		}
		wantX, wantY := p.X*unit, p.Y*unit
		var got struct {
			X     float64 `json:"x"`
			Y     float64 `json:"y"`
			Error string  `json:"error"`
		}
		Eventually(t, 5*time.Second, "cursorPosition() matches the pointer over "+sel, func() bool {
			a.Page("main", "cursorPosition", nil, &got)
			if got.Error != "" {
				t.Fatalf("cursorPosition() rejected: %s", got.Error)
			}
			return math.Abs(got.X-wantX) <= 2 && math.Abs(got.Y-wantY) <= 2
		})
	}
	a.AssertAlive()
}

// globalTauriReport is what the page's globalTauri handler returns.
type globalTauriReport struct {
	Present bool     `json:"present"`
	Keys    []string `json:"keys"`
	Plugins []string `json:"plugins"`
	Label   string   `json:"label"`
	Title   string   `json:"title"`
	IsTauri bool     `json:"isTauri"`
	Error   string   `json:"error"`
}

// TestGlobalTauriAbsentByDefault: without app.withGlobalTauri,
// window.__TAURI__ stays undefined, as in Tauri.
func TestGlobalTauriAbsentByDefault(t *testing.T) {
	a := LaunchWithoutInput(t)
	var r globalTauriReport
	a.Page("main", "globalTauri", nil, &r)
	if r.Present {
		t.Fatalf("window.__TAURI__ is defined without app.withGlobalTauri: %+v", r)
	}
	a.AssertAlive()
}

// TestGlobalTauri launches the app with app.withGlobalTauri and uses
// window.__TAURI__ from the page like a script without a bundler: the names of
// Tauri's own bundle.global.js and the plugins are there, and calls reach the app.
func TestGlobalTauri(t *testing.T) {
	a := launch(t, nil, "-with-global-tauri")
	since := a.Mark()
	var r globalTauriReport
	a.Page("main", "globalTauri", nil, &r)
	if r.Error != "" || !r.Present {
		t.Fatalf("window.__TAURI__ with app.withGlobalTauri: %+v", r)
	}
	want := []string{"app", "core", "dpi", "event", "image", "menu", "mocks", "path", "tray", "webview", "webviewWindow", "window"}
	if strings.Join(r.Keys, ",") != strings.Join(want, ",") {
		t.Errorf("Object.keys(window.__TAURI__) = %v, want %v", r.Keys, want)
	}
	if len(r.Plugins) != 11 {
		t.Errorf("plugin namespaces present = %v, want all 11 checked", r.Plugins)
	}
	if r.Label != "main" || r.Title == "" || !r.IsTauri {
		t.Errorf("window.__TAURI__ calls: label %q, title %q, isTauri %v", r.Label, r.Title, r.IsTauri)
	}
	a.WaitObsSince(since, "main", "global-tauri.invoke", nil, 5*time.Second)
	a.AssertAlive()
}
