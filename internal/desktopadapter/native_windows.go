package desktopadapter

import (
	"fmt"
	"runtime"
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
		LoadHTML: func(view tauri.PlatformWebview, html, _ string) error {
			h, ok := view.Inner.(tauriruntimewry.WebviewWindows)
			if !ok {
				return ErrWindowClosed
			}
			controller, ok := h.Controller.(webview2.Controller)
			if !ok {
				return ErrWindowClosed
			}
			webview, err := controller.CoreWebView2()
			if err != nil {
				return err
			}
			defer webview.Release()
			return webview.NavigateToString(html)
		},
		ClearIcon: func(window uintptr) error {
			win32.SetWindowIconHandlesOnMain(window, 0)
			return nil
		},
	}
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
