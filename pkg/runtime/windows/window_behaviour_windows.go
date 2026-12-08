//go:build windows

package windows

import (
	"errors"
	"fmt"
	"unsafe"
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
	wmWindowPosChanging     = 0x0046
	hwndBottom              = uintptr(1)
	wsExTransparent         = 0x00000020
	wsExLayered             = 0x00080000
	lwaAlpha                = 0x00000002
	wdaNone                 = 0x00000000
	wdaExcludeFromCapture   = 0x00000011
	slotTaskbarListHrInit   = 3
	slotTaskbarListAddTab   = 4
	slotTaskbarListDelTab   = 5
	clsctxServer            = 0x1 | 0x4 | 0x10 // INPROC_SERVER | LOCAL_SERVER | REMOTE_SERVER
	errNoTaskbarListHRESULT = "CoCreateInstance(TaskbarList): HRESULT 0x%08x"
)

var (
	procEnableWindow               = user32DLL.NewProc("EnableWindow")
	procIsWindowEnabled            = user32DLL.NewProc("IsWindowEnabled")
	procSetLayeredWindowAttributes = user32DLL.NewProc("SetLayeredWindowAttributes")
	procSetWindowDisplayAffinity   = user32DLL.NewProc("SetWindowDisplayAffinity")

	clsidTaskbarList = MustParseGUID("{56FDF344-FD6D-11D0-958A-006097C9A090}")
	iidITaskbarList  = MustParseGUID("{56FDF342-FD6D-11D0-958A-006097C9A090}")
)

// windowPos is WINDOWPOS.
type windowPos struct {
	hwnd            uintptr
	hwndInsertAfter uintptr
	x, y, cx, cy    int32
	flags           uint32
}

func setWindowExStyle(hwnd uintptr, exStyle uint32) {
	if procSetWindowLongPtrW.Find() == nil {
		_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlExStyle, uintptr(exStyle))
		return
	}
	_, _, _ = procSetWindowLongW.Call(hwnd, gwlExStyle, uintptr(exStyle))
}

// keepAtBottom pins an always-on-bottom window under the others whenever its
// z-order is about to change (tao handles WM_WINDOWPOSCHANGING the same way).
func (w *Window) keepAtBottom(lParam uintptr) {
	w.mu.Lock()
	bottom := w.alwaysOnBottom
	w.mu.Unlock()
	if bottom && lParam != 0 {
		(*windowPos)(ptrFromUintptr(lParam)).hwndInsertAfter = hwndBottom
	}
}

// setTaskbarTab adds or removes the window's taskbar button through
// ITaskbarList, as tao's set_skip_taskbar does. UI thread (COM is initialised
// there for WebView2).
func setTaskbarTab(hwnd uintptr, show bool) error {
	var list uintptr
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidTaskbarList)),
		0,
		clsctxServer,
		uintptr(unsafe.Pointer(&iidITaskbarList)),
		uintptr(unsafe.Pointer(&list)),
	)
	if !SucceededHRESULT(hr) || list == 0 {
		return fmt.Errorf(errNoTaskbarListHRESULT, uint32(hr))
	}
	defer comReleaseRaw(list)
	if hr := comCall(list, slotTaskbarListHrInit); !SucceededHRESULT(hr) {
		return fmt.Errorf("ITaskbarList::HrInit: HRESULT 0x%08x", uint32(hr))
	}
	slot, name := slotTaskbarListDelTab, "DeleteTab"
	if show {
		slot, name = slotTaskbarListAddTab, "AddTab"
	}
	if hr := comCall(list, slot, hwnd); !SucceededHRESULT(hr) {
		return fmt.Errorf("ITaskbarList::%s: HRESULT 0x%08x", name, uint32(hr))
	}
	return nil
}

func isBehaviourFlag(flag string) bool {
	switch flag {
	case windowFlagEnabled, windowFlagFocusable, windowFlagAlwaysOnBottom, windowFlagIgnoreCursorEvents,
		windowFlagContentProtected, windowFlagSkipTaskbar, windowFlagVisibleOnAllWorkspaces:
		return true
	}
	return false
}

// setBehaviourFlag applies a behaviour flag the way tao and Tauri do on
// Windows.
func (w *Window) setBehaviourFlag(flag string, value bool) error {
	if flag == windowFlagVisibleOnAllWorkspaces {
		// Windows has no public API to pin a window to every virtual desktop
		// (tao: unsupported). Off is what every window already is.
		if value {
			return fmt.Errorf("windows: a window cannot be shown on all virtual desktops: %w", errors.ErrUnsupported)
		}
		return nil
	}
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	if flag == windowFlagAlwaysOnBottom {
		w.alwaysOnBottom = value
	}
	w.mu.Unlock()

	var err error
	w.app.dispatchMainSync(func() {
		switch flag {
		case windowFlagEnabled:
			_, _, _ = procEnableWindow.Call(hwnd, boolArg(value))
		case windowFlagFocusable:
			ex := getWindowExStyle(hwnd)
			if value {
				ex &^= WS_EX_NOACTIVATE
			} else {
				ex |= WS_EX_NOACTIVATE
			}
			setWindowExStyle(hwnd, ex)
			w.mu.Lock()
			w.exStyle = ex
			w.mu.Unlock()
		case windowFlagAlwaysOnBottom:
			if value {
				_, _, _ = procSetWindowPos.Call(hwnd, hwndBottom, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
			}
		case windowFlagIgnoreCursorEvents:
			ex := getWindowExStyle(hwnd)
			w.mu.Lock()
			if value {
				// A layered window is not drawn until its attributes are set,
				// so a window made layered here gets full opacity.
				if ex&wsExLayered == 0 {
					w.layeredForClickThrough = true
					ex |= wsExLayered
					setWindowExStyle(hwnd, ex|wsExTransparent)
					_, _, _ = procSetLayeredWindowAttributes.Call(hwnd, 0, 255, lwaAlpha)
				}
				ex |= wsExTransparent
			} else {
				ex &^= wsExTransparent
				if w.layeredForClickThrough {
					ex &^= wsExLayered
					w.layeredForClickThrough = false
				}
			}
			w.exStyle = ex
			w.mu.Unlock()
			setWindowExStyle(hwnd, ex)
		case windowFlagContentProtected:
			affinity := uintptr(wdaNone)
			if value {
				affinity = wdaExcludeFromCapture
			}
			if r, _, e := procSetWindowDisplayAffinity.Call(hwnd, affinity); r == 0 {
				err = fmt.Errorf("SetWindowDisplayAffinity: %v", e)
			}
		case windowFlagSkipTaskbar:
			err = setTaskbarTab(hwnd, !value)
		}
	})
	return err
}

func boolArg(v bool) uintptr {
	if v {
		return 1
	}
	return 0
}

// enabled reports IsWindowEnabled.
func (w *Window) enabled(hwnd uintptr) bool {
	var on bool
	w.app.dispatchMainSync(func() {
		r, _, _ := procIsWindowEnabled.Call(hwnd)
		on = r != 0
	})
	return on
}
