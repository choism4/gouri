//go:build gate4

package gate4

import (
	"encoding/json"
	"runtime"
	"testing"
	"time"
)

type gate4Monitor struct {
	Name     *string `json:"name"`
	Size     struct{ Width, Height float64 }
	Position struct{ X, Y float64 }
	WorkArea struct {
		Position struct{ X, Y float64 }
		Size     struct{ Width, Height float64 }
	} `json:"workArea"`
	ScaleFactor float64 `json:"scaleFactor"`
}

func (m gate4Monitor) contains(x, y float64) bool {
	return x >= m.Position.X && x < m.Position.X+m.Size.Width && y >= m.Position.Y && y < m.Position.Y+m.Size.Height
}

// TestMonitorsDescribeTheRealDisplays checks availableMonitors, primaryMonitor,
// currentMonitor and monitorFromPoint against the native window: the
// window's physical position must lie on its current monitor, the primary
// monitor must be among the available ones, and the primary monitor's centre
// must map back to it (in physical pixels on Windows, logical on macOS and
// Linux, as tao takes them).
func TestMonitorsDescribeTheRealDisplays(t *testing.T) {
	a := LaunchWithoutInput(t)
	invoke := func(cmd string, args any, v any) {
		t.Helper()
		var out struct {
			Value json.RawMessage `json:"value"`
			Error string          `json:"error"`
		}
		a.Page("main", "windowInvoke", map[string]any{"cmd": cmd, "args": args}, &out)
		if out.Error != "" {
			t.Fatalf("%s rejected: %s", cmd, out.Error)
		}
		if err := json.Unmarshal(out.Value, v); err != nil {
			t.Fatalf("%s returned %s: %v", cmd, out.Value, err)
		}
	}

	var all []gate4Monitor
	invoke("available_monitors", nil, &all)
	if len(all) == 0 {
		t.Fatal("available_monitors returned no monitors")
	}
	var primary *gate4Monitor
	invoke("primary_monitor", nil, &primary)
	if runtime.GOOS != "linux" && primary == nil {
		t.Fatal("primary_monitor is null")
	}
	for _, m := range all {
		if m.Size.Width <= 0 || m.Size.Height <= 0 || m.ScaleFactor <= 0 {
			t.Fatalf("monitor %+v has no size or scale", m)
		}
		if m.WorkArea.Size.Width <= 0 || m.WorkArea.Size.Width > m.Size.Width || m.WorkArea.Size.Height > m.Size.Height {
			t.Fatalf("monitor %+v work area is not inside the monitor", m)
		}
	}
	if primary != nil {
		found := false
		for _, m := range all {
			found = found || (m.Position == primary.Position && m.Size == primary.Size)
		}
		if !found {
			t.Fatalf("primary monitor %+v is not among available monitors %+v", *primary, all)
		}
		cx := primary.Position.X + primary.Size.Width/2
		cy := primary.Position.Y + primary.Size.Height/2
		if runtime.GOOS != "windows" {
			cx, cy = cx/primary.ScaleFactor, cy/primary.ScaleFactor
		}
		var at *gate4Monitor
		invoke("monitor_from_point", map[string]float64{"x": cx, "y": cy}, &at)
		if at == nil || at.Position != primary.Position || at.Size != primary.Size {
			t.Fatalf("monitor_from_point(primary centre %v,%v) = %+v, want the primary monitor %+v", cx, cy, at, *primary)
		}
	}

	var current *gate4Monitor
	invoke("current_monitor", nil, &current)
	if current == nil {
		t.Fatal("current_monitor is null for a visible window")
	}
	var pos struct{ X, Y float64 }
	invoke("inner_position", nil, &pos)
	var size struct{ Width, Height float64 }
	invoke("inner_size", nil, &size)
	if !current.contains(pos.X+size.Width/2, pos.Y+size.Height/2) {
		t.Fatalf("window centre (%v,%v) is not on its current monitor %+v", pos.X+size.Width/2, pos.Y+size.Height/2, *current)
	}
	a.AssertAlive()
}

// TestSetFullscreenOnMonitorUsesThatMonitor sends setFullscreenOnMonitor
// with a monitor's position, as @tauri-apps/api does, and requires the
// window to become fullscreen on that monitor (currentMonitor and the
// native outer position agree). A point on no monitor must change nothing.
func TestSetFullscreenOnMonitorUsesThatMonitor(t *testing.T) {
	a := LaunchWithoutInput(t)
	invoke := func(cmd string, args any, v any) {
		t.Helper()
		var out struct {
			Value json.RawMessage `json:"value"`
			Error string          `json:"error"`
		}
		a.Page("main", "windowInvoke", map[string]any{"cmd": cmd, "args": args}, &out)
		if out.Error != "" {
			t.Fatalf("%s rejected: %s", cmd, out.Error)
		}
		if v != nil {
			if err := json.Unmarshal(out.Value, v); err != nil {
				t.Fatalf("%s returned %s: %v", cmd, out.Value, err)
			}
		}
	}
	var all []gate4Monitor
	invoke("available_monitors", nil, &all)
	if len(all) == 0 {
		t.Fatal("availableMonitors() is empty")
	}
	target := all[len(all)-1]

	far := map[string]float64{"x": -1e7, "y": -1e7}
	invoke("set_fullscreen_on_monitor", map[string]any{"value": far}, nil)
	a.StayAlive(500 * time.Millisecond)
	if a.Geometry("main").Fullscreen {
		t.Fatal("a point on no monitor made the window fullscreen")
	}

	invoke("set_fullscreen_on_monitor", map[string]any{"value": map[string]float64{"x": target.Position.X, "y": target.Position.Y}}, nil)
	Eventually(t, 10*time.Second, "fullscreen on the target monitor", func() bool {
		if !a.Geometry("main").Fullscreen {
			return false
		}
		var cur *gate4Monitor
		invoke("current_monitor", nil, &cur)
		return cur != nil && cur.Position == target.Position && cur.Size == target.Size
	})
	time.Sleep(1500 * time.Millisecond) // let a fullscreen transition settle
	a.MustCall("main", "fullscreen", map[string]bool{"on": false})
	Eventually(t, 10*time.Second, "fullscreen off", func() bool { return !a.Geometry("main").Fullscreen })
	a.AssertAlive()
}
