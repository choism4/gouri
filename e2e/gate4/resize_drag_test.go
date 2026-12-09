//go:build gate4

package gate4

import (
	"math"
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/internal/guitest"
)

// TestStartResizeDraggingResizesWindow presses on an element whose mousedown
// calls startResizeDragging('SouthEast'), drags with the real pointer and
// requires the window to grow by the drag while its top-left stays put.
func TestStartResizeDraggingResizesWindow(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	p := a.Locate("main", "#resize-handle")
	before := a.ContentRect("main")
	const dx, dy = 80.0, 50.0
	since := a.Mark()
	if err := a.In.Move(p.X, p.Y); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := a.In.Down(osinput.Left, p.X, p.Y); err != nil {
		t.Fatal(err)
	}
	a.WaitObsSince(since, "main", "resize-handle.mousedown", func(m Msg) bool { return boolField(m, "trusted") }, 5*time.Second)
	// start_resize_dragging is an IPC round trip after mousedown; let the
	// native resize begin while the button is still held.
	time.Sleep(400 * time.Millisecond)
	if err := osinput.Path(a.In, osinput.Left, p.X, p.Y, p.X+dx, p.Y+dy, 20, 30*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := a.In.Up(osinput.Left, p.X+dx, p.Y+dy); err != nil {
		t.Fatal(err)
	}
	if m, ok := a.ObsSeen(since, "main", "resize-handle.error", 500*time.Millisecond); ok {
		t.Fatalf("start_resize_dragging failed: %s", m)
	}
	var after Rect
	resized := func() bool {
		after = a.ContentRect("main")
		return math.Abs(after.W-before.W-dx) <= 10 && math.Abs(after.H-before.H-dy) <= 10 &&
			math.Abs(after.X-before.X) <= 2 && math.Abs(after.Y-before.Y) <= 2
	}
	deadline := time.Now().Add(5 * time.Second)
	for !resized() {
		if time.Now().After(deadline) {
			t.Fatalf("content went from %+v to %+v, want it %.0fx%.0f larger at the same origin", before, after, dx, dy)
		}
		time.Sleep(200 * time.Millisecond)
	}
	a.StayAlive(500 * time.Millisecond)
}

// TestStartResizeDraggingKeepsMinSize sets a minimum inner size with
// setMinSize, then drags the resize handle far inward: the content must stop
// at the minimum, as with the native resize, and never go below it.
func TestStartResizeDraggingKeepsMinSize(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	before := a.ContentRect("main")
	minW, minH := math.Round(before.W-120), math.Round(before.H-80)
	var set struct {
		Error string `json:"error"`
	}
	a.Page("main", "windowInvoke", map[string]any{"cmd": "set_min_size", "args": map[string]any{
		"value": map[string]any{"Logical": map[string]float64{"width": minW, "height": minH}},
	}}, &set)
	if set.Error != "" {
		t.Fatalf("set_min_size rejected: %s", set.Error)
	}
	p := a.Locate("main", "#resize-handle")
	since := a.Mark()
	if err := a.In.Move(p.X, p.Y); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := a.In.Down(osinput.Left, p.X, p.Y); err != nil {
		t.Fatal(err)
	}
	a.WaitObsSince(since, "main", "resize-handle.mousedown", func(m Msg) bool { return boolField(m, "trusted") }, 5*time.Second)
	time.Sleep(400 * time.Millisecond)
	const dx, dy = -400.0, -300.0
	if err := osinput.Path(a.In, osinput.Left, p.X, p.Y, p.X+dx, p.Y+dy, 20, 30*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := a.In.Up(osinput.Left, p.X+dx, p.Y+dy); err != nil {
		t.Fatal(err)
	}
	if m, ok := a.ObsSeen(since, "main", "resize-handle.error", 500*time.Millisecond); ok {
		t.Fatalf("start_resize_dragging failed: %s", m)
	}
	var after Rect
	atMin := func() bool {
		after = a.ContentRect("main")
		return math.Abs(after.W-minW) <= 4 && math.Abs(after.H-minH) <= 4
	}
	deadline := time.Now().Add(5 * time.Second)
	for !atMin() {
		if time.Now().After(deadline) {
			t.Fatalf("content went from %+v to %+v, want it to stop at the %.0fx%.0f minimum", before, after, minW, minH)
		}
		time.Sleep(200 * time.Millisecond)
	}
	a.StayAlive(500 * time.Millisecond)
}
