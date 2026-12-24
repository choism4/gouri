package desktopadapter_test

import (
	"errors"
	"runtime"
	"unsafe"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/sys/win32"
)

type (
	methods struct{ desktopadapter.WindowsApp }
	real    struct {
		window
		methods
	}
)

func system(app *desktopadapter.App) realApp {
	return real{window{port: app}, methods{desktopadapter.WindowsApp{App: app}}}
}

func newChild() (uintptr, func()) {
	class := win32.UTF16Ptr("STATIC")
	const popup = 0x80000000 // it has no parent yet
	hwnd, _, _ := win32.ProcCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), 0, popup, 0, 0, 10, 10, 0, 0, 0, 0)
	runtime.KeepAlive(class)
	return hwnd, func() { _, _, _ = win32.ProcDestroyWindow.Call(hwnd) }
}

var getWindow = win32.User32DLL.NewProc("GetWindow")

// over goes through the children of the window from the front to the back. The webview is inside its
// container.
func over(child, window, webview uintptr) (bool, error) {
	if webview == window {
		return false, errors.New("WebView2 has no window")
	}
	const next, first = 2, 5
	var at, container, i int
	for h, _, _ := getWindow.Call(window, first); h != 0; h, _, _ = getWindow.Call(h, next) {
		i++
		if inside, _, _ := win32.ProcIsChild.Call(h, webview); inside != 0 || h == webview {
			container = i
		}
		if h == child {
			at = i
		}
	}
	if at == 0 || container == 0 {
		return false, errors.New("the child and the webview are not both in the window")
	}
	return at < container, nil
}
