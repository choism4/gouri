//go:build linux

package linux

import (
	"math"
	"testing"
	"unsafe"
)

func TestGdkGeometryLayout(t *testing.T) {
	// GdkGeometry: eight gint, two gdouble, one GdkGravity (padded to 8).
	if got := unsafe.Sizeof(gdkGeometry{}); got != 56 {
		t.Fatalf("sizeof(gdkGeometry) = %d, want 56", got)
	}
	if got := unsafe.Offsetof(gdkGeometry{}.minAspect); got != 32 {
		t.Fatalf("offsetof(min_aspect) = %d, want 32", got)
	}
}

func TestMaxSizeHintsLeaveUnsetAxisUnbounded(t *testing.T) {
	g := maxSizeHints(800, 0)
	if g.maxWidth != 800 || g.maxHeight != math.MaxInt32 {
		t.Fatalf("maxSizeHints(800, 0) = (%d, %d), want (800, MaxInt32)", g.maxWidth, g.maxHeight)
	}
}
