package desktopadapter

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/wry/webview2"
	"github.com/choism4/gouri/pkg/core"
)

// SystemNative is the Native of this system.
func SystemNative() Native {
	return Native{
		AttachChild: func(window, _, child uintptr, order core.NativeZOrder) error {
			// Without this style the webview and the child paint over each other.
			if style := win32.GetWindowLongStyle(child); style&win32.WS_CLIPSIBLINGS == 0 {
				win32.SetWindowLongStyle(child, style|win32.WS_CLIPSIBLINGS)
			}
			if err := setParent(child, window); err != nil {
				return err
			}
			after := uintptr(win32.HWND_TOP)
			if order == core.NativeZOrderBelow {
				after = win32.HWND_BOTTOM
			}
			if ok, _, err := win32.ProcSetWindowPos.Call(child, after, 0, 0, 0, 0,
				win32.SWP_NOMOVE|win32.SWP_NOSIZE|win32.SWP_NOACTIVATE|win32.SWP_FRAMECHANGED); ok == 0 {
				return fmt.Errorf("windows: order of the child window: %w", err)
			}
			return nil
		},
		DetachChild: func(child uintptr) error { return setParent(child, 0) },
		WebviewHWND: func(window uintptr) uintptr {
			// wry gives each webview a container.
			if container := findChild(window, "WRY_WEBVIEW"); container != 0 {
				return findChild(container, "Chrome_WidgetWin_0")
			}
			return 0
		},
		Foreground: func(window uintptr) bool {
			active, _, _ := win32.ProcGetForegroundWindow.Call()
			return active == window
		},
		LoadHTML: func(view tauri.PlatformWebview, html, _ string) (uint64, error) {
			h, _ := view.Inner.(tauriruntimewry.WebviewWindows)
			owned, ok := h.Controller.(webview2.Owned[webview2.Controller])
			if !ok {
				return 0, fmt.Errorf("windows: no controller in %T", view.Inner)
			}
			if owned.IsEmpty() {
				return 0, ErrWindowClosed
			}
			controller := owned.Get()
			webview, err := controller.CoreWebView2()
			if err != nil {
				return 0, err
			}
			defer webview.Release()
			return 0, webview.NavigateToString(html)
		},
		ClearIcon: func(window uintptr) error {
			win32.SetWindowIconHandlesOnMain(window, 0)
			return nil
		},
		LiveResize: watchLiveResize,
	}
}

// watchLiveResize hears of the loop in which Windows moves or resizes a window of this thread for the user. It cannot
// tell a move from a resize before the end, so it tells about both, as v0.5.0 did. The hook ends with the thread.
func watchLiveResize(tell func(window uintptr, resizing bool)) error {
	const started, ended = 0x000A, 0x000B // EVENT_SYSTEM_MOVESIZESTART, EVENT_SYSTEM_MOVESIZEEND
	event := syscall.NewCallback(func(_, event, window, object, _, _, _ uintptr) uintptr {
		if int32(object) == 0 { // OBJID_WINDOW
			tell(window, uint32(event) == started)
		}
		return 0
	})
	thread, _, _ := win32.Kernel32DLL.NewProc("GetCurrentThreadId").Call()
	hook, _, err := win32.User32DLL.NewProc("SetWinEventHook").Call(started, ended, 0, event, uintptr(os.Getpid()), thread, 0)
	if hook == 0 {
		return fmt.Errorf("windows: SetWinEventHook: %w", err)
	}
	return nil
}

func findChild(parent uintptr, class string) uintptr {
	name := win32.UTF16Ptr(class)
	child, _, _ := win32.ProcFindWindowExW.Call(parent, 0, uintptr(unsafe.Pointer(name)), 0)
	runtime.KeepAlive(name)
	return child
}

func setParent(child, parent uintptr) error {
	if alive, _, _ := win32.ProcIsWindow.Call(child); alive == 0 {
		return fmt.Errorf("windows: %#x is not a window", child)
	}
	_, _, _ = win32.ProcSetParent.Call(child, parent)
	return nil
}

func platformWebview(view tauri.PlatformWebview) PlatformWebview {
	if native, ok := view.Inner.(tauriruntimewry.WebviewWindows); ok {
		return PlatformWebview{Controller: borrowCOM(native.Controller), Environment: borrowCOM(native.Environment)}
	}
	return PlatformWebview{Controller: address(view.Controller), Environment: address(view.Environment)}
}

// The dispatcher holds both COM references until the callback returns.
func borrowCOM(value any) uintptr {
	if obj, ok := value.(interface{ BorrowedPointer() uintptr }); ok {
		return obj.BorrowedPointer()
	}
	return 0
}

// OwnerRaw sets the native HWND that owns this top-level window.
// Keep the handle valid until Build returns. Use only trusted native handles.
func (b *WebviewWindowBuilder) OwnerRaw(owner uintptr) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.OwnerRaw(owner) })
}

// ParentRaw creates a child window in the given HWND.
// Keep the handle valid until Build returns. Use only trusted native handles.
func (b *WebviewWindowBuilder) ParentRaw(parent uintptr) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.ParentRaw(parent) })
}
