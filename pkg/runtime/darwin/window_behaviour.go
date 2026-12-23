//go:build darwin && !ios

package darwin

import (
	"sync"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/core"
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

const (
	nsBelowNormalWindowLevel           = ^uintptr(0) // kCGNormalWindowLevel - 1
	nsWindowSharingNone                = uintptr(0)
	nsWindowSharingReadOnly            = uintptr(1)
	nsWindowCollectionBehaviorAllSpace = uintptr(1 << 0) // NSWindowCollectionBehaviorCanJoinAllSpaces
)

// nonFocusableWindows holds the NSWindows made unfocusable with
// setFocusable(false); GouriWindow's canBecomeKeyWindow and
// canBecomeMainWindow consult it. Entries are removed when the window closes.
var nonFocusableWindows sync.Map // pureobjc.ID -> struct{}

func windowFocusable(nsWin pureobjc.ID) bool {
	_, off := nonFocusableWindows.Load(nsWin)
	return !off
}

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
		if value {
			nonFocusableWindows.Delete(nsWin)
		} else {
			nonFocusableWindows.Store(nsWin, struct{}{})
		}
	case windowFlagAlwaysOnBottom:
		level := nsNormalWindowLevel
		if value {
			level = nsBelowNormalWindowLevel
		}
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		w.mu.Lock()
		if w.fullscreenDeferLocked(mask) {
			w.fsSavedLevel, w.fsLevelSaved = level, true
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		nsWin.Send(objc.Sel("setLevel:"), level)
	case windowFlagIgnoreCursorEvents:
		nsWin.Send(objc.Sel("setIgnoresMouseEvents:"), value)
	case windowFlagContentProtected:
		sharing := nsWindowSharingReadOnly
		if value {
			sharing = nsWindowSharingNone
		}
		nsWin.Send(objc.Sel("setSharingType:"), sharing)
	case windowFlagSkipTaskbar:
		// macOS has no per-window taskbar entry; the closest per-window list is
		// the Window menu and the Dock's window list, which this removes the
		// window from.
		nsWin.Send(objc.Sel("setExcludedFromWindowsMenu:"), value)
	case windowFlagVisibleOnAllWorkspaces:
		behaviour := objc.SendUintptr(nsWin, objc.Sel("collectionBehavior"))
		if value {
			behaviour |= nsWindowCollectionBehaviorAllSpace
		} else {
			behaviour &^= nsWindowCollectionBehaviorAllSpace
		}
		nsWin.Send(objc.Sel("setCollectionBehavior:"), behaviour)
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

type behaviourFlag struct {
	name  string
	value bool
}

// createBehaviourFlags lists the behaviour flags that differ from what a new
// window has, in the order tao applies them. None of them can fail on macOS.
func createBehaviourFlags(opts core.WindowOptions) []behaviourFlag {
	var flags []behaviourFlag
	if !opts.IsFocusable() {
		flags = append(flags, behaviourFlag{windowFlagFocusable, false})
	}
	if opts.AlwaysOnBottom {
		flags = append(flags, behaviourFlag{windowFlagAlwaysOnBottom, true})
	}
	if opts.ContentProtected {
		flags = append(flags, behaviourFlag{windowFlagContentProtected, true})
	}
	if opts.VisibleOnAllWorkspaces {
		flags = append(flags, behaviourFlag{windowFlagVisibleOnAllWorkspaces, true})
	}
	return flags
}
