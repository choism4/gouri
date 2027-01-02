//go:build darwin && !ios

package darwin

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"
	"testing"

	"github.com/choism4/gouri/internal/port/sys/objc"
	o "github.com/ebitengine/purego/objc"
)

func TestTearOffScreenCoordinates(t *testing.T) {
	primary := objc.NSMakeRect(0, 0, 1440, 900)
	for _, tc := range []struct {
		x, y float64
		want DragPoint
	}{
		{120, 880, DragPoint{120, 20}},
		{-1400.25, 1280, DragPoint{-1400.25, -380}},
		{1950, -180.5, DragPoint{1950, 1080.5}},
	} {
		if got := dragPoint(primary, objc.NSMakePoint(tc.x, tc.y)); got != tc.want {
			t.Errorf("got %v want %v", got, tc.want)
		}
	}
}

func TestTearOffEnd(t *testing.T) {
	for _, tc := range []struct {
		name         string
		dx, dy       float64
		cancel, want bool
	}{
		{"at start", 0, 0, false, true}, {"edge", 12, 16, false, true}, {"outside", 15, 15, false, false},
		{"far release without destination", 800, 140, false, false}, {"escape", 800, 140, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := DragPoint{-900.5, -100}
			end := DragPoint{start.X + tc.dx, start.Y + tc.dy}
			var calls int
			drag := TearOffDrag{CancelRadius: 20, Ended: func(p DragPoint, cancelled bool) {
				calls++
				if p != end || cancelled != tc.want {
					t.Errorf("got %v %v want %v %v", p, cancelled, end, tc.want)
				}
			}}
			session := tearOffSession{start: start, drag: drag}
			session.finish(end, tc.cancel)
			session.finish(start, true)
			if calls != 1 {
				t.Fatalf("ended %d times", calls)
			}
		})
	}
}

func TestTearOffInvalidStart(t *testing.T) {
	ended := func(DragPoint, bool) { t.Error("failed start called Ended") }
	if err := BeginTearOffDrag(0, TearOffDrag{Ended: ended}); !errors.Is(err, ErrWindowClosed) {
		t.Fatalf("closed window: %v", err)
	}
	for _, drag := range []TearOffDrag{{}, {Ended: ended, CancelRadius: -1}, {Ended: ended, CancelRadius: math.NaN()}, {Ended: ended, CancelRadius: math.Inf(1)}} {
		if err := drag.validate(); err == nil {
			t.Errorf("accepted invalid options %+v", drag)
		}
	}
}

func TestTearOffSource(t *testing.T) {
	if err := objc.LoadFrameworks(); err != nil {
		t.Fatal(err)
	}
	objc.AutoreleasePool(func() {
		var moved []DragPoint
		var ended []DragPoint
		var cancelled bool
		drag := TearOffDrag{CancelRadius: 20, Moved: func(p DragPoint) { moved = append(moved, p) }, Ended: func(p DragPoint, c bool) { ended = append(ended, p); cancelled = c }}
		begin := func() (*tearOffSession, error) {
			return newTearOffSession(objc.NSMakeRect(0, 0, 1600, 900), DragPoint{10, 20}, drag)
		}
		first, err := begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := begin(); err == nil {
			t.Fatal("accepted concurrent drag")
		}
		stale := first.source
		first.discard()
		s, err := begin()
		if err != nil {
			t.Fatal(err)
		}
		defer s.discard()
		mask := objc.Sel("draggingSession:sourceOperationMaskForDraggingContext:")
		if got := s.source.Send(mask, 0, 0); got != 4 {
			t.Errorf("expected NSDragOperationGeneric, got %d", got)
		}
		move := objc.Sel("draggingSession:movedToPoint:")
		end := objc.Sel("draggingSession:endedAtPoint:operation:")
		stale.Send(move, 0, objc.NSMakePoint(500, 600))
		stale.Send(end, 0, objc.NSMakePoint(501, 600), 4)
		source := s.source
		source.Send(move, 0, objc.NSMakePoint(-501, 1200))
		source.Send(end, 0, objc.NSMakePoint(-601, 1100), 4)
		source.Send(move, 0, objc.NSMakePoint(555, 666))
		source.Send(end, 0, objc.NSMakePoint(555, 666), 4)
		if len(moved) != 1 || moved[0] != (DragPoint{-501, -300}) || len(ended) != 1 || ended[0] != (DragPoint{-601, -200}) || cancelled {
			t.Errorf("moved %v ended %v cancelled %v", moved, ended, cancelled)
		}
		next, err := begin()
		if err != nil {
			t.Fatal(err)
		}
		defer next.discard()
		next.source.Send(objc.Sel("sourceWindowWillClose:"), 0)
		next.source.Send(end, 0, objc.NSMakePoint(-601, 1100), 4)
		if !cancelled || len(ended) != 2 {
			t.Errorf("closed source ended %v cancelled %v", ended, cancelled)
		}
	})
}

func TestTearOffItem(t *testing.T) {
	if err := objc.LoadFrameworks(); err != nil {
		t.Fatal(err)
	}
	objc.AutoreleasePool(func() {
		var pngData bytes.Buffer
		if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 10, 6))); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			data []byte
			want objc.NSRect
		}{
			{nil, objc.NSMakeRect(99.5, 29.5, 1, 1)},
			{[]byte("unsupported"), objc.NSMakeRect(99.5, 29.5, 1, 1)},
			{pngData.Bytes(), objc.NSMakeRect(95, 27, 10, 6)},
		} {
			items, err := dragItems(tc.data, objc.NSMakePoint(100, 30))
			if err != nil {
				t.Fatal(err)
			}
			item := items.Send(objc.Sel("firstObject"))
			if got := objc.SendRect(item, objc.Sel("draggingFrame")); got != tc.want {
				t.Errorf("got frame %v want %v", got, tc.want)
			}
			writer := item.Send(objc.Sel("item"))
			types := writer.Send(objc.Sel("types"))
			marker := types.Send(objc.Sel("firstObject"))
			data := writer.Send(objc.Sel("dataForType:"), marker)
			if types.Send(objc.Sel("count")) != 1 || objc.GoString(marker) != "org.gouri.tear-off" || data == 0 || data.Send(objc.Sel("length")) != 0 {
				t.Error("expected only an empty private marker")
			}
		}
	})
}

func TestTearOffEvent(t *testing.T) {
	if err := objc.LoadFrameworks(); err != nil {
		t.Fatal(err)
	}
	objc.AutoreleasePool(func() {
		point := objc.NSMakePoint(-4.5, 781)
		event := dragEvent(point, 132.25, 0)
		if event == 0 || objc.SendPoint(event, objc.Sel("locationInWindow")) != point || objc.SendFloat64(event, objc.Sel("timestamp")) != 132.25 || event.Send(objc.Sel("type")) != 6 || event.Send(objc.Sel("clickCount")) != 1 {
			t.Fatal("synthetic mouse event lost its type, position, timestamp or click count")
		}
		s := new(tearOffSession)
		for _, k := range []uint16{0, 53} {
			e := tearOffKeyEvent(k)
			if e == 0 || o.Send[uint16](e, objc.Sel("keyCode")) != k {
				t.Fatalf("failed to construct key event %d", k)
			}
			if s.watchKey(0, e) != e || s.cancelled != (k == 53) {
				t.Errorf("key %d cancellation = %v", k, s.cancelled)
			}
		}
	})
}

func tearOffKeyEvent(code uint16) o.ID {
	event := dragClass("NSEvent")
	sel := objc.Sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:")
	signature := event.Send(objc.Sel("methodSignatureForSelector:"), sel)
	invocation := dragClass("NSInvocation").Send(objc.Sel("invocationWithMethodSignature:"), signature)
	invocation.Send(objc.Sel("setSelector:"), sel)
	keyDown := uint(10)
	chars := objc.NSString("")
	for i, arg := range []any{&keyDown, new(objc.NSPoint), new(uint), new(float64), new(int), new(o.ID), &chars, &chars, new(bool), &code} {
		invocation.Send(objc.Sel("setArgument:atIndex:"), arg, i+2)
	}
	invocation.Send(objc.Sel("invokeWithTarget:"), event)
	var key o.ID
	invocation.Send(objc.Sel("getReturnValue:"), &key)
	return key
}
