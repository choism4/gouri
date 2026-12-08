package core

import "math"

// Monitor describes a display the way Tauri's Monitor does: position, size
// and work area in physical pixels, with the top-left of the primary display
// as the origin.
type Monitor struct {
	// Name is the human-readable monitor name, or nil when the platform has none.
	Name        *string     `json:"name"`
	Size        MonitorSize `json:"size"`
	Position    MonitorPos  `json:"position"`
	WorkArea    MonitorRect `json:"workArea"`
	ScaleFactor float64     `json:"scaleFactor"`
}

// MonitorSize is a physical size.
type MonitorSize struct {
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}

// MonitorPos is a physical position.
type MonitorPos struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

// MonitorRect is a physical rectangle.
type MonitorRect struct {
	Position MonitorPos  `json:"position"`
	Size     MonitorSize `json:"size"`
}

// MonitorAt returns the index in monitors of the monitor containing the
// physical point (x, y), or -1, with tauri-runtime-wry's rule
// (find_monitor_for_position): the point is rounded to whole pixels and a
// monitor contains its top and left edges but not its bottom and right.
func MonitorAt(monitors []Monitor, x, y float64) int {
	px, py := int64(math.Round(x)), int64(math.Round(y))
	for i, m := range monitors {
		mx, my := int64(m.Position.X), int64(m.Position.Y)
		if mx <= px && px < mx+int64(m.Size.Width) && my <= py && py < my+int64(m.Size.Height) {
			return i
		}
	}
	return -1
}
