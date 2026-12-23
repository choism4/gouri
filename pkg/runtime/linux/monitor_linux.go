//go:build linux && (!android || !gouri_port)

package linux

import (
	"fmt"

	"github.com/choism4/gouri/pkg/core"
)

func monitorInfoFromGDKOnMain(l *nativeLibs, mon uintptr) (*core.MonitorInfo, bool) {
	if l == nil || mon == 0 || l.gdkMonitorGetGeometry == nil {
		return nil, false
	}
	var geom gdkRectangle
	l.gdkMonitorGetGeometry(mon, &geom)
	work := geom
	if l.gdkMonitorGetWorkarea != nil {
		l.gdkMonitorGetWorkarea(mon, &work)
	}
	scale := 1.0
	if l.gdkMonitorGetScaleFactor != nil {
		if sf := l.gdkMonitorGetScaleFactor(mon); sf > 0 {
			scale = float64(sf)
		}
	}
	var namePtr *string
	if l.gdkMonitorGetModel != nil {
		if name := cStringToGo(l.gdkMonitorGetModel(mon)); name != "" {
			namePtr = &name
		}
	}

	info := &core.MonitorInfo{
		Name: namePtr,
		Position: core.MonitorPosition{
			X: logicalToPhysical(int(geom.X), scale),
			Y: logicalToPhysical(int(geom.Y), scale),
		},
		Size: core.MonitorSize{
			Width:  logicalToPhysical(int(geom.Width), scale),
			Height: logicalToPhysical(int(geom.Height), scale),
		},
		WorkArea: core.MonitorWorkArea{
			Position: core.MonitorPosition{
				X: logicalToPhysical(int(work.X), scale),
				Y: logicalToPhysical(int(work.Y), scale),
			},
			Size: core.MonitorSize{
				Width:  logicalToPhysical(int(work.Width), scale),
				Height: logicalToPhysical(int(work.Height), scale),
			},
		},
		ScaleFactor: scale,
	}
	return info, true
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
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok || a.libs == nil || a.libs.gdkDisplayGetDefault == nil {
			return
		}
		disp := a.libs.gdkDisplayGetDefault()
		if disp == 0 {
			return
		}
		var mon uintptr
		if a.libs.gtkWidgetGetWindow != nil && a.libs.gdkDisplayGetMonitorAtWindow != nil {
			if gdkWin := a.libs.gtkWidgetGetWindow(gtkWin); gdkWin != 0 {
				mon = a.libs.gdkDisplayGetMonitorAtWindow(disp, gdkWin)
			}
		}
		if mon == 0 && a.libs.gdkDisplayGetPrimaryMonitor != nil {
			mon = a.libs.gdkDisplayGetPrimaryMonitor(disp)
		}
		if mon == 0 && a.libs.gdkDisplayGetMonitor != nil {
			mon = a.libs.gdkDisplayGetMonitor(disp, 0)
		}
		if info, ok := monitorInfoFromGDKOnMain(a.libs, mon); ok {
			out = info
		}
	})
	return out, nil
}

// PrimaryMonitor returns the primary GDK display monitor.
func (a *App) PrimaryMonitor() (*core.MonitorInfo, error) {
	if a == nil || a.libs == nil {
		return nil, nil
	}
	var out *core.MonitorInfo
	DispatchMainSync(func() {
		if a.libs.gdkDisplayGetDefault == nil {
			return
		}
		disp := a.libs.gdkDisplayGetDefault()
		if disp == 0 {
			return
		}
		var mon uintptr
		if a.libs.gdkDisplayGetPrimaryMonitor != nil {
			mon = a.libs.gdkDisplayGetPrimaryMonitor(disp)
		}
		if mon == 0 && a.libs.gdkDisplayGetMonitor != nil {
			mon = a.libs.gdkDisplayGetMonitor(disp, 0)
		}
		if info, ok := monitorInfoFromGDKOnMain(a.libs, mon); ok {
			out = info
		}
	})
	return out, nil
}

// AvailableMonitors returns metadata for all connected GDK display monitors.
func (a *App) AvailableMonitors() ([]core.MonitorInfo, error) {
	if a == nil || a.libs == nil {
		return nil, nil
	}
	var out []core.MonitorInfo
	DispatchMainSync(func() {
		if a.libs.gdkDisplayGetDefault == nil || a.libs.gdkDisplayGetNMonitors == nil || a.libs.gdkDisplayGetMonitor == nil {
			return
		}
		disp := a.libs.gdkDisplayGetDefault()
		if disp == 0 {
			return
		}
		n := int(a.libs.gdkDisplayGetNMonitors(disp))
		out = make([]core.MonitorInfo, 0, n)
		for i := 0; i < n; i++ {
			mon := a.libs.gdkDisplayGetMonitor(disp, int32(i))
			if info, ok := monitorInfoFromGDKOnMain(a.libs, mon); ok && info != nil {
				out = append(out, *info)
			}
		}
	})
	return out, nil
}

// MonitorFromPoint returns the display monitor containing the physical screen point (x, y).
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
