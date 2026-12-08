//go:build darwin

package darwin

import (
	"fmt"
	"log/slog"
	"time"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

// SetWindowFullscreenOnMonitor implements
// plugin.WindowFullscreenOnMonitorController. As tao does for
// Fullscreen::Borderless(Some(monitor)), the window first moves to the
// target screen (toggleFullScreen: always uses the window's current screen)
// and then enters native fullscreen. A window already fullscreen on another
// screen leaves fullscreen first and re-enters on the target once the exit
// transition has finished. No monitor containing the point is not an error,
// as in Tauri.
func (a *App) SetWindowFullscreenOnMonitor(label string, x, y float64) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	var (
		found, onTarget, fullscreen bool
		target                      objc.NSRect
		screensErr                  error
	)
	err := w.onMainSync(func(nsWin, _ pureobjc.ID) {
		screens, err := screensOnMain()
		if err != nil {
			screensErr = err
			return
		}
		monitors := make([]core.Monitor, len(screens))
		ph := screens[0].frame.Size.Height
		for i, s := range screens {
			monitors[i] = monitorFromScreen(s, ph, nil)
		}
		i := core.MonitorAt(monitors, x, y)
		if i < 0 {
			return
		}
		found, target = true, screens[i].frame
		cur := nsWin.Send(objc.Sel("screen"))
		onTarget = cur != 0 && screenInfoOnMain(cur).displayID == screens[i].displayID
		fullscreen = objc.SendUintptr(nsWin, objc.Sel("styleMask"))&nsWindowStyleMaskFullScreen != 0
		if !fullscreen {
			if !onTarget {
				moveToScreenOnMain(nsWin, target)
			}
			w.setFullscreenOnMain(nsWin, true)
		}
	})
	if err != nil || screensErr != nil || !found || !fullscreen || onTarget {
		if err == nil {
			err = screensErr
		}
		return err
	}
	// Fullscreen on another screen: leave, then move and enter after the exit
	// transition, without blocking the caller for the animation.
	settled := w.fsSettled.Load()
	if err := w.SetFullscreen(false); err != nil {
		return err
	}
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for w.fsSettled.Load() == settled {
			if time.Now().After(deadline) {
				slog.Warn("set_fullscreen_on_monitor: leaving fullscreen did not finish", "window", label)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		if err := w.onMainSync(func(nsWin, _ pureobjc.ID) {
			moveToScreenOnMain(nsWin, target)
			w.setFullscreenOnMain(nsWin, true)
		}); err != nil {
			slog.Warn("set_fullscreen_on_monitor: re-entering fullscreen failed", "window", label, "error", err)
		}
	}()
	return nil
}

// moveToScreenOnMain puts the window's top-left corner at the top-left of
// screen frame (AppKit coordinates, y up), as tao does before fullscreen.
func moveToScreenOnMain(nsWin pureobjc.ID, frame objc.NSRect) {
	nsWin.Send(objc.Sel("setFrameTopLeftPoint:"), objc.NSPoint{X: frame.Origin.X, Y: frame.Origin.Y + frame.Size.Height})
}
