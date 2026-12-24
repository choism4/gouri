//go:build windows

package windows

import (
	"errors"
	"fmt"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	"sync"
	"syscall"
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
	wdaNone                 = 0x00000000
	wdaExcludeFromCapture   = 0x00000011
	slotTaskbarListHrInit   = 3
	slotTaskbarListAddTab   = 4
	slotTaskbarListDelTab   = 5
	clsctxServer            = 0x1 | 0x4 | 0x10 // INPROC_SERVER | LOCAL_SERVER | REMOTE_SERVER
	errNoTaskbarListHRESULT = "CoCreateInstance(TaskbarList): HRESULT 0x%08x"
)

var (
	procEnableWindow             = syswin32.User32DLL.NewProc("EnableWindow")
	procIsWindowEnabled          = syswin32.User32DLL.NewProc("IsWindowEnabled")
	procSetWindowDisplayAffinity = syswin32.User32DLL.NewProc("SetWindowDisplayAffinity")
	procRegisterWindowMessageW   = syswin32.User32DLL.NewProc("RegisterWindowMessageW")

	clsidTaskbarList = MustParseGUID("{56FDF344-FD6D-11D0-958A-006097C9A090}")
	iidITaskbarList  = MustParseGUID("{56FDF342-FD6D-11D0-958A-006097C9A090}")
)

// setTaskbarTab adds or removes the window's taskbar button through
// ITaskbarList, as tao's set_skip_taskbar does. UI thread (COM is initialised
// there for WebView2).
func setTaskbarTab(hwnd uintptr, show bool) error {
	var list uintptr
	hr, _, _ := syswin32.ProcCoCreateInstance.Call(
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

// taskbarCreatedMsg is the message Explorer broadcasts when it has made a new
// taskbar, which knows nothing of the buttons removed from the previous one.
var taskbarCreatedMsg = sync.OnceValue(func() uintptr {
	r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(syswin32.UTF16Ptr("TaskbarCreated"))))
	return r
})

// onTaskbarCreated is tao's S_U_TASKBAR_RESTART branch.
func (w *Window) onTaskbarCreated(hwnd uintptr) {
	w.mu.Lock()
	skipTaskbar := w.skipTaskbar
	w.mu.Unlock()
	if skipTaskbar {
		_ = setTaskbarTab(hwnd, false)
	}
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
	if flag == windowFlagSkipTaskbar {
		w.skipTaskbar = value
	}
	w.mu.Unlock()

	return w.app.onMain(func() error {
		switch flag {
		case windowFlagEnabled:
			_, _, _ = procEnableWindow.Call(hwnd, boolArg(value))
		case windowFlagFocusable:
			w.native.SetFocusable(value)
		case windowFlagAlwaysOnBottom:
			w.native.SetAlwaysOnBottom(value)
		case windowFlagIgnoreCursorEvents:
			w.native.SetIgnoreCursorEvents(value)
		case windowFlagContentProtected:
			affinity := uintptr(wdaNone)
			if value {
				affinity = wdaExcludeFromCapture
			}
			if r, _, e := procSetWindowDisplayAffinity.Call(hwnd, affinity); r == 0 {
				return fmt.Errorf("SetWindowDisplayAffinity: %v", e)
			}
		case windowFlagSkipTaskbar:
			return setTaskbarTab(hwnd, !value)
		}
		return nil
	})
}

func boolArg(v bool) uintptr {
	if v {
		return 1
	}
	return 0
}

// enabled reports IsWindowEnabled.
func (w *Window) enabled(hwnd uintptr) (bool, error) {
	var on bool
	err := w.app.dispatchMainSync(func() {
		r, _, _ := procIsWindowEnabled.Call(hwnd)
		on = r != 0
	})
	return on, err
}

func comCall(obj uintptr, slot int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(syswin32.PtrFromUintptr(obj))
	fn := *(*uintptr)(syswin32.PtrFromUintptr(vtbl + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	r1, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r1
}

func comReleaseRaw(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}
