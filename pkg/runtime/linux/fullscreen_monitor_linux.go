//go:build linux

package linux

import (
	"errors"
	"fmt"
	"sync"

	"github.com/choism4/gouri/pkg/core"
)

var (
	fullscreenOnMonitorOnce      sync.Once
	gtkWindowFullscreenOnMonitor func(window, screen uintptr, monitor int32)
)

// SetWindowFullscreenOnMonitor implements
// plugin.WindowFullscreenOnMonitorController: the window goes fullscreen on
// the GdkMonitor containing the physical point (tao uses
// gtk_window_fullscreen_on_monitor for Fullscreen::Borderless(Some(m))).
// No monitor containing the point is not an error, as in Tauri.
func (a *App) SetWindowFullscreenOnMonitor(label string, x, y float64) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	fullscreenOnMonitorOnce.Do(func() {
		if r := a.libs.resolved; r != nil {
			bindOptional(&gtkWindowFullscreenOnMonitor, r.GTK, "gtk_window_fullscreen_on_monitor")
		}
	})
	if gtkWindowFullscreenOnMonitor == nil || a.libs.gtkWidgetGetScreen == nil {
		return errors.New("linux: gtk_window_fullscreen_on_monitor is unavailable")
	}
	return a.onMonitorsMain(func(s *monitorLibs, display uintptr) error {
		index := int32(-1)
		n := s.displayGetNMonitors(display)
		for i := int32(0); i < n; i++ {
			if m := s.describeOnMain(s.displayGetMonitor(display, i)); m != nil && core.MonitorAt([]core.Monitor{*m}, x, y) == 0 {
				index = i
				break
			}
		}
		if index < 0 {
			return nil
		}
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return ErrWindowClosed
		}
		screen := a.libs.gtkWidgetGetScreen(gtkWin)
		if screen == 0 {
			return errors.New("linux: window has no GdkScreen")
		}
		w.mu.Lock()
		w.fullscreen = true
		w.mu.Unlock()
		gtkWindowFullscreenOnMonitor(gtkWin, screen, index)
		return nil
	})
}
