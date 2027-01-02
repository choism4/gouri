//go:build darwin && !ios

package darwin

import (
	"errors"
	"math"
	"sync"

	"github.com/choism4/gouri/internal/port/sys/objc"
	o "github.com/ebitengine/purego/objc"
)

var errDragActive = errors.New("a tear-off drag is already active")

var activeTearOff *tearOffSession

type tearOffSession struct {
	source, monitor o.ID
	primary         objc.NSRect
	start           DragPoint
	drag            TearOffDrag
	cancelled       bool
}

func dragPoint(primary objc.NSRect, p objc.NSPoint) DragPoint {
	return DragPoint{p.X - primary.Origin.X, primary.Origin.Y + primary.Size.Height - p.Y}
}

var tearOffClass = sync.OnceValues(func() (o.Class, error) {
	protocol := o.GetProtocol("NSDraggingSource")
	if protocol == nil {
		return 0, errors.New("AppKit has no NSDraggingSource protocol")
	}
	return o.RegisterClass("GouriTearOffDragSource", objc.Class("NSObject"), []*o.Protocol{protocol}, nil, []o.MethodDef{
		{Cmd: objc.Sel("draggingSession:sourceOperationMaskForDraggingContext:"), Fn: tearOffOperation},
		{Cmd: objc.Sel("draggingSession:movedToPoint:"), Fn: tearOffMoved},
		{Cmd: objc.Sel("draggingSession:endedAtPoint:operation:"), Fn: tearOffEnded},
		{Cmd: objc.Sel("sourceWindowWillClose:"), Fn: tearOffWindowClosed},
	})
})

func newTearOffSession(primary objc.NSRect, start DragPoint, drag TearOffDrag) (*tearOffSession, error) {
	if activeTearOff != nil {
		return nil, errDragActive
	}
	cls, err := tearOffClass()
	if err != nil {
		return nil, err
	}
	source := o.ID(cls).Send(objc.Sel("new"))
	if source == 0 {
		return nil, errors.New("could not create the AppKit drag source")
	}
	activeTearOff = &tearOffSession{source: source, start: start, primary: primary, drag: drag}
	return activeTearOff, nil
}

func (s *tearOffSession) watchKey(_ o.Block, event o.ID) o.ID {
	const escape = 53
	if o.Send[uint16](event, objc.Sel("keyCode")) == escape {
		s.cancelled = true
	}
	return event
}

func (s *tearOffSession) watch(window o.ID) error {
	const keyDownMask = 1 << 10
	block := o.NewBlock(s.watchKey)
	defer block.Release()
	s.monitor = dragClass("NSEvent").Send(objc.Sel("addLocalMonitorForEventsMatchingMask:handler:"), keyDownMask, block)
	if s.monitor == 0 {
		return errors.New("could not observe drag cancellation")
	}
	dragClass("NSNotificationCenter").Send(objc.Sel("defaultCenter")).Send(objc.Sel("addObserver:selector:name:object:"), s.source, objc.Sel("sourceWindowWillClose:"), objc.NSString("NSWindowWillCloseNotification"), window)
	return nil
}

func (s *tearOffSession) discard() {
	s.drag = TearOffDrag{}
	if activeTearOff != s {
		return
	}
	activeTearOff = nil
	if s.monitor != 0 {
		dragClass("NSNotificationCenter").Send(objc.Sel("defaultCenter")).Send(objc.Sel("removeObserver:"), s.source)
		dragClass("NSEvent").Send(objc.Sel("removeMonitor:"), s.monitor)
	}
	s.source.Send(objc.Sel("autorelease"))
}

func (s *tearOffSession) finish(p DragPoint, cancelled bool) {
	drag := s.drag
	if drag.Ended == nil {
		return
	}
	s.discard()
	drag.Ended(p, cancelled || s.cancelled || math.Hypot(p.X-s.start.X, p.Y-s.start.Y) <= drag.CancelRadius)
}

func tearOffOperation(o.ID, o.SEL, o.ID, int) uint {
	const generic = 4
	return generic
}

func tearOffWindowClosed(self o.ID, _ o.SEL, _ o.ID) {
	if s := activeTearOff; s != nil && s.source == self {
		s.cancelled = true
	}
}

func tearOffMoved(self o.ID, _ o.SEL, _ o.ID, p objc.NSPoint) {
	if s := activeTearOff; s != nil && s.source == self && s.drag.Moved != nil && !s.cancelled {
		s.drag.Moved(dragPoint(s.primary, p))
	}
}

func tearOffEnded(self o.ID, _ o.SEL, _ o.ID, p objc.NSPoint, op uint) {
	if s := activeTearOff; s != nil && s.source == self {
		s.finish(dragPoint(s.primary, p), op == 0 && leftPressed())
	}
}
