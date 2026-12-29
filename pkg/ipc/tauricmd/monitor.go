package tauricmd

import (
	"context"
	"errors"

	"github.com/choism4/gouri/internal/desktopmonitor"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/ipc"
)

// Rect is the rectangle returned by tauri::Rect. Each dimension group
// can use a different coordinate system.
type Rect struct {
	Position Position `json:"position"`
	Size     Size     `json:"size"`
}

// DefaultRect returns the empty logical rectangle at the origin.
func DefaultRect() Rect {
	return Rect{Position: Position{Logical: &LogicalPosition[float64]{}}, Size: Size{Logical: &LogicalSize[float64]{}}}
}

// PhysicalRect and LogicalRect keep the position and size pixel types
// independent, as in tauri_runtime::dpi.
type PhysicalRect[P, S Pixel] = desktopmonitor.PhysicalRect[P, S]

type LogicalRect[P, S Pixel] struct {
	Position LogicalPosition[P] `json:"position"`
	Size     LogicalSize[S]     `json:"size"`
}

// Monitor is a tauri::Monitor result. A missing name is null. Projects
// locked to Tauri before 2.6 omit the work area altogether.
type Monitor = desktopmonitor.Monitor

// The application dispatcher returns runtime monitors. Use the same wire
// type as commands that query a window. A lookup may have no result.
func appMonitor(app *tauri.AppHandle, m *rt.Monitor, err error) (*Monitor, error) {
	if err != nil || m == nil {
		return nil, err
	}
	result := desktopmonitor.Snapshot(tauri.MonitorFromRuntime(*m), !app.CoreBefore(6))
	return &result, nil
}

// PrimaryMonitorFor queries an application without requiring an active window.
func PrimaryMonitorFor(source interface{ TauriHandle() any }) (*Monitor, error) {
	app := nativeApp(source)
	if app == nil {
		return nil, errors.New("monitor: no running app")
	}
	m, err := app.PrimaryMonitor()
	return appMonitor(app, m, err)
}

// MonitorFromPointFor queries a point in physical screen coordinates.
func MonitorFromPointFor(source interface{ TauriHandle() any }, x, y float64) (*Monitor, error) {
	app := nativeApp(source)
	if app == nil {
		return nil, errors.New("monitor: no running app")
	}
	m, err := app.MonitorFromPoint(x, y)
	return appMonitor(app, m, err)
}

// AvailableMonitorsFor preserves the native order, including an empty list.
func AvailableMonitorsFor(source interface{ TauriHandle() any }) ([]Monitor, error) {
	app := nativeApp(source)
	if app == nil {
		return nil, errors.New("monitor: no running app")
	}
	displays, err := app.AvailableMonitors()
	if err != nil {
		return nil, err
	}
	workArea := !app.CoreBefore(6)
	out := make([]Monitor, len(displays))
	for i, m := range displays {
		out[i] = desktopmonitor.Snapshot(tauri.MonitorFromRuntime(m), workArea)
	}
	return out, nil
}

func commandWindow(ctx context.Context) (*tauri.Window, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if doc, ok := ipc.ChannelSenderFromContext(ctx).(interface {
		CommandWindow() (*tauri.Window, error)
	}); ok {
		return doc.CommandWindow()
	}
	return nil, errors.New("command has no window")
}

// CurrentMonitor looks up the monitor containing the calling webview's
// window. A successful lookup can return nil, matching Option<Monitor>.
func CurrentMonitor(ctx context.Context) (*Monitor, error) {
	w, err := commandWindow(ctx)
	if err != nil {
		return nil, err
	}
	return desktopmonitor.Window{Window: w}.CurrentMonitor()
}

// PrimaryMonitor returns the primary monitor, if the platform reports one.
func PrimaryMonitor(ctx context.Context) (*Monitor, error) {
	w, err := commandWindow(ctx)
	if err != nil {
		return nil, err
	}
	return desktopmonitor.Window{Window: w}.PrimaryMonitor()
}

// MonitorFromPoint asks the calling window's native dispatcher about a
// point in physical screen coordinates.
func MonitorFromPoint(ctx context.Context, x, y float64) (*Monitor, error) {
	w, err := commandWindow(ctx)
	if err != nil {
		return nil, err
	}
	return desktopmonitor.Window{Window: w}.MonitorFromPoint(x, y)
}

// AvailableMonitors returns the platform's monitors in native order.
func AvailableMonitors(ctx context.Context) ([]Monitor, error) {
	w, err := commandWindow(ctx)
	if err != nil {
		return nil, err
	}
	return desktopmonitor.Window{Window: w}.AvailableMonitors()
}
