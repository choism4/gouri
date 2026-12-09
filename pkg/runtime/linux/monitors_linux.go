//go:build linux

package linux

import (
	"errors"
	"fmt"
	"math"
	"sync"

	"github.com/choism4/gouri/pkg/core"
)

// monitorLibs holds the GDK 3.22 monitor symbols, bound lazily.
type monitorLibs struct {
	displayGetNMonitors      func(display uintptr) int32
	displayGetMonitor        func(display uintptr, n int32) uintptr
	displayGetPrimaryMonitor func(display uintptr) uintptr
	displayGetMonitorAtPoint func(display uintptr, x, y int32) uintptr
	displayGetMonitorAtWin   func(display, window uintptr) uintptr
	monitorGetGeometry       func(monitor uintptr, rect *gdkRectangle)
	monitorGetWorkarea       func(monitor uintptr, rect *gdkRectangle)
	monitorGetScaleFactor    func(monitor uintptr) int32
	monitorGetModel          func(monitor uintptr) *byte
}

var (
	monitorOnce sync.Once
	monitorSyms monitorLibs
)

func (l *nativeLibs) monitors() (*monitorLibs, error) {
	monitorOnce.Do(func() {
		r := l.resolved
		if r == nil {
			return
		}
		bindOptional(&monitorSyms.displayGetNMonitors, r.GDK, "gdk_display_get_n_monitors")
		bindOptional(&monitorSyms.displayGetMonitor, r.GDK, "gdk_display_get_monitor")
		bindOptional(&monitorSyms.displayGetPrimaryMonitor, r.GDK, "gdk_display_get_primary_monitor")
		bindOptional(&monitorSyms.displayGetMonitorAtPoint, r.GDK, "gdk_display_get_monitor_at_point")
		bindOptional(&monitorSyms.displayGetMonitorAtWin, r.GDK, "gdk_display_get_monitor_at_window")
		bindOptional(&monitorSyms.monitorGetGeometry, r.GDK, "gdk_monitor_get_geometry")
		bindOptional(&monitorSyms.monitorGetWorkarea, r.GDK, "gdk_monitor_get_workarea")
		bindOptional(&monitorSyms.monitorGetScaleFactor, r.GDK, "gdk_monitor_get_scale_factor")
		bindOptional(&monitorSyms.monitorGetModel, r.GDK, "gdk_monitor_get_model")
	})
	s := &monitorSyms
	if s.displayGetNMonitors == nil || s.displayGetMonitor == nil || s.monitorGetGeometry == nil ||
		s.monitorGetWorkarea == nil || s.monitorGetScaleFactor == nil || l.gdkDisplayGetDefault == nil {
		return nil, errors.New("linux: GDK 3.22 monitor API is unavailable")
	}
	return s, nil
}

// monitorFromGeometry builds Tauri's Monitor from GdkMonitor geometry, which
// is in logical (application) pixels: tao scales position and size, and
// tauri-runtime-wry the work area, by the monitor's scale factor.
func monitorFromGeometry(name *string, geometry, workarea gdkRectangle, scale int32) core.Monitor {
	s := float64(scale)
	if s <= 0 {
		s = 1
	}
	phys := func(v int32) float64 { return math.Round(float64(v) * s) }
	return core.Monitor{
		Name:     name,
		Position: core.MonitorPos{X: int32(phys(geometry.X)), Y: int32(phys(geometry.Y))},
		Size:     core.MonitorSize{Width: uint32(phys(geometry.Width)), Height: uint32(phys(geometry.Height))},
		WorkArea: core.MonitorRect{
			Position: core.MonitorPos{X: int32(phys(workarea.X)), Y: int32(phys(workarea.Y))},
			Size:     core.MonitorSize{Width: uint32(phys(workarea.Width)), Height: uint32(phys(workarea.Height))},
		},
		ScaleFactor: s,
	}
}

// describeOnMain reads a GdkMonitor. Main thread.
func (s *monitorLibs) describeOnMain(mon uintptr) *core.Monitor {
	if mon == 0 {
		return nil
	}
	var geo, work gdkRectangle
	s.monitorGetGeometry(mon, &geo)
	s.monitorGetWorkarea(mon, &work)
	var name *string
	if s.monitorGetModel != nil {
		if p := s.monitorGetModel(mon); p != nil {
			n := cStringToGo(p)
			name = &n
		}
	}
	m := monitorFromGeometry(name, geo, work, s.monitorGetScaleFactor(mon))
	return &m
}

// onMonitorsMain runs fn on the GTK main thread with the default display.
func (a *App) onMonitorsMain(fn func(s *monitorLibs, display uintptr) error) error {
	s, err := a.libs.monitors()
	if err != nil {
		return err
	}
	err = errors.New("linux: no default GdkDisplay")
	DispatchMainSync(func() {
		display := a.libs.gdkDisplayGetDefault()
		if display == 0 {
			return
		}
		err = fn(s, display)
	})
	return err
}

// AvailableMonitors implements plugin.MonitorController.
func (a *App) AvailableMonitors() ([]core.Monitor, error) {
	var out []core.Monitor
	err := a.onMonitorsMain(func(s *monitorLibs, display uintptr) error {
		n := s.displayGetNMonitors(display)
		for i := int32(0); i < n; i++ {
			if m := s.describeOnMain(s.displayGetMonitor(display, i)); m != nil {
				out = append(out, *m)
			}
		}
		return nil
	})
	return out, err
}

// PrimaryMonitor implements plugin.MonitorController. Like tao it is null when
// the display names no primary monitor (common on Wayland).
func (a *App) PrimaryMonitor() (*core.Monitor, error) {
	var m *core.Monitor
	err := a.onMonitorsMain(func(s *monitorLibs, display uintptr) error {
		if s.displayGetPrimaryMonitor == nil {
			return errors.New("linux: gdk_display_get_primary_monitor is unavailable")
		}
		m = s.describeOnMain(s.displayGetPrimaryMonitor(display))
		return nil
	})
	return m, err
}

// MonitorFromPoint implements plugin.MonitorController
// (gdk_display_get_monitor_at_point, as tao).
func (a *App) MonitorFromPoint(x, y float64) (*core.Monitor, error) {
	if x < math.MinInt32 || x > math.MaxInt32 || y < math.MinInt32 || y > math.MaxInt32 {
		return nil, nil
	}
	var m *core.Monitor
	err := a.onMonitorsMain(func(s *monitorLibs, display uintptr) error {
		if s.displayGetMonitorAtPoint == nil {
			return errors.New("linux: gdk_display_get_monitor_at_point is unavailable")
		}
		m = s.describeOnMain(s.displayGetMonitorAtPoint(display, int32(x), int32(y)))
		return nil
	})
	return m, err
}

// CurrentMonitor implements plugin.MonitorController: the monitor showing the
// window, or the primary monitor while the window has no GdkWindow (tao).
func (a *App) CurrentMonitor(label string) (*core.Monitor, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return nil, fmt.Errorf("window %q not found", label)
	}
	var m *core.Monitor
	err := a.onMonitorsMain(func(s *monitorLibs, display uintptr) error {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return ErrWindowClosed
		}
		if w.libs.gtkWidgetGetWindow != nil && s.displayGetMonitorAtWin != nil {
			if gdkWin := w.libs.gtkWidgetGetWindow(gtkWin); gdkWin != 0 {
				if m = s.describeOnMain(s.displayGetMonitorAtWin(display, gdkWin)); m != nil {
					return nil
				}
			}
		}
		if s.displayGetPrimaryMonitor != nil {
			m = s.describeOnMain(s.displayGetPrimaryMonitor(display))
		}
		return nil
	})
	return m, err
}
