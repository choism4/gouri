//go:build darwin && !ios

package darwin

import "testing"

// tao's macOS cursor_position flips +[NSEvent mouseLocation] against the
// primary display height and scales by the primary scale factor.
func TestCursorToPhysicalFlipsAndScales(t *testing.T) {
	cases := []struct {
		px, py, h, scale float64
		wantX, wantY     float64
	}{
		{px: 100, py: 800, h: 900, scale: 2, wantX: 200, wantY: 200},
		{px: 0, py: 900, h: 900, scale: 1, wantX: 0, wantY: 0},
		{px: 10.25, py: 0, h: 1080, scale: 1.5, wantX: 15.375, wantY: 1620},
		{px: -50, py: 1200, h: 900, scale: 0, wantX: -50, wantY: -300},
	}
	for _, c := range cases {
		x, y := cursorToPhysical(c.px, c.py, c.h, c.scale)
		if x != c.wantX || y != c.wantY {
			t.Errorf("cursorToPhysical(%v, %v, h=%v, scale=%v) = (%v, %v), want (%v, %v)", c.px, c.py, c.h, c.scale, x, y, c.wantX, c.wantY)
		}
	}
}
