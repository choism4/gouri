package main

import (
	"errors"
	"strings"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/windows"
)

type library syscall.Handle

func openLibrary(path string) (library, error) {
	lib, err := syscall.LoadLibrary(path)
	return library(lib), err
}

func (l library) symbol(name string) (uintptr, error) {
	return syscall.GetProcAddress(syscall.Handle(l), name)
}

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	user32                   = syscall.NewLazyDLL("user32.dll")
	getCurrentThreadID       = kernel32.NewProc("GetCurrentThreadId")
	getCurrentProcessID      = kernel32.NewProc("GetCurrentProcessId")
	enumWindows              = user32.NewProc("EnumWindows")
	enumChildWindows         = user32.NewProc("EnumChildWindows")
	findWindowEx             = user32.NewProc("FindWindowExW")
	getWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	getClassName             = user32.NewProc("GetClassNameW")
	getWindowText            = user32.NewProc("GetWindowTextW")
	isWindowVisible          = user32.NewProc("IsWindowVisible")
	postMessage              = user32.NewProc("PostMessageW")
)

func currentThreadID() uint64 {
	id, _, _ := getCurrentThreadID.Call()
	return uint64(id)
}

type appAdapter struct{ *windows.App }

func newApp(h *host) (nativeApp, error) {
	app, err := windows.NewApp(
		windows.WithOnNavigation(func(req core.NavigationRequest) bool {
			if !req.IsMainFrame || req.IsNewWindow {
				return true
			}
			return h.navigationAllowed(req.WindowLabel, req.URL)
		}),
		windows.WithOnPageLoad(h.onPageLoad),
	)
	if err != nil {
		return nil, err
	}
	app.SetQuitOnLastWindowClosed(false)
	app.SetMessageHook(func(msg uintptr) bool { return callC(h.guest.message, msg) == 1 })
	app.SetWindowLifecycleHooks(h.hooks(app.WindowInnerSize))
	return appAdapter{app}, nil
}

func (a appAdapter) window(label string) (core.Window, bool) { return a.WindowByLabel(label) }

func (a appAdapter) registerScheme(scheme string, start func(schemeTask)) {
	a.RegisterSchemeHandler(scheme, windows.SchemeHandlerFunc(func(t windows.SchemeTask) { start(t) }))
}

func (a appAdapter) setZoom(string, float64) error {
	return errors.New("the Windows runtime has no zoom setter")
}

func (a appAdapter) setIcon(label string, rgba []byte, width, height int) error {
	return a.SetWindowIcon(label, rgba, width, height)
}

func (a appAdapter) setActivationPolicy(int) error { return errors.New("macOS only") }
func (a appAdapter) setAppHidden(bool) error       { return errors.New("macOS only") }

func (a appAdapter) nativeWebview(label string) (uintptr, uintptr) { return a.WindowWebView2(label) }

// toplevel is what Rust's hwnd() returns for the window.
func toplevel(app nativeApp, label string) uintptr { return app.(appAdapter).WindowHWND(label) }

// clickClose sends what the title bar's close button sends.
func clickClose(app nativeApp, label string) {
	const wmClose = 0x0010
	postMessage.Call(toplevel(app, label), wmClose, 0, 0)
}

func secondRuntime() []string { return nil } // window classes below tell on Windows

func text(proc *syscall.LazyProc, hwnd uintptr) string {
	var buf [256]uint16
	n, _, _ := proc.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

func ownedByUs(hwnd uintptr) bool {
	var pid uint32
	getWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	self, _, _ := getCurrentProcessID.Call()
	return uintptr(pid) == self
}

var (
	enumFound    []uintptr
	enumCallback = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		enumFound = append(enumFound, hwnd)
		return 1
	})
)

func enumerate(proc *syscall.LazyProc, args ...uintptr) []uintptr {
	enumFound = nil
	proc.Call(append(args, enumCallback, 0)...)
	return enumFound
}

// nativeWindows lists every top-level and message-only HWND of this process and
// their children, whoever created them.
func nativeWindows() []nativeWindow {
	var out []nativeWindow
	add := func(hwnd uintptr, kind string) {
		if !ownedByUs(hwnd) {
			return
		}
		visible, _, _ := isWindowVisible.Call(hwnd)
		win := nativeWindow{
			handle: hwnd, kind: kind, class: text(getClassName, hwnd),
			title: text(getWindowText, hwnd), visible: visible != 0,
		}
		for _, child := range enumerate(enumChildWindows, hwnd) {
			class := text(getClassName, child)
			win.children = append(win.children, class)
			// The browser process parents this window into the WebView2 host.
			if strings.HasPrefix(class, "Chrome_WidgetWin_") && !ownedByUs(child) {
				win.webviews = append(win.webviews, class)
			}
		}
		out = append(out, win)
	}
	for _, hwnd := range enumerate(enumWindows) {
		add(hwnd, "top-level")
	}
	const hwndMessage = ^uintptr(2)
	for hwnd := uintptr(0); ; {
		hwnd, _, _ = findWindowEx.Call(hwndMessage, hwnd, 0, 0)
		if hwnd == 0 {
			break
		}
		add(hwnd, "message-only")
	}
	return out
}

func osSummary() string { return "Win32" }
