//go:build darwin

package darwin

import (
	"errors"
	"fmt"
	"math"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

const (
	nsEventMaskLeftMouseUp      = uintptr(1 << 2)
	nsEventMaskLeftMouseDragged = uintptr(1 << 6)
	nsEventTypeLeftMouseUp      = uintptr(2)
)

// resizeEdges is which frame edges a ResizeDirection moves.
type resizeEdges struct{ left, right, top, bottom bool }

func resizeEdgesFor(direction string) (resizeEdges, bool) {
	switch direction {
	case "East":
		return resizeEdges{right: true}, true
	case "West":
		return resizeEdges{left: true}, true
	case "North":
		return resizeEdges{top: true}, true
	case "South":
		return resizeEdges{bottom: true}, true
	case "NorthEast":
		return resizeEdges{top: true, right: true}, true
	case "NorthWest":
		return resizeEdges{top: true, left: true}, true
	case "SouthEast":
		return resizeEdges{bottom: true, right: true}, true
	case "SouthWest":
		return resizeEdges{bottom: true, left: true}, true
	}
	return resizeEdges{}, false
}

func clampDim(v, lo, hi float64) float64 {
	if hi > 0 && v > hi {
		v = hi
	}
	if v < lo {
		v = lo
	}
	return v
}

// resizedFrame moves the chosen edges of frame (AppKit coordinates, y up)
// by the pointer delta (dx, dy), keeping the size within [min, max] and the
// opposite edges in place.
func resizedFrame(frame objc.NSRect, e resizeEdges, dx, dy float64, minSize, maxSize objc.NSSize) objc.NSRect {
	x, y, w, h := frame.Origin.X, frame.Origin.Y, frame.Size.Width, frame.Size.Height
	switch {
	case e.right:
		w += dx
	case e.left:
		w -= dx
	}
	switch {
	case e.top:
		h += dy
	case e.bottom:
		h -= dy
	}
	w = clampDim(w, minSize.Width, maxSize.Width)
	h = clampDim(h, minSize.Height, maxSize.Height)
	if e.left {
		x = frame.Origin.X + frame.Size.Width - w
	}
	if e.bottom {
		y = frame.Origin.Y + frame.Size.Height - h
	}
	return objc.NSMakeRect(x, y, w, h)
}

// frameSizeLimits merges the window's frame limits (minSize/maxSize) with
// its content limits (contentMinSize/contentMaxSize, which Gouri sets for
// min and max inner size) into frame limits: AppKit enforces both during
// its own resize, so the tracking loop must too. chrome is the frame size
// minus the content size (the title bar).
func frameSizeLimits(minSize, maxSize, contentMin, contentMax, chrome objc.NSSize) (objc.NSSize, objc.NSSize) {
	lo := objc.NSSize{
		Width:  math.Max(minSize.Width, contentMin.Width+chrome.Width),
		Height: math.Max(minSize.Height, contentMin.Height+chrome.Height),
	}
	hi := objc.NSSize{
		Width:  math.Min(maxSize.Width, contentMax.Width+chrome.Width),
		Height: math.Min(maxSize.Height, contentMax.Height+chrome.Height),
	}
	return lo, hi
}

// StartResizeDragging resizes the window from an edge or corner while the
// primary button stays down. tao has no macOS implementation; AppKit has no
// public "begin resize" call either, so Gouri runs the same event-tracking
// loop AppKit uses for its own resize: left-mouse-dragged events move the
// edges until the button is released, and the mouse-up is then delivered
// to the window so the page sees the release.
func (a *App) StartResizeDragging(label, direction string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	edges, ok := resizeEdgesFor(direction)
	if !ok {
		return fmt.Errorf("darwin: unknown resize direction %q", direction)
	}
	var startErr error
	err := w.onMainSync(func(nsWin, _ pureobjc.ID) {
		if objc.SendUintptr(nsWin, objc.Sel("styleMask"))&nsWindowStyleMaskResizable == 0 {
			startErr = errors.New("darwin: window is not resizable")
			return
		}
		if objc.SendUintptr(pureobjc.ID(objc.Class("NSEvent")), objc.Sel("pressedMouseButtons"))&1 == 0 {
			startErr = errors.New("darwin: start_resize_dragging needs the primary mouse button held")
			return
		}
	})
	if err != nil {
		return err
	}
	if startErr != nil {
		return startErr
	}
	// Run the loop after this IPC call returns, as a nested AppKit tracking
	// loop on the main thread; a window closed meanwhile makes it a no-op.
	return w.onMainAsync(func(nsWin, _ pureobjc.ID) { trackResizeOnMain(nsWin, edges) })
}

func trackResizeOnMain(nsWin pureobjc.ID, edges resizeEdges) {
	nsApp := sharedApplication()
	nsEvent := pureobjc.ID(objc.Class("NSEvent"))
	if objc.SendUintptr(nsEvent, objc.Sel("pressedMouseButtons"))&1 == 0 {
		return // released before the loop started
	}
	start := objc.SendPoint(nsEvent, objc.Sel("mouseLocation"))
	frame := objc.SendRect(nsWin, objc.Sel("frame"))
	content := objc.SendRectWithRect(nsWin, objc.Sel("contentRectForFrameRect:"), frame)
	chrome := objc.NSSize{Width: frame.Size.Width - content.Size.Width, Height: frame.Size.Height - content.Size.Height}
	minSize, maxSize := frameSizeLimits(
		objc.SendSize(nsWin, objc.Sel("minSize")), objc.SendSize(nsWin, objc.Sel("maxSize")),
		objc.SendSize(nsWin, objc.Sel("contentMinSize")), objc.SendSize(nsWin, objc.Sel("contentMaxSize")),
		chrome)
	future := pureobjc.ID(objc.Class("NSDate")).Send(objc.Sel("distantFuture"))
	mode := objc.NSString("NSEventTrackingRunLoopMode")
	for {
		ev := nsApp.Send(objc.Sel("nextEventMatchingMask:untilDate:inMode:dequeue:"),
			nsEventMaskLeftMouseDragged|nsEventMaskLeftMouseUp, future, mode, true)
		if ev == 0 {
			return
		}
		if objc.SendUintptr(ev, objc.Sel("type")) == nsEventTypeLeftMouseUp {
			nsApp.Send(objc.Sel("sendEvent:"), ev)
			return
		}
		cur := objc.SendPoint(nsEvent, objc.Sel("mouseLocation"))
		next := resizedFrame(frame, edges, cur.X-start.X, cur.Y-start.Y, minSize, maxSize)
		nsWin.Send(objc.Sel("setFrame:display:"), next, true)
	}
}
