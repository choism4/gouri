//go:build darwin

package darwin

import (
	"testing"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

func TestResizedFrameMovesOnlyTheDraggedEdges(t *testing.T) {
	frame := objc.NSMakeRect(100, 100, 400, 300) // AppKit: y up
	minSize := objc.NSSize{Width: 200, Height: 150}
	maxSize := objc.NSSize{Width: 1000, Height: 1000}
	cases := []struct {
		dir    string
		dx, dy float64
		want   objc.NSRect
	}{
		// Pointer moves right and down (dy < 0 in AppKit).
		{"SouthEast", 50, -40, objc.NSMakeRect(100, 60, 450, 340)},
		{"East", 50, -40, objc.NSMakeRect(100, 100, 450, 300)},
		{"North", 50, 30, objc.NSMakeRect(100, 100, 400, 330)},
		{"NorthWest", -20, 30, objc.NSMakeRect(80, 100, 420, 330)},
		{"SouthWest", 20, -10, objc.NSMakeRect(120, 90, 380, 310)},
		// Clamped at the minimum, keeping the opposite edges put.
		{"West", 300, 0, objc.NSMakeRect(300, 100, 200, 300)},
		{"South", 0, 500, objc.NSMakeRect(100, 250, 400, 150)},
	}
	for _, c := range cases {
		e, ok := resizeEdgesFor(c.dir)
		if !ok {
			t.Fatalf("resizeEdgesFor(%q) failed", c.dir)
		}
		if got := resizedFrame(frame, e, c.dx, c.dy, minSize, maxSize); got != c.want {
			t.Fatalf("%s by (%v,%v) = %+v, want %+v", c.dir, c.dx, c.dy, got, c.want)
		}
	}
	if _, ok := resizeEdgesFor("Up"); ok {
		t.Fatal("resizeEdgesFor accepted an unknown direction")
	}
}
