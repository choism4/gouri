package desktopadapter

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/core"
)

// Native has what Gouri offers and Tauri does not, so the port has no function for it. The functions
// run on the owner thread. They borrow the handles, which are those of the window at that moment. A
// nil function says that this system has no such thing.
type Native struct {
	identity func(identifier, name string, tauriDefaults bool) // before GTK initializes
	// Application makes what the system has only one of, before a function runs ahead of the loop.
	Application func() error
	// AttachChild puts a child view into the window, over or below its webview.
	AttachChild func(window, webview, child uintptr, order core.NativeZOrder) error
	DetachChild func(child uintptr) error
	// WebviewHWND is the window of WebView2 inside window, or 0.
	WebviewHWND func(window uintptr) uintptr
	// Foreground says whether the user works with the window. With nil the port says so.
	Foreground func(window uintptr) bool
	// XID is the X11 window of a GtkWindow, or 0 with Wayland.
	XID func(window uintptr) uintptr
	// WebviewOffset is where the webview begins in its GtkWindow, in logical pixels.
	WebviewOffset func(window, webview uintptr) (x, y int)
	// SetButtons tells the window manager which buttons a window of GTK has.
	SetButtons func(window uintptr, maximize, minimize, closable bool) error
	// ClearIcon gives a window back the icon of the system.
	ClearIcon func(window uintptr) error
	// SetDockIcon changes the icon of the application, nil for that of its bundle.
	SetDockIcon func(image []byte) error
	// LoadHTML shows a document, which has the address base, or about:blank if that is empty. It gives the id that
	// wry.Extension.NavigationCommitted will have for it, or 0 where NavigationStarted tells of the load.
	LoadHTML func(view tauri.PlatformWebview, html, base string) (navigation uint64, err error)
	// ActivationPolicy is NSApplicationActivationPolicy.
	ActivationPolicy func() int
	// LiveResize tells from then on when the user begins and ends to resize a window, by its toplevel handle.
	LiveResize func(tell func(window uintptr, resizing bool)) error
}

func missing(what string) error {
	return fmt.Errorf("runtime: %s is not available here: %w", what, errors.ErrUnsupported)
}

// NativeHandle is the NSView, HWND or GtkWindow of the window, and 0 if it is closed. The caller
// borrows it.
func (w *NativeWindow) NativeHandle() uintptr {
	return w.handle(func(window *tauri.Window) (uintptr, error) {
		if w.app.opts.Settings.GOOS == "darwin" {
			return window.NSView()
		}
		return w.toplevel(window)
	})
}

// ToplevelHandle is the NSWindow, HWND or GtkWindow.
func (w *NativeWindow) ToplevelHandle() uintptr { return w.handle(w.toplevel) }

func (w *NativeWindow) toplevel(window *tauri.Window) (uintptr, error) {
	switch w.app.opts.Settings.GOOS {
	case "darwin":
		return window.NSWindow()
	case "windows":
		return window.HWND()
	}
	v, err := window.GTKWindow()
	return borrowGTK(v), err
}

// GTK getters transfer a temporary reference in addition to the window's
// own reference. Return only a borrow and release the temporary owner.
func borrowGTK(v any) uintptr {
	if r, ok := v.(interface {
		Get() uintptr
		Release()
	}); ok {
		defer r.Release()
		return r.Get()
	}
	return address(v)
}

// WebviewHandle is the WKWebView or WebKitWebView. On Windows it is the HWND of WebView2, or that of
// the window until WebView2 has one.
func (w *NativeWindow) WebviewHandle() uintptr {
	return w.handle(func(window *tauri.Window) (uintptr, error) {
		if w.app.opts.Settings.GOOS != "windows" {
			return w.webview()
		}
		hwnd, err := window.HWND()
		if find := w.app.opts.Native.WebviewHWND; err == nil && hwnd != 0 && find != nil {
			if child := find(hwnd); child != 0 {
				return child, nil
			}
		}
		return hwnd, err
	})
}

func (w *NativeWindow) webview() (handle uintptr, err error) {
	view := w.view()
	if view == nil {
		return 0, ErrWindowClosed
	}
	err = view.WithWebview(func(p tauri.PlatformWebview) { handle = address(p.Inner) })
	return handle, err
}

func (w *NativeWindow) handle(f func(*tauri.Window) (uintptr, error)) uintptr {
	v, err := read(w, f)
	if err != nil {
		if !errors.Is(err, ErrWindowClosed) {
			w.report("native_handle_failed", err)
		}
		return 0
	}
	return v
}

// address reads a handle of the runtime. On macOS the webview comes with two other objects.
func address(v any) uintptr {
	if p, ok := v.(interface {
		MacOSWebviewHandles() (webview, manager, window uintptr)
	}); ok {
		webview, _, _ := p.MacOSWebviewHandles()
		return webview
	}
	if r := reflect.ValueOf(v); r.Kind() == reflect.Uintptr {
		return uintptr(r.Uint())
	}
	return 0
}

func (a *App) handleOf(label string, f func(*NativeWindow) uintptr) uintptr {
	if w, ok := a.WindowByLabel(label); ok {
		return f(w)
	}
	return 0
}

// core.NativeWindowController has no errors: a window that is not there has no handle, no scale and
// is not visible.

// WindowNativeHandle is NativeHandle, and on X11 the XID.
func (a *App) WindowNativeHandle(label string) uintptr {
	return a.handleOf(label, func(w *NativeWindow) uintptr {
		if a.opts.Settings.GOOS == "linux" {
			if xid := w.xid(); xid != 0 {
				return xid
			}
		}
		return w.NativeHandle()
	})
}
func (a *App) WindowWebViewHandle(label string) uintptr {
	return a.handleOf(label, (*NativeWindow).WebviewHandle)
}
func (a *App) WindowToplevelHandle(label string) uintptr {
	return a.handleOf(label, (*NativeWindow).ToplevelHandle)
}
func (a *App) WindowIsVisible(label string) bool {
	visible, err := a.IsWindowVisible(label)
	return err == nil && visible
}
func (a *App) WindowBackingScale(label string) float64 {
	scale, err := a.WindowScaleFactor(label)
	if err != nil {
		return 0
	}
	return scale
}

func (w *NativeWindow) xid() uintptr {
	return w.handle(func(window *tauri.Window) (uintptr, error) {
		top, err := w.toplevel(window)
		if find := w.app.opts.Native.XID; err == nil && top != 0 && find != nil {
			return find(top), nil
		}
		return 0, err
	})
}

// setButtons remembers what the window manager was told, as GTK has no way to ask.
func (w *NativeWindow) setButtons(window *tauri.Window, noMaximize, noMinimize bool) error {
	closable, err := window.IsClosable()
	if err != nil {
		return err
	}
	return w.setAllButtons(window, noMaximize, noMinimize, closable)
}

func (w *NativeWindow) setAllButtons(window *tauri.Window, noMaximize, noMinimize, closable bool) error {
	set := w.app.opts.Native.SetButtons
	if set == nil {
		if noMaximize || noMinimize {
			return missing("the hint for the buttons of a window")
		}
		w.noMaximize, w.noMinimize = false, false
		return nil
	}
	top, err := w.toplevel(window)
	if err != nil {
		return err
	}
	if err := set(top, !noMaximize, !noMinimize, closable); err != nil {
		return err
	}
	w.noMaximize, w.noMinimize = noMaximize, noMinimize
	return nil
}

// attachChild and detachChild are core.NativeChildHost, which macOS and Windows have.
func (w *NativeWindow) attachChild(child uintptr, order core.NativeZOrder) error {
	if child == 0 {
		return w.app.noChild()
	}
	attach := w.app.opts.Native.AttachChild
	if attach == nil {
		return missing("a native child view")
	}
	return w.do(func(window *tauri.Window) error {
		var handle, webview uintptr
		var err error
		if w.app.opts.Settings.GOOS == "darwin" {
			if handle, err = window.NSView(); err == nil {
				webview, err = w.webview()
			}
		} else {
			handle, err = window.HWND()
		}
		if err != nil {
			return err
		}
		return attach(handle, webview, child, order)
	})
}

func (w *NativeWindow) detachChild(child uintptr) error {
	if child == 0 {
		return w.app.noChild()
	}
	detach := w.app.opts.Native.DetachChild
	if detach == nil {
		return missing("a native child view")
	}
	return w.do(func(*tauri.Window) error { return detach(child) })
}

func (a *App) noChild() error {
	if a.opts.Settings.GOOS == "darwin" {
		return errors.New("darwin: child NSView handle must not be zero")
	}
	return errors.New("windows: child HWND must not be zero")
}
