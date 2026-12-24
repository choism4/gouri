package main

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
)

const viewClassName = "ParityNativeView"

const (
	wsChild, wsVisible, wsClipSiblings            = 0x40000000, 0x10000000, 0x04000000
	wsExLayered, wsExTransparent                  = 0x00080000, 0x00000020
	wsExNoActivate, wsExNoParentNotify            = 0x08000000, 0x00000004
	swpNoZOrder, swpNoActivate, swpNoOwnerZOrder  = 0x0004, 0x0010, 0x0200
	wmDestroy, wmEraseBkgnd, wmNCHitTest, wmLDown = 0x0002, 0x0014, 0x0084, 0x0201
	htTransparent                                 = ^uintptr(0) // -1
	idcArrow                                      = 32512
	lwaAlpha                                      = 2
)

var gwlStyle = ^uintptr(15) // -16

var (
	user32                = syscall.NewLazyDLL("user32.dll")
	pRegisterClassW       = user32.NewProc("RegisterClassW")
	pCreateWindowExW      = user32.NewProc("CreateWindowExW")
	pDefWindowProcW       = user32.NewProc("DefWindowProcW")
	pDestroyWindow        = user32.NewProc("DestroyWindow")
	pFindWindowExW        = user32.NewProc("FindWindowExW")
	pGetWindowLongPtrW    = user32.NewProc("GetWindowLongPtrW")
	pSetWindowLongPtrW    = user32.NewProc("SetWindowLongPtrW")
	pSetWindowPos         = user32.NewProc("SetWindowPos")
	pGetWindowRect        = user32.NewProc("GetWindowRect")
	pGetClientRect        = user32.NewProc("GetClientRect")
	pMapWindowPoints      = user32.NewProc("MapWindowPoints")
	pGetDpiForWindow      = user32.NewProc("GetDpiForWindow")
	pSetLayeredAttributes = user32.NewProc("SetLayeredWindowAttributes")
	pFillRect             = user32.NewProc("FillRect")
	pLoadCursorW          = user32.NewProc("LoadCursorW")
	pCreateSolidBrush     = syscall.NewLazyDLL("gdi32.dll").NewProc("CreateSolidBrush")
	pGetModuleHandleW     = syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW")
)

type winRect struct{ left, top, right, bottom int32 }

// nativeChild is one view. All of this runs on the thread that owns the window.
type nativeChild struct {
	key     viewKey
	hwnd    uintptr
	brush   uintptr
	clicks  string
	through bool
}

var (
	childOf = map[viewKey]*nativeChild{}
	childAt = map[uintptr]*nativeChild{}
)

func viewProc(hwnd, msg, w, l uintptr) uintptr {
	if c := childAt[hwnd]; c != nil {
		switch msg {
		case wmNCHitTest:
			// Only reached where the window could not be layered.
			if c.through {
				return htTransparent
			}
		case wmEraseBkgnd:
			var r winRect
			_, _, _ = pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			_, _, _ = pFillRect.Call(w, uintptr(unsafe.Pointer(&r)), c.brush)
			return 1
		case wmLDown:
			viewPressed(c.key)
		case wmDestroy:
			viewGone(c.key)
			delete(childAt, hwnd)
			delete(childOf, c.key)
		}
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, w, l)
	return r
}

var registerViewClass = sync.OnceValue(func() error {
	name, err := syscall.UTF16PtrFromString(viewClassName)
	if err != nil {
		return err
	}
	instance, _, _ := pGetModuleHandleW.Call(0)
	cursor, _, _ := pLoadCursorW.Call(0, idcArrow)
	class := struct {
		style                              uint32
		proc                               uintptr
		classExtra, windowExtra            int32
		instance, icon, cursor, background uintptr
		menu, name                         *uint16
	}{proc: syscall.NewCallback(viewProc), instance: instance, cursor: cursor, name: name}
	if atom, _, err := pRegisterClassW.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return fmt.Errorf("RegisterClassW: %w", err)
	}
	return nil
})

func placeNativeView(app nativeHost, key viewKey, v nativeView) (string, error) {
	parent := app.WindowNativeHandle(key.label)
	if parent == 0 {
		return "", errors.New("the window has no HWND")
	}
	c := childOf[key]
	if c == nil {
		var err error
		if c, err = newNativeChild(parent, key, v); err != nil {
			return "", err
		}
		order := core.NativeZOrderAbove
		if v.Mode == "below" {
			order = core.NativeZOrderBelow
		}
		if err := app.AttachNativeChildView(key.label, c.hwnd, order); err != nil {
			return "", err
		}
	}
	r := childRect(parent, v)
	if ok, _, err := pSetWindowPos.Call(c.hwnd, 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top),
		swpNoZOrder|swpNoActivate|swpNoOwnerZOrder); ok == 0 {
		return "", fmt.Errorf("SetWindowPos: %w", err)
	}
	return c.clicks, nil
}

func newNativeChild(parent uintptr, key viewKey, v nativeView) (*nativeChild, error) {
	if err := registerViewClass(); err != nil {
		return nil, err
	}
	if webview := webviewWindow(parent); webview != 0 {
		// wry creates its window without this style and would paint over the view.
		style, _, _ := pGetWindowLongPtrW.Call(webview, gwlStyle)
		_, _, _ = pSetWindowLongPtrW.Call(webview, gwlStyle, style|wsClipSiblings)
	}
	class, err := syscall.UTF16PtrFromString(viewClassName)
	if err != nil {
		return nil, err
	}
	name, err := syscall.UTF16PtrFromString(key.name)
	if err != nil {
		return nil, err
	}
	instance, _, _ := pGetModuleHandleW.Call(0)
	create := func(ex uintptr) (uintptr, error) {
		hwnd, _, err := pCreateWindowExW.Call(ex|wsExNoActivate|wsExNoParentNotify, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(name)),
			wsChild|wsVisible|wsClipSiblings, 0, 0, 1, 1, parent, 0, instance, 0)
		if hwnd == 0 {
			return 0, fmt.Errorf("CreateWindowExW: %w", err)
		}
		return hwnd, nil
	}
	c := &nativeChild{key: key, clicks: "taken", through: v.Mode == "through"}
	if c.through {
		// The window that takes the mouse for the page belongs to another process,
		// and only a layered window lets a press through to that. It needs Windows 8
		// in the manifest of the app.
		if hwnd, err := create(wsExLayered | wsExTransparent); err == nil {
			if ok, _, _ := pSetLayeredAttributes.Call(hwnd, 0, 255, lwaAlpha); ok != 0 {
				c.hwnd, c.clicks = hwnd, "passed by a layered window"
			} else {
				_, _, _ = pDestroyWindow.Call(hwnd)
			}
		}
		if c.hwnd == 0 {
			c.clicks = "passed by the hit test only"
		}
	}
	if c.hwnd == 0 {
		if c.hwnd, err = create(0); err != nil {
			return nil, err
		}
	}
	rgb := viewColors[v.Mode]
	c.brush, _, _ = pCreateSolidBrush.Call(uintptr(rgb[0]) | uintptr(rgb[1])<<8 | uintptr(rgb[2])<<16)
	childOf[key], childAt[c.hwnd] = c, c
	runtime.KeepAlive(class)
	runtime.KeepAlive(name)
	return c, nil
}

// webviewWindow is the window wry puts around WebView2, or 0.
func webviewWindow(parent uintptr) uintptr {
	class, err := syscall.UTF16PtrFromString("WRY_WEBVIEW")
	if err != nil {
		return 0
	}
	hwnd, _, _ := pFindWindowExW.Call(parent, 0, uintptr(unsafe.Pointer(class)), 0)
	runtime.KeepAlive(class)
	return hwnd
}

// childRect is where the view belongs in the client area, in physical pixels.
func childRect(parent uintptr, v nativeView) winRect {
	dpi, _, _ := pGetDpiForWindow.Call(parent)
	scale := float64(dpi) / 96
	px := func(f float64) int32 { return int32(math.Round(f * scale)) }
	if v.Mode == "beside" {
		var client winRect
		_, _, _ = pGetClientRect.Call(parent, uintptr(unsafe.Pointer(&client)))
		return winRect{client.right - px(v.Leave), 0, client.right, client.bottom}
	}
	var origin winRect
	if webview := webviewWindow(parent); webview != 0 {
		_, _, _ = pGetWindowRect.Call(webview, uintptr(unsafe.Pointer(&origin)))
		_, _, _ = pMapWindowPoints.Call(0, parent, uintptr(unsafe.Pointer(&origin)), 2)
	}
	return winRect{origin.left + px(v.X), origin.top + px(v.Y), origin.left + px(v.X+v.W), origin.top + px(v.Y+v.H)}
}
