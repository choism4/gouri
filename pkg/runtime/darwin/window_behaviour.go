//go:build darwin && !ios

package darwin

import (
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

// Window flag names of plugin.WindowFlagsController handled here.
const (
	windowFlagEnabled                = "enabled"
	windowFlagFocusable              = "focusable"
	windowFlagAlwaysOnBottom         = "alwaysOnBottom"
	windowFlagIgnoreCursorEvents     = "ignoreCursorEvents"
	windowFlagContentProtected       = "contentProtected"
	windowFlagSkipTaskbar            = "skipTaskbar"
	windowFlagVisibleOnAllWorkspaces = "visibleOnAllWorkspaces"
)

// setBehaviourFlagOnMain applies a behaviour flag the way tao and Tauri do on
// macOS. Main thread.
func (w *Window) setBehaviourFlagOnMain(nsWin pureobjc.ID, flag string, value bool) {
	switch flag {
	case windowFlagEnabled:
		// Tauri (after Electron) disables a window by attaching an empty
		// half-transparent sheet, which blocks input to it.
		if !value {
			if nsWin.Send(objc.Sel("attachedSheet")) != 0 {
				return
			}
			frame := objc.SendRect(nsWin, objc.Sel("frame"))
			sheet := pureobjc.ID(objc.Class("NSWindow")).Send(objc.Sel("alloc")).Send(
				objc.Sel("initWithContentRect:styleMask:backing:defer:"),
				frame, nsWindowStyleMaskTitled, nsBackingStoreBuffered, false)
			if sheet == 0 {
				return
			}
			objc.SendVoidWithFloat64(sheet, objc.Sel("setAlphaValue:"), 0.5)
			nsWin.Send(objc.Sel("beginSheet:completionHandler:"), sheet, pureobjc.ID(0))
			return
		}
		if sheet := nsWin.Send(objc.Sel("attachedSheet")); sheet != 0 {
			nsWin.Send(objc.Sel("endSheet:"), sheet)
			// The sheet was alloc'ed above with releasedWhenClosed set, so
			// close releases it.
			sheet.Send(objc.Sel("close"))
		}
	case windowFlagFocusable:
		w.tao.SetFocusable(value)
	case windowFlagAlwaysOnBottom:
		w.tao.SetAlwaysOnBottom(value)
	case windowFlagIgnoreCursorEvents:
		if err := w.tao.SetIgnoreCursorEvents(value); err != nil {
			w.app.Logger().Warn("window_ignore_cursor_events_failed", "window", w.id, "error", err.Error())
		}
	case windowFlagContentProtected:
		w.tao.SetContentProtection(value)
	case windowFlagSkipTaskbar:
		// macOS has no per-window taskbar entry; the closest per-window list is
		// the Window menu and the Dock's window list, which this removes the
		// window from.
		nsWin.Send(objc.Sel("setExcludedFromWindowsMenu:"), value)
	case windowFlagVisibleOnAllWorkspaces:
		w.tao.SetVisibleOnAllWorkspaces(value)
	}
}

// enabledOnMain reports whether the window takes input: no sheet attached,
// as Tauri's is_enabled reads it. Main thread.
func enabledOnMain(nsWin pureobjc.ID) bool {
	return nsWin.Send(objc.Sel("attachedSheet")) == 0
}

func isBehaviourFlag(flag string) bool {
	switch flag {
	case windowFlagEnabled, windowFlagFocusable, windowFlagAlwaysOnBottom, windowFlagIgnoreCursorEvents,
		windowFlagContentProtected, windowFlagSkipTaskbar, windowFlagVisibleOnAllWorkspaces:
		return true
	}
	return false
}
