//go:build gate4

package gate4

import (
	"math"
	"runtime"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
)

// TestContractWindowMetrics checks the runtime's window metrics against Tauri's
// contract (tao semantics): inner_position / outer_position / inner_size are
// physical pixels with a top-left origin on the primary display, and feeding a
// getter's value back into the matching setter leaves the window where it is.
//
// On macOS the content view, which the getters measure, reaches under the title bar: tauri-runtime-wry makes a window
// with TitleBarStyle::Visible that way. In a window of 900x640 the page has 612 points and inner_size says 640.
//
// The harness measures the view itself (AppKit on macOS), so this test
// is independent of the getters it checks. It needs no OS input.
func TestContractWindowMetrics(t *testing.T) {
	guitest.Require(t)
	a := LaunchWithoutInput(t)
	g := a.Geometry("main")
	if g.Scale <= 0 {
		t.Fatalf("scale_factor = %v", g.Scale)
	}
	r := a.ViewRect("main")
	page := a.ContentRect("main")
	if bar := r.H - page.H; page.Y-r.Y != bar || (bar > 0) != (runtime.GOOS == "darwin") {
		t.Errorf("the page has %+v of the content view %+v; only on macOS a title bar lies over it", page, r)
	}
	// ViewRect is in input units: Quartz points on macOS, physical px elsewhere.
	unit := 1.0
	if runtime.GOOS == "darwin" {
		unit = g.Scale
	}
	check := func(name string, got int, want float64) {
		t.Helper()
		if math.Abs(float64(got)-want) > 2 {
			t.Errorf("%s = %d, want %.0f (physical px, top-left origin)", name, got, want)
		}
	}
	check("inner_position.x", g.InnerX, r.X*unit)
	check("inner_position.y", g.InnerY, r.Y*unit)
	check("inner_size.width", g.InnerW, r.W*unit)
	check("inner_size.height", g.InnerH, r.H*unit)
	if g.OuterY > g.InnerY || g.OuterX > g.InnerX {
		t.Errorf("outer_position (%d,%d) must not lie right of/below inner_position (%d,%d)", g.OuterX, g.OuterY, g.InnerX, g.InnerY)
	}
	if t.Failed() {
		return
	}

	// get -> set round trips must be stable.
	a.MustCall("main", "set-position", map[string]int{"x": g.OuterX, "y": g.OuterY})
	time.Sleep(300 * time.Millisecond)
	g2 := a.Geometry("main")
	if g2.OuterX != g.OuterX || g2.OuterY != g.OuterY {
		t.Errorf("set_position(outer_position) moved the window: (%d,%d) -> (%d,%d)", g.OuterX, g.OuterY, g2.OuterX, g2.OuterY)
	}
	a.MustCall("main", "set-size", map[string]int{"w": g.InnerW, "h": g.InnerH})
	time.Sleep(300 * time.Millisecond)
	g3 := a.Geometry("main")
	if g3.InnerW != g.InnerW || g3.InnerH != g.InnerH {
		t.Errorf("set_size(inner_size) resized the window: %dx%d -> %dx%d", g.InnerW, g.InnerH, g3.InnerW, g3.InnerH)
	}
	a.AssertAlive()
}
