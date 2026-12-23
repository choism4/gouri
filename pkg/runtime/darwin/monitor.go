//go:build darwin && !ios

package darwin

import (
	"fmt"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func monitorInfoFromScreenOnMain(screen pureobjc.ID) core.MonitorInfo {
	frame := objc.SendRect(screen, objc.Sel("frame"))
	visible := objc.SendRect(screen, objc.Sel("visibleFrame"))
	scale := objc.SendFloat64(screen, objc.Sel("backingScaleFactor"))
	if scale <= 0 {
		scale = 1.0
	}

	var namePtr *string
	if sel := objc.Sel("localizedName"); objc.RespondsToSelector(screen, sel) {
		if n := objc.GoString(screen.Send(sel)); n != "" {
			namePtr = &n
		}
	}

	return core.MonitorInfo{
		Name: namePtr,
		Position: core.MonitorPosition{
			X: toPhysical(frame.Origin.X, scale),
			Y: toPhysical(topLeftYOnMain(frame), scale),
		},
		Size: core.MonitorSize{
			Width:  toPhysical(frame.Size.Width, scale),
			Height: toPhysical(frame.Size.Height, scale),
		},
		WorkArea: core.MonitorWorkArea{
			Position: core.MonitorPosition{
				X: toPhysical(visible.Origin.X, scale),
				Y: toPhysical(topLeftYOnMain(visible), scale),
			},
			Size: core.MonitorSize{
				Width:  toPhysical(visible.Size.Width, scale),
				Height: toPhysical(visible.Size.Height, scale),
			},
		},
		ScaleFactor: scale,
	}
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
	if err := w.onMainSync(func(nsWin, _ pureobjc.ID) {
		screen := nsWin.Send(objc.Sel("screen"))
		if screen == 0 {
			screen = pureobjc.ID(objc.Class("NSScreen")).Send(objc.Sel("mainScreen"))
		}
		if screen != 0 {
			info := monitorInfoFromScreenOnMain(screen)
			out = &info
		}
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// PrimaryMonitor returns the primary (menu-bar) display on macOS.
func (a *App) PrimaryMonitor() (*core.MonitorInfo, error) {
	var out *core.MonitorInfo
	objc.DispatchMainSync(func() {
		screens := pureobjc.ID(objc.Class("NSScreen")).Send(objc.Sel("screens"))
		if screens == 0 || objc.SendUintptr(screens, objc.Sel("count")) == 0 {
			return
		}
		primary := screens.Send(objc.Sel("objectAtIndex:"), uintptr(0))
		if primary != 0 {
			info := monitorInfoFromScreenOnMain(primary)
			out = &info
		}
	})
	return out, nil
}

// AvailableMonitors returns metadata for all connected displays on macOS.
func (a *App) AvailableMonitors() ([]core.MonitorInfo, error) {
	var out []core.MonitorInfo
	objc.DispatchMainSync(func() {
		screens := pureobjc.ID(objc.Class("NSScreen")).Send(objc.Sel("screens"))
		if screens == 0 {
			return
		}
		count := objc.SendUintptr(screens, objc.Sel("count"))
		out = make([]core.MonitorInfo, 0, int(count))
		objAtSel := objc.Sel("objectAtIndex:")
		for i := uintptr(0); i < count; i++ {
			if screen := screens.Send(objAtSel, i); screen != 0 {
				out = append(out, monitorInfoFromScreenOnMain(screen))
			}
		}
	})
	return out, nil
}

// MonitorFromPoint returns the display containing the physical screen point (x, y).
func (a *App) MonitorFromPoint(x, y float64) (*core.MonitorInfo, error) {
	monitors, err := a.AvailableMonitors()
	if err != nil {
		return nil, err
	}
	for i := range monitors {
		m := monitors[i]
		left := float64(m.Position.X)
		top := float64(m.Position.Y)
		right := left + float64(m.Size.Width)
		bottom := top + float64(m.Size.Height)
		if x >= left && x < right && y >= top && y < bottom {
			cp := m
			return &cp, nil
		}
	}
	return nil, nil
}
