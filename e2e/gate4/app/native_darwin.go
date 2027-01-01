//go:build darwin && !ios

package main

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

// Losing the main window's key status can precede the arrival of the
// out-of-process file picker. Inspect the actual panel that receives keys.
func (h *harness) fileChooserReady(string) (bool, error) {
	var ready bool
	objc.DispatchMainSync(func() {
		app := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
		win := app.Send(objc.Sel("keyWindow"))
		ready = win != 0 && objc.SendBool(app, objc.Sel("isActive")) &&
			pureobjc.Send[bool](win, objc.Sel("isKindOfClass:"), pureobjc.ID(objc.Class("NSOpenPanel"))) &&
			objc.SendBool(win, objc.Sel("isVisible")) && objc.SendBool(win, objc.Sel("isKeyWindow")) &&
			win.Send(objc.Sel("firstResponder")) != 0
		if ready {
			chooserTrace.Do(func() { traceChooserEscape(app, win) })
		}
	})
	return ready, nil
}

// fileChooserOnScreen reports whether the open panel is the key window and the
// window server shows it. The panel becomes key 0.1 to 0.5 s before that.
func (h *harness) fileChooserOnScreen() (bool, error) {
	const occlusionStateVisible = 2
	var on bool
	objc.DispatchMainSync(func() {
		win := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication")).Send(objc.Sel("keyWindow"))
		on = win != 0 && pureobjc.Send[bool](win, objc.Sel("isKindOfClass:"), pureobjc.ID(objc.Class("NSOpenPanel"))) &&
			objc.SendUintptr(win, objc.Sel("occlusionState"))&occlusionStateVisible != 0
	})
	return on, nil
}

// Gate 4 launches a fresh process for each scenario. Keep the monitor for
// the rest of this one so we also see where key-up goes after dismissal.
// The driver prints the app's stderr on failure, even after many focus polls.
var chooserTrace sync.Once

func traceChooserEscape(app, panel pureobjc.ID) {
	class := func(id pureobjc.ID) string {
		if id == 0 {
			return "nil"
		}
		return objc.GoString(id.Send(objc.Sel("className")))
	}
	logTarget := func(phase string, target pureobjc.ID) {
		key := app.Send(objc.Sel("keyWindow"))
		fmt.Fprintf(os.Stderr, "%s chooser %s active=%t target=%s panel=%t key=%s responder=%s modal=%s\n",
			time.Now().Format("15:04:05.000"), phase, objc.SendBool(app, objc.Sel("isActive")),
			class(target), target == panel, class(key), class(key.Send(objc.Sel("firstResponder"))),
			class(app.Send(objc.Sel("modalWindow"))))
	}
	logTarget("ready", panel)
	const keyDown, keyUp, escape = 10, 11, 53
	block := pureobjc.NewBlock(func(_ pureobjc.Block, event pureobjc.ID) pureobjc.ID {
		if pureobjc.Send[uint16](event, objc.Sel("keyCode")) == escape {
			phase := "Escape down"
			if objc.SendUintptr(event, objc.Sel("type")) == keyUp {
				phase = "Escape up"
			}
			logTarget(phase, event.Send(objc.Sel("window")))
		}
		return event
	})
	defer block.Release()
	pureobjc.ID(objc.Class("NSEvent")).Send(objc.Sel("addLocalMonitorForEventsMatchingMask:handler:"), uintptr(1<<keyDown|1<<keyUp), block)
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

// trayPointer counts the mouseEntered and mouseExited events that macOS gave
// this app for its status bar window, from the first call on. It reads them from
// AppKit before the runtime sees them, so a missing tray event can be told from
// an event that macOS never sent.
func (h *harness) trayPointer() (entered, exited int, err error) {
	const mouseEntered, mouseExited = 8, 9
	objc.DispatchMainSync(func() {
		trayPointerOnce.Do(func() {
			block := pureobjc.NewBlock(func(_ pureobjc.Block, event pureobjc.ID) pureobjc.ID {
				win := event.Send(objc.Sel("window"))
				if win != 0 && objc.GoString(win.Send(objc.Sel("className"))) == "NSStatusBarWindow" {
					if objc.SendUintptr(event, objc.Sel("type")) == mouseEntered {
						trayEntered++
					} else {
						trayExited++
					}
				}
				return event
			})
			defer block.Release()
			pureobjc.ID(objc.Class("NSEvent")).Send(objc.Sel("addLocalMonitorForEventsMatchingMask:handler:"), uintptr(1<<mouseEntered|1<<mouseExited), block)
		})
		entered, exited = trayEntered, trayExited
	})
	return entered, exited, nil
}

// Used on the main thread only.
var (
	trayPointerOnce         sync.Once
	trayEntered, trayExited int
)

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
