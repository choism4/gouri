//go:build darwin && !ios

package darwin

import (
	"errors"
	"math"

	"github.com/choism4/gouri/internal/port/sys/objc"
	o "github.com/ebitengine/purego/objc"
)

// DragPoint is a position in logical screen points from the primary screen's
// top left. Y increases downwards. Either coordinate may be negative.
type DragPoint struct{ X, Y float64 }

// TearOffDrag describes a drag with no data transfer. Image is encoded image
// data, or nil for an invisible placeholder. CancelRadius is the inclusive
// distance in points from the initial pointer position that cancels a drop.
// Moved is optional. Ended is required. Both run on the AppKit main thread.
type TearOffDrag struct {
	Image        []byte
	CancelRadius float64
	Moved        func(DragPoint)
	Ended        func(point DragPoint, cancelled bool)
}

// BeginTearOffDrag hands a held left mouse gesture to AppKit. Call it on
// the main thread with the live NSWindow of the gesture's source. Only one
// drag can be active. On failure no callbacks run. On success Ended runs
// exactly once. Callbacks must allow reentry and return promptly.
func BeginTearOffDrag(nsWindow uintptr, drag TearOffDrag) error {
	if nsWindow == 0 {
		return ErrWindowClosed
	}
	if err := drag.validate(); err != nil {
		return err
	}
	if err := objc.LoadFrameworks(); err != nil {
		return err
	}
	if !objc.SendBool(dragClass("NSThread"), objc.Sel("isMainThread")) {
		return errors.New("start a tear-off drag on the AppKit main thread")
	}
	if activeTearOff != nil {
		return errDragActive
	}
	window := o.ID(nsWindow)
	view := window.Send(objc.Sel("contentView"))
	if view == 0 || !objc.SendBool(window, objc.Sel("isVisible")) {
		return ErrWindowClosed
	}
	if !leftPressed() {
		return errors.New("a tear-off drag requires a held left mouse button")
	}
	screens := dragClass("NSScreen").Send(objc.Sel("screens"))
	primary := screens.Send(objc.Sel("firstObject"))
	if primary == 0 {
		return errors.New("no primary screen for the tear-off drag")
	}
	frame := objc.SendRect(primary, objc.Sel("frame"))
	local := objc.SendPoint(window, objc.Sel("mouseLocationOutsideOfEventStream"))
	screen := o.Send[objc.NSPoint](window, objc.Sel("convertPointToScreen:"), local)
	center := objc.SendPointWithPointAndID(view, objc.Sel("convertPoint:fromView:"), local, 0)
	items, err := dragItems(drag.Image, center)
	if err != nil {
		return err
	}
	current := dragClass("NSApplication").Send(objc.Sel("sharedApplication")).Send(objc.Sel("currentEvent"))
	event := dragEvent(local, objc.SendFloat64(current, objc.Sel("timestamp")), objc.SendUintptr(window, objc.Sel("windowNumber")))
	if event == 0 {
		return errors.New("AppKit could not create a mouse-dragged event")
	}
	drag.Image = nil
	s, err := newTearOffSession(frame, dragPoint(frame, screen), drag)
	if err != nil {
		return err
	}
	if err := s.watch(window); err != nil {
		s.discard()
		return err
	}
	if !leftPressed() {
		s.discard()
		return errors.New("left mouse button released before the drag began")
	}
	session := view.Send(objc.Sel("beginDraggingSessionWithItems:event:source:"), items, event, s.source)
	if session == 0 {
		s.discard()
		return errors.New("AppKit could not start a dragging session")
	}
	return nil
}

func (d TearOffDrag) validate() error {
	if d.Ended == nil {
		return errors.New("a tear-off drag requires an Ended callback")
	}
	if d.CancelRadius < 0 || math.IsNaN(d.CancelRadius) || math.IsInf(d.CancelRadius, 0) {
		return errors.New("the drag cancellation radius must be finite and nonnegative")
	}
	return nil
}

func dragClass(name string) o.ID { return o.ID(objc.Class(name)) }

func leftPressed() bool {
	return objc.SendUintptr(dragClass("NSEvent"), objc.Sel("pressedMouseButtons"))&1 != 0
}

func dragEvent(point objc.NSPoint, timestamp float64, number uintptr) o.ID {
	const leftMouseDragged = 6
	return dragClass("NSEvent").Send(objc.Sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
		leftMouseDragged, point, 0, timestamp, number, o.ID(0), 0, 1, float32(1))
}

func dragItems(data []byte, center objc.NSPoint) (o.ID, error) {
	var image o.ID
	if len(data) > 0 {
		image = dragClass("NSImage").Send(objc.Sel("alloc")).Send(objc.Sel("initWithData:"), objc.NSData(data))
	}
	if image == 0 {
		image = dragClass("NSImage").Send(objc.Sel("alloc")).Send(objc.Sel("initWithSize:"), objc.NSMakeSize(1, 1))
	}
	if image == 0 {
		return 0, errors.New("AppKit could not create the drag image")
	}
	defer objc.Release(image)
	size := objc.SendSize(image, objc.Sel("size"))
	rect := objc.NSMakeRect(center.X-size.Width/2, center.Y-size.Height/2, size.Width, size.Height)
	writer := dragClass("NSPasteboardItem").Send(objc.Sel("new"))
	defer objc.Release(writer)
	if !o.Send[bool](writer, objc.Sel("setData:forType:"), objc.NSData(nil), objc.NSString("org.gouri.tear-off")) {
		return 0, errors.New("AppKit refused the empty tear-off marker")
	}
	item := dragClass("NSDraggingItem").Send(objc.Sel("alloc")).Send(objc.Sel("initWithPasteboardWriter:"), writer)
	if item == 0 {
		return 0, errors.New("AppKit could not create a dragging item")
	}
	defer objc.Release(item)
	item.Send(objc.Sel("setDraggingFrame:contents:"), rect, image)
	return objc.NSArray(item), nil
}
