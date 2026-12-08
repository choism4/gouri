//go:build darwin

package main

import (
	"errors"
	"fmt"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

// contentRect returns window label's content area in Quartz global display
// coordinates (points, top-left origin of the primary display), the space
// CGEventPost consumes. It is measured straight from AppKit so the harness does
// not depend on the runtime's window-metric getters it is meant to test.
func (h *harness) contentRect(label string) (x, y, w, hgt float64, err error) {
	nv, ok := h.app.(interface{ WindowNSView(label string) uintptr })
	if !ok {
		return 0, 0, 0, 0, errors.New("darwin app does not expose WindowNSView")
	}
	view := pureobjc.ID(nv.WindowNSView(label))
	if view == 0 {
		return 0, 0, 0, 0, fmt.Errorf("window %q has no content view", label)
	}
	objc.DispatchMainSync(func() {
		win := view.Send(objc.Sel("window"))
		if win == 0 {
			err = fmt.Errorf("content view of %q is not in a window", label)
			return
		}
		frame := objc.SendRect(win, objc.Sel("frame"))
		content := objc.SendRectWithRect(win, objc.Sel("contentRectForFrameRect:"), frame)
		screens := pureobjc.ID(objc.Class("NSScreen")).Send(objc.Sel("screens"))
		primary := screens.Send(objc.Sel("firstObject"))
		if primary == 0 {
			err = errors.New("no primary NSScreen")
			return
		}
		ph := objc.SendRect(primary, objc.Sel("frame")).Size.Height
		x = content.Origin.X
		y = ph - (content.Origin.Y + content.Size.Height)
		w = content.Size.Width
		hgt = content.Size.Height
	})
	return x, y, w, hgt, err
}

// closeButton returns the centre of window label's close (red) button in Quartz
// global display coordinates, measured from AppKit.
func (h *harness) closeButton(label string) (x, y float64, err error) {
	nv, ok := h.app.(interface{ WindowNSView(label string) uintptr })
	if !ok {
		return 0, 0, errors.New("darwin app does not expose WindowNSView")
	}
	view := pureobjc.ID(nv.WindowNSView(label))
	if view == 0 {
		return 0, 0, fmt.Errorf("window %q has no content view", label)
	}
	objc.DispatchMainSync(func() {
		win := view.Send(objc.Sel("window"))
		if win == 0 {
			err = fmt.Errorf("content view of %q is not in a window", label)
			return
		}
		const nsWindowCloseButton = 0
		btn := win.Send(objc.Sel("standardWindowButton:"), nsWindowCloseButton)
		if btn == 0 {
			err = fmt.Errorf("window %q has no close button", label)
			return
		}
		b := objc.SendRect(btn, objc.Sel("bounds"))
		centre := objc.NSPoint{X: b.Origin.X + b.Size.Width/2, Y: b.Origin.Y + b.Size.Height/2}
		inWin := objc.SendPointWithPointAndID(btn, objc.Sel("convertPoint:toView:"), centre, 0)
		frame := objc.SendRect(win, objc.Sel("frame"))
		primary := pureobjc.ID(objc.Class("NSScreen")).Send(objc.Sel("screens")).Send(objc.Sel("firstObject"))
		if primary == 0 {
			err = errors.New("no primary NSScreen")
			return
		}
		ph := objc.SendRect(primary, objc.Sel("frame")).Size.Height
		x = frame.Origin.X + inWin.X
		y = ph - (frame.Origin.Y + inWin.Y)
	})
	return x, y, err
}

// trayRect returns the app's status bar item (the tray icon) in Quartz global
// coordinates. The status item lives in its own NSStatusBarWindow, which is one of
// the app's windows; the harness creates at most one tray icon.
func (h *harness) trayRect() (x, y, w, hgt float64, err error) {
	err = errors.New("no status bar window: create the tray first")
	objc.DispatchMainSync(func() {
		app := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
		windows := app.Send(objc.Sel("windows"))
		n := objc.SendUintptr(windows, objc.Sel("count"))
		for i := uintptr(0); i < n; i++ {
			win := windows.Send(objc.Sel("objectAtIndex:"), i)
			cls := objc.GoString(win.Send(objc.Sel("className")))
			if cls != "NSStatusBarWindow" {
				continue
			}
			frame := objc.SendRect(win, objc.Sel("frame"))
			if frame.Size.Width <= 0 {
				continue
			}
			screens := pureobjc.ID(objc.Class("NSScreen")).Send(objc.Sel("screens"))
			primary := screens.Send(objc.Sel("firstObject"))
			ph := objc.SendRect(primary, objc.Sel("frame")).Size.Height
			x, y = frame.Origin.X, ph-(frame.Origin.Y+frame.Size.Height)
			w, hgt = frame.Size.Width, frame.Size.Height
			err = nil
			return
		}
	})
	return x, y, w, hgt, err
}

// appState reads NSApp's hidden flag and activation policy straight from
// AppKit (0 regular: Dock icon, 1 accessory: none), and whether every window
// can hide (NSWindow canHide), and whether a window is key.
func (h *harness) appState() (any, error) {
	var hidden, allCanHide, hasKeyWindow bool
	var policy uintptr
	objc.DispatchMainSync(func() {
		app := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
		hidden = objc.SendBool(app, objc.Sel("isHidden"))
		policy = objc.SendUintptr(app, objc.Sel("activationPolicy"))
		hasKeyWindow = app.Send(objc.Sel("keyWindow")) != 0
		allCanHide = true
		windows := app.Send(objc.Sel("windows"))
		for i := uintptr(0); i < objc.SendUintptr(windows, objc.Sel("count")); i++ {
			if !objc.SendBool(windows.Send(objc.Sel("objectAtIndex:"), i), objc.Sel("canHide")) {
				allCanHide = false
			}
		}
	})
	return map[string]any{"hidden": hidden, "activationPolicy": policy, "allCanHide": allCanHide, "hasKeyWindow": hasKeyWindow}, nil
}
