//go:build darwin && !ios

package darwin

import (
	"fmt"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
	taomacos "github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
	"github.com/choism4/gouri/pkg/core"
)

// monitorInfoOnMain is the Monitor that tauri-runtime-wry 2.12.5 makes from a monitor handle;
// the work area is from its monitor/macos.rs.
func monitorInfoOnMain(m taomacos.MonitorHandle) core.MonitorInfo {
	scale := m.ScaleFactor()
	position, size := m.Position(), m.Size()
	info := core.MonitorInfo{
		Position:    core.MonitorPosition{X: int(position.X), Y: int(position.Y)},
		Size:        core.MonitorSize{Width: int(size.Width), Height: int(size.Height)},
		ScaleFactor: scale,
	}
	if name, ok := m.Name(); ok {
		info.Name = &name
	}
	info.WorkArea = core.MonitorWorkArea{Position: info.Position, Size: info.Size}
	if screen := pureobjc.ID(m.NSScreen()); screen != 0 {
		defer objc.Release(screen)
		frame := objc.SendRect(screen, objc.Sel("frame"))
		visible := objc.SendRect(screen, objc.Sel("visibleFrame"))
		left := float64(position.X)/scale + visible.Origin.X - frame.Origin.X
		top := float64(position.Y)/scale + (frame.Origin.Y + frame.Size.Height) - (visible.Origin.Y + visible.Size.Height)
		info.WorkArea = core.MonitorWorkArea{
			Position: core.MonitorPosition{X: toPhysical(left, scale), Y: toPhysical(top, scale)},
			Size:     core.MonitorSize{Width: toPhysical(visible.Size.Width, scale), Height: toPhysical(visible.Size.Height, scale)},
		}
	}
	return info
}

// CurrentMonitor returns the physical monitor currently displaying the window matching label.
func (a *App) CurrentMonitor(label string) (*core.MonitorInfo, error) {
	if a == nil {
		return nil, fmt.Errorf("window %q not found", label)
	}
	w, err := a.resolveTargetWindow(nil, label)
	if err != nil {
		return nil, err
	}
	var out *core.MonitorInfo
	if err := w.onMainSync(func(_, _ pureobjc.ID) {
		if monitor, ok := w.tao.CurrentMonitor(); ok {
			info := monitorInfoOnMain(monitor.Inner().(taomacos.MonitorHandle))
			out = &info
		}
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// PrimaryMonitor returns the primary (menu-bar) display on macOS.
func (a *App) PrimaryMonitor() (*core.MonitorInfo, error) {
	monitors, err := monitorInfos(func() []taomacos.MonitorHandle {
		return []taomacos.MonitorHandle{taomacos.PrimaryMonitor()}
	})
	if err != nil {
		return nil, err
	}
	return &monitors[0], nil
}

// AvailableMonitors returns metadata for all connected displays on macOS.
func (a *App) AvailableMonitors() ([]core.MonitorInfo, error) {
	return monitorInfos(taomacos.AvailableMonitors)
}

func monitorInfos(monitors func() []taomacos.MonitorHandle) ([]core.MonitorInfo, error) {
	if err := objc.LoadFrameworks(); err != nil {
		return nil, err
	}
	out := []core.MonitorInfo{}
	objc.DispatchMainSync(func() {
		for _, m := range monitors() {
			out = append(out, monitorInfoOnMain(m))
		}
	})
	return out, nil
}

// MonitorFromPoint returns the display that contains the point, or nil. As in Tauri on macOS,
// x and y are logical coordinates, from the top left corner of the primary display.
func (a *App) MonitorFromPoint(x, y float64) (*core.MonitorInfo, error) {
	monitors, err := monitorInfos(func() []taomacos.MonitorHandle {
		if m, ok := taomacos.MonitorFromPoint(x, y); ok {
			return []taomacos.MonitorHandle{m}
		}
		return nil
	})
	if err != nil || len(monitors) == 0 {
		return nil, err
	}
	return &monitors[0], nil
}
