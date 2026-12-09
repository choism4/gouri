//go:build linux

package linux

import "testing"

func TestMonitorFromGeometryScalesToPhysical(t *testing.T) {
	m := monitorFromGeometry(nil, gdkRectangle{X: 1920, Y: 0, Width: 1280, Height: 720}, gdkRectangle{X: 1920, Y: 27, Width: 1280, Height: 693}, 2)
	if m.Position.X != 3840 || m.Position.Y != 0 || m.Size.Width != 2560 || m.Size.Height != 1440 {
		t.Fatalf("monitor = %+v, want position (3840,0) size 2560x1440", m)
	}
	if m.WorkArea.Position.Y != 54 || m.WorkArea.Size.Height != 1386 || m.ScaleFactor != 2 {
		t.Fatalf("work area = %+v scale %v, want y=54 height=1386 scale 2", m.WorkArea, m.ScaleFactor)
	}
}
