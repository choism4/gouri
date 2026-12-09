package core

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
