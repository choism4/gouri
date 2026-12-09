//go:build gate4

package gate4

import (
	"runtime"
	"testing"
	"time"
)

// TestWindowCreatedEventsReachPages opens a window through the Go API and
// requires the open page to receive tauri://webview-created and
// tauri://window-created with the new label, as Tauri emits them.
func TestWindowCreatedEventsReachPages(t *testing.T) {
	a := LaunchWithoutInput(t)
	since := a.Mark()
	a.MustCall("main", "open-window", map[string]any{"label": "extra"})
	for _, ev := range []string{"event.webview-created", "event.window-created"} {
		a.WaitObsSince(since, "main", ev, func(m Msg) bool { return strField(m, "label") == "extra" }, 10*time.Second)
	}
	a.AssertAlive()
}

// TestWindowChromeCommandsReachNativeWindow sends setShadow,
// setTitleBarStyle and setSimpleFullscreen with @tauri-apps/api's arguments
// and checks the native window. On macOS, overlay and visible (both with
// FullSizeContentView, as tauri-runtime-wry applies them) give the content
// the whole frame and transparent brings the title bar back above it;
// simple fullscreen covers the screen. Elsewhere simple fullscreen is
// fullscreen, and setShadow (Linux) and setTitleBarStyle (Windows,
// Linux) resolve without changing anything, as in Tauri.
func TestWindowChromeCommandsReachNativeWindow(t *testing.T) {
	a := LaunchWithoutInput(t)
	type result struct {
		OK       bool   `json:"ok"`
		Rejected string `json:"rejected"`
		Error    string `json:"error"`
	}
	send := func(cmd string, value any) result {
		t.Helper()
		var out result
		a.Page("main", "chromeInvoke", map[string]any{"cmd": cmd, "value": value}, &out)
		if out.Error != "" {
			t.Fatalf("%s(%v): %s", cmd, value, out.Error)
		}
		return out
	}
	mustOK := func(cmd string, value any) {
		t.Helper()
		if r := send(cmd, value); !r.OK {
			t.Fatalf("%s(%v) rejected: %s", cmd, value, r.Rejected)
		}
	}
	mustOK("set_shadow", false)
	mustOK("set_shadow", true)

	before := a.Geometry("main")
	if runtime.GOOS == "darwin" {
		// FullSizeContentView makes the content rect the whole frame. AppKit
		// may keep either the frame or the content size when the mask
		// changes (tao's plain setStyleMask: sees the same), so check that
		// the title bar no longer sits above the content.
		fullSize := func(g Geometry) bool { return g.InnerY == g.OuterY && g.InnerH == g.OuterH }
		if fullSize(before) {
			t.Fatalf("window starts with full-size content: %+v", before)
		}
		mustOK("set_title_bar_style", "overlay")
		Eventually(t, 5*time.Second, "overlay title bar puts the content under it", func() bool {
			return fullSize(a.Geometry("main"))
		})
		mustOK("set_title_bar_style", "visible")
		a.StayAlive(300 * time.Millisecond)
		if g := a.Geometry("main"); !fullSize(g) {
			t.Fatalf("visible content = %+v, want the full frame (FullSizeContentView, as wry)", g)
		}
		mustOK("set_title_bar_style", "transparent")
		Eventually(t, 5*time.Second, "transparent title bar puts the content below it again", func() bool {
			g := a.Geometry("main")
			return g.InnerY > g.OuterY && g.InnerH == before.InnerH && g.OuterH == before.OuterH
		})
	} else {
		mustOK("set_title_bar_style", "overlay")
		a.StayAlive(300 * time.Millisecond)
		if g := a.Geometry("main"); g.InnerW != before.InnerW || g.InnerH != before.InnerH {
			t.Fatalf("set_title_bar_style changed the window outside macOS: %+v -> %+v", before, g)
		}
	}

	mustOK("set_simple_fullscreen", true)
	Eventually(t, 10*time.Second, "simple fullscreen covers the screen", func() bool {
		g := a.Geometry("main")
		if runtime.GOOS != "darwin" {
			return g.Fullscreen
		}
		// Simple fullscreen keeps the window in its Space, so native
		// fullscreen stays off; the borderless frame fills the screen.
		return !g.Fullscreen && g.OuterW > before.OuterW && g.OuterH > before.OuterH && g.OuterX == 0
	})
	time.Sleep(time.Second) // let a fullscreen transition settle
	// setShadow during fullscreen is kept for when it ends (Windows defers it
	// while fullscreen borrows WS_POPUP) and must not disturb the window.
	mustOK("set_shadow", false)
	if g := a.Geometry("main"); !g.Fullscreen && runtime.GOOS != "darwin" {
		t.Fatalf("set_shadow during fullscreen left fullscreen: %+v", g)
	}
	mustOK("set_shadow", true)
	mustOK("set_simple_fullscreen", false)
	Eventually(t, 10*time.Second, "leaving simple fullscreen restores the window", func() bool {
		g := a.Geometry("main")
		return !g.Fullscreen && g.OuterW == before.OuterW && g.OuterH == before.OuterH
	})
	a.AssertAlive()
}
