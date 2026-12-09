//go:build gate4

package gate4

import (
	"encoding/json"
	"math"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
)

// TestSetCursorPositionAndGrabMoveTheRealPointer warps the pointer with
// setCursorPosition and reads it back with the native cursorPosition: it
// must land at the window's inner position plus the offset. On Windows and
// X11, setCursorGrab(true) confines it, so a warp past the window stops at
// its edge, and releasing the grab lets the same warp leave the window.
// setCursorIcon and setCursorVisible must be accepted natively.
func TestSetCursorPositionAndGrabMoveTheRealPointer(t *testing.T) {
	guitest.Require(t)
	a := LaunchWithoutInput(t)
	invoke := func(cmd string, args any, v any) {
		t.Helper()
		var out struct {
			Value json.RawMessage `json:"value"`
			Error string          `json:"error"`
		}
		a.Page("main", "windowInvoke", map[string]any{"cmd": cmd, "args": args}, &out)
		if out.Error != "" {
			t.Fatalf("%s(%v) rejected: %s", cmd, args, out.Error)
		}
		if v != nil {
			if err := json.Unmarshal(out.Value, v); err != nil {
				t.Fatalf("%s returned %s: %v", cmd, out.Value, err)
			}
		}
	}
	type xy struct{ X, Y float64 }
	type wh struct{ Width, Height float64 }
	var inner xy
	var size wh
	invoke("inner_position", nil, &inner)
	invoke("inner_size", nil, &size)
	warp := func(dx, dy float64) xy {
		t.Helper()
		invoke("set_cursor_position", map[string]any{"value": map[string]any{"Physical": map[string]float64{"x": dx, "y": dy}}}, nil)
		var at xy
		invoke("cursor_position", nil, &at)
		return at
	}
	near := func(a, b float64) bool { return math.Abs(a-b) <= 2 }

	dx, dy := math.Round(size.Width/3), math.Round(size.Height/3)
	if at := warp(dx, dy); !near(at.X, inner.X+dx) || !near(at.Y, inner.Y+dy) {
		t.Fatalf("after set_cursor_position(%v,%v) the pointer is at %+v, want inner %+v + offset", dx, dy, at, inner)
	}

	for _, icon := range []string{"crosshair", "help", "nwseResize", "default"} {
		invoke("set_cursor_icon", map[string]any{"value": icon}, nil)
	}
	invoke("set_cursor_visible", map[string]any{"value": false}, nil)
	invoke("set_cursor_visible", map[string]any{"value": true}, nil)

	if runtime.GOOS == "darwin" {
		// macOS grab detaches the pointer from the mouse (tao); warps still
		// move it, so there is no edge to observe.
		invoke("set_cursor_grab", map[string]any{"value": true}, nil)
		invoke("set_cursor_grab", map[string]any{"value": false}, nil)
		return
	}
	if runtime.GOOS == "windows" {
		var focused bool
		invoke("is_focused", nil, &focused)
		if !focused {
			// ClipCursor applies only to the foreground window (tao).
			t.Log("window is not in the foreground; skipping the confinement check")
			return
		}
	}
	// Warp 30px past whichever side of the window has room on its monitor.
	var mon gate4Monitor
	invoke("current_monitor", nil, &mon)
	far := 0.0
	switch {
	case mon.Position.X+mon.Size.Width-(inner.X+size.Width) >= 60:
		far = size.Width + 30
	case inner.X-mon.Position.X >= 60:
		far = -30
	default:
		t.Logf("window %+v %+v fills monitor %+v; skipping the confinement check", inner, size, mon)
		return
	}
	invoke("set_cursor_grab", map[string]any{"value": true}, nil)
	if at := warp(far, dy); at.X > inner.X+size.Width || at.X < inner.X-1 {
		t.Fatalf("with the cursor grabbed a warp to x%+v left the window: pointer %+v, window x %v..%v", far, at, inner.X, inner.X+size.Width)
	}
	invoke("set_cursor_grab", map[string]any{"value": false}, nil)
	if at := warp(far, dy); !near(at.X, inner.X+far) {
		t.Fatalf("after releasing the grab a warp to x%+v stopped at %+v", far, at)
	}
}
