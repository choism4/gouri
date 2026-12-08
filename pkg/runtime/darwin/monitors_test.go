//go:build darwin

package darwin

import (
	"testing"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

func TestMonitorFromScreenUsesTopLeftPhysicalPixels(t *testing.T) {
	// A 1440x900 point primary display at scale 2 with a 25pt menu bar and a
	// 70pt Dock, and a 1920x1080 secondary display at scale 1 above-right of it.
	primary := screenInfo{
		frame:   objc.NSRect{Size: objc.NSSize{Width: 1440, Height: 900}},
		visible: objc.NSRect{Origin: objc.NSPoint{X: 0, Y: 70}, Size: objc.NSSize{Width: 1440, Height: 805}},
		scale:   2,
	}
	m := monitorFromScreen(primary, 900, nil)
	if m.Position.X != 0 || m.Position.Y != 0 || m.Size.Width != 2880 || m.Size.Height != 1800 {
		t.Fatalf("primary = %+v, want origin 0,0 size 2880x1800", m)
	}
	if m.WorkArea.Position.Y != 50 || m.WorkArea.Size.Height != 1610 || m.WorkArea.Size.Width != 2880 {
		t.Fatalf("primary work area = %+v, want y=50 (menu bar) height=1610", m.WorkArea)
	}
	if m.ScaleFactor != 2 {
		t.Fatalf("scale = %v", m.ScaleFactor)
	}

	secondary := screenInfo{
		frame:   objc.NSRect{Origin: objc.NSPoint{X: 1440, Y: 900}, Size: objc.NSSize{Width: 1920, Height: 1080}},
		visible: objc.NSRect{Origin: objc.NSPoint{X: 1440, Y: 900}, Size: objc.NSSize{Width: 1920, Height: 1080}},
		scale:   1,
	}
	s := monitorFromScreen(secondary, 900, nil)
	if s.Position.X != 1440 || s.Position.Y != -1080 {
		t.Fatalf("secondary position = %+v, want (1440, -1080)", s.Position)
	}
	if !secondary.containsPoint(900, 1500, -10) || secondary.containsPoint(900, 1500, 10) {
		t.Fatalf("containsPoint does not match the secondary display's top-left bounds")
	}
}
