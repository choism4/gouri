//go:build darwin && !ios

package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func objcClassName(id pureobjc.ID) string {
	if id == 0 {
		return ""
	}
	return objc.GoString(id.Send(objc.Sel("className")))
}

func objcWinTitle(win pureobjc.ID) string {
	if win == 0 {
		return ""
	}
	return objc.GoString(win.Send(objc.Sel("title")))
}

func probeState() (any, error) {
	out := map[string]any{"selfPID": os.Getpid()}
	objc.DispatchMainSync(func() {
		app := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
		out["isActive"] = objc.SendBool(app, objc.Sel("isActive"))
		out["isHidden"] = objc.SendBool(app, objc.Sel("isHidden"))
		ws := pureobjc.ID(objc.Class("NSWorkspace")).Send(objc.Sel("sharedWorkspace"))
		if fm := ws.Send(objc.Sel("frontmostApplication")); fm != 0 {
			out["frontmost"] = map[string]any{
				"pid":      int(objc.SendUintptr(fm, objc.Sel("processIdentifier"))),
				"bundleID": objc.GoString(fm.Send(objc.Sel("bundleIdentifier"))),
				"name":     objc.GoString(fm.Send(objc.Sel("localizedName"))),
			}
		}
		describe := func(win pureobjc.ID) map[string]any {
			if win == 0 {
				return nil
			}
			fr := win.Send(objc.Sel("firstResponder"))
			sheets := win.Send(objc.Sel("sheets"))
			var sheetCount uintptr
			if sheets != 0 {
				sheetCount = objc.SendUintptr(sheets, objc.Sel("count"))
			}
			frame := objc.SendRect(win, objc.Sel("frame"))
			return map[string]any{
				"class":          objcClassName(win),
				"title":          objcWinTitle(win),
				"visible":        objc.SendBool(win, objc.Sel("isVisible")),
				"key":            objc.SendBool(win, objc.Sel("isKeyWindow")),
				"main":           objc.SendBool(win, objc.Sel("isMainWindow")),
				"sheet":          objc.SendBool(win, objc.Sel("isSheet")),
				"hasSheetParent": win.Send(objc.Sel("sheetParent")) != 0,
				"sheets":         sheetCount,
				"level":          int(objc.SendUintptr(win, objc.Sel("level"))),
				"windowNumber":   int(objc.SendUintptr(win, objc.Sel("windowNumber"))),
				"firstResponder": objcClassName(fr),
				"frame":          fmt.Sprintf("%.0f,%.0f %.0fx%.0f", frame.Origin.X, frame.Origin.Y, frame.Size.Width, frame.Size.Height),
			}
		}
		out["keyWindow"] = describe(app.Send(objc.Sel("keyWindow")))
		out["mainWindow"] = describe(app.Send(objc.Sel("mainWindow")))
		out["modalWindow"] = describe(app.Send(objc.Sel("modalWindow")))
		wins := app.Send(objc.Sel("windows"))
		n := objc.SendUintptr(wins, objc.Sel("count"))
		list := make([]map[string]any, 0, n)
		for i := uintptr(0); i < n; i++ {
			list = append(list, describe(wins.Send(objc.Sel("objectAtIndex:"), i)))
		}
		out["windows"] = list
	})
	return out, nil
}

// Losing the main window's key status can precede the arrival of the
// out-of-process file picker. Inspect the actual panel that receives keys.
func fileChooserReady() (bool, error) {
	var ready bool
	objc.DispatchMainSync(func() {
		app := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
		win := app.Send(objc.Sel("keyWindow"))
		ready = win != 0 && objc.SendBool(app, objc.Sel("isActive")) &&
			pureobjc.Send[bool](win, objc.Sel("isKindOfClass:"), pureobjc.ID(objc.Class("NSOpenPanel"))) &&
			objc.SendBool(win, objc.Sel("isVisible")) && objc.SendBool(win, objc.Sel("isKeyWindow")) &&
			win.Send(objc.Sel("firstResponder")) != 0
	})
	return ready, nil
}

// contentRect returns the part of window label that the page fills, in Quartz global display
// coordinates (points, top-left origin of the primary display), the space
// CGEventPost consumes. It is measured straight from AppKit so the harness does
// not depend on the runtime's window-metric getters it is meant to test. As in Tauri the content view can reach under
// the title bar, and WebKit lays the page out below it.
func (h *harness) contentRect(label string) (x, y, w, hgt float64, err error) {
	return h.rect(label, func(win pureobjc.ID) objc.NSRect { return objc.SendRect(win, objc.Sel("contentLayoutRect")) })
}

// viewRect is contentRect for the whole content view, with what is under the title bar. The getters of Tauri measure it.
func (h *harness) viewRect(label string) (x, y, w, hgt float64, err error) {
	return h.rect(label, func(win pureobjc.ID) objc.NSRect {
		return objc.SendRect(win.Send(objc.Sel("contentView")), objc.Sel("frame"))
	})
}

// rect measures a rectangle in the coordinates of window label.
func (h *harness) rect(label string, inWindow func(win pureobjc.ID) objc.NSRect) (x, y, w, hgt float64, err error) {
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
		content := inWindow(win)
		content.Origin.X += frame.Origin.X
		content.Origin.Y += frame.Origin.Y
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
