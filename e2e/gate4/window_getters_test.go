//go:build gate4

package gate4

import (
	"math"
	"runtime"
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
