// Package desktopmonitor shares the monitor representation between
// command responses and native window handles. It keeps Tauri's versioned
// work area and takes an independent copy of the optional name.
package desktopmonitor

import "github.com/choism4/gouri/internal/port/tauri"

type Pixel interface {
	int8 | int16 | int32 | uint8 | uint16 | uint32 | float32 | float64
}

type PhysicalPosition[P Pixel] struct {
	X P `json:"x"`
	Y P `json:"y"`
}

type PhysicalSize[P Pixel] struct {
	Width  P `json:"width"`
	Height P `json:"height"`
}

type PhysicalRect[P, S Pixel] struct {
	Position PhysicalPosition[P] `json:"position"`
	Size     PhysicalSize[S]     `json:"size"`
}

type Monitor struct {
	Name        *string                      `json:"name"`
	Size        PhysicalSize[uint32]         `json:"size"`
	Position    PhysicalPosition[int32]      `json:"position"`
	WorkArea    *PhysicalRect[int32, uint32] `json:"workArea,omitempty"`
	ScaleFactor float64                      `json:"scaleFactor"`
}

// Snapshot converts the native monitor to a command result.
func Snapshot(m tauri.Monitor, workArea bool) Monitor {
	out := Monitor{Size: PhysicalSize[uint32]{Width: m.Size.Width, Height: m.Size.Height}, Position: PhysicalPosition[int32]{X: m.Position.X, Y: m.Position.Y}, ScaleFactor: m.ScaleFactor}
	if m.Name != nil {
		name := *m.Name
		out.Name = &name
	}
	if workArea {
		area := m.WorkArea
		out.WorkArea = &PhysicalRect[int32, uint32]{
			Position: PhysicalPosition[int32]{X: area.Position.X, Y: area.Position.Y},
			Size:     PhysicalSize[uint32]{Width: area.Size.Width, Height: area.Size.Height},
		}
	}
	return out
}

// Window uses the original dispatcher, including when a label is reused.
// Query the application only for the source core version.
type Window struct{ *tauri.Window }

func (w Window) snapshot(m *tauri.Monitor, err error) (*Monitor, error) {
	if err != nil || m == nil {
		return nil, err
	}
	out := Snapshot(*m, !w.AppHandle().CoreBefore(6))
	return &out, nil
}

func (w Window) CurrentMonitor() (*Monitor, error) { return w.snapshot(w.Window.CurrentMonitor()) }
func (w Window) PrimaryMonitor() (*Monitor, error) { return w.snapshot(w.Window.PrimaryMonitor()) }
func (w Window) MonitorFromPoint(x, y float64) (*Monitor, error) {
	return w.snapshot(w.Window.MonitorFromPoint(x, y))
}
func (w Window) AvailableMonitors() ([]Monitor, error) {
	ms, err := w.Window.AvailableMonitors()
	if err != nil {
		return nil, err
	}
	workArea := !w.AppHandle().CoreBefore(6)
	out := make([]Monitor, len(ms))
	for i, m := range ms {
		out[i] = Snapshot(m, workArea)
	}
	return out, nil
}
