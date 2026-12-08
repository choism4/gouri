package core

import "testing"

func TestMonitorAtFollowsTauri(t *testing.T) {
	ms := []Monitor{
		{Position: MonitorPos{X: 0, Y: 0}, Size: MonitorSize{Width: 1920, Height: 1080}},
		{Position: MonitorPos{X: 1920, Y: -200}, Size: MonitorSize{Width: 1280, Height: 1024}},
	}
	for _, c := range []struct {
		x, y float64
		want int
	}{
		{0, 0, 0}, {1919, 1079, 0}, {1919.6, 500, 1}, {1920, -200, 1}, {3199, 823, 1},
		{3200, 0, -1}, {100, 1080, -1}, {-1, 0, -1},
	} {
		if got := MonitorAt(ms, c.x, c.y); got != c.want {
			t.Errorf("MonitorAt(%v, %v) = %d, want %d", c.x, c.y, got, c.want)
		}
	}
}
