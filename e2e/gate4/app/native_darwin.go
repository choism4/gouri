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
