//go:build darwin && !ios

package macos

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
)

// The tests of view_test.go replace cocoaView. Here it runs with real events. There is no window
// and no NSView: the receiver is a plain object that has the methods of TaoView, and what they
// ask AppKit for. Nothing is posted.
type adapterProbe struct {
	view, window, context ID
	event                 ID // the event that is being handled
	script                func()
	calls                 []string
	events                []string
}

var probe *adapterProbe

func (p *adapterProbe) called(format string, args ...any) {
	p.calls = append(p.calls, fmt.Sprintf(format, args...))
}

type probeState struct{ noAppState }

func (probeState) QueueEvent(w EventWrapper) {
	defer w.Close()
	var event any
	switch e := w.(StaticEvent).Event.(type) {
	case tao.EventWindow:
		event = e.Event
	case tao.EventDevice:
		event = e.Event
	}
	text := ""
	switch e := event.(type) {
	case tao.WindowEventKeyboardInput:
		k := e.Event
		typed := "-"
		if k.Text != nil {
			typed = *k.Text
		}
		all, _ := k.PlatformSpecific.TextWithAllModifiers()
		text = fmt.Sprintf("key %v state=%d repeat=%t text=%q all=%q", k.PhysicalKey, k.State, k.Repeat, typed, all)
	case tao.WindowEventReceivedImeText:
		text = "ime " + e.Text
	case tao.WindowEventModifiersChanged:
		text = fmt.Sprintf("mods %d", e.Modifiers)
	case tao.WindowEventCursorMoved:
		text = fmt.Sprintf("moved %v,%v", e.Position.X, e.Position.Y)
	case tao.WindowEventMouseInput:
		text = fmt.Sprintf("button %T%v state=%d", e.Button, e.Button, e.State)
	case tao.WindowEventMouseWheel:
		text = fmt.Sprintf("wheel %+v phase=%d", e.Delta, e.Phase)
	case tao.WindowEventTouchpadPressure:
		text = fmt.Sprintf("pressure %v stage=%d", e.Pressure, e.Stage)
	default:
		text = fmt.Sprintf("%T", event)
	}
	probe.events = append(probe.events, text)
}

var probeClasses = sync.OnceValues(func() (c struct{ view, window, context, pressure pureobjc.Class }, err error) {
	type id = pureobjc.ID
	type sel = pureobjc.SEL
	if err = objc.LoadFrameworks(); err != nil {
		return
	}
	register := func(name string, methods ...pureobjc.MethodDef) (cls pureobjc.Class) {
		if err == nil {
			cls, err = pureobjc.RegisterClass(name, objc.Class("NSObject"), nil, nil, methods)
		}
		return
	}
	method := func(name string, fn any) pureobjc.MethodDef {
		return pureobjc.MethodDef{Cmd: objc.Sel(name), Fn: fn}
	}
	notified := func(name string, fn func(ID)) pureobjc.MethodDef {
		return method(name, func(self id, _ sel, _ id) { fn(ID(self)) })
	}
	c.view = register("GouriViewAdapterProbe", append(viewMethods(method, notified),
		method("frame", func(id, sel) NSRect { return NSRect{Size: NSSize{Width: 300, Height: 400}} }),
		method("window", func(id, sel) id { return obj(probe.window) }),
		method("inputContext", func(id, sel) id { return obj(probe.context) }),
		method("convertPoint:fromView:", func(_ id, _ sel, p NSPoint, from id) NSPoint {
			if from != 0 {
				probe.called("converted from another view")
			}
			return NSPoint{X: p.X + 100, Y: p.Y + 200}
		}),
		method("interpretKeyEvents:", func(_ id, _ sel, events id) {
			probe.called("interpret %d same=%t", get[uint](ID(events), "count"), send(ID(events), "firstObject") == obj(probe.event))
			if probe.script != nil {
				probe.script()
			}
		}),
	)...)
	c.window = register("GouriWindowAdapterProbe",
		method("backingScaleFactor", func(id, sel) struct{ V float64 } { return struct{ V float64 }{2.5} }),
		method("firstResponder", func(id, sel) id { return obj(probe.view) }),
		method("selectNextKeyView:", func(_ id, _ sel, v id) { probe.called("next own=%t", v == obj(probe.view)) }),
		method("selectPreviousKeyView:", func(_ id, _ sel, v id) { probe.called("previous own=%t", v == obj(probe.view)) }),
	)
	c.context = register("GouriInputContextAdapterProbe",
		method("discardMarkedText", func(id, sel) { probe.called("discard") }),
	)
	// Only a real trackpad makes events that have a pressure.
	c.pressure = register("GouriPressureAdapterProbe",
		method("locationInWindow", func(id, sel) NSPoint { return NSPoint{X: 1, Y: 2} }),
		method("modifierFlags", func(id, sel) uint { return 0 }),
		method("pressure", func(id, sel) struct{ V float32 } { return struct{ V float32 }{0.625} }),
		method("stage", func(id, sel) int { return -2 }),
	)
	return
})

func startAdapterProbe(t *testing.T) *adapterProbe {
	t.Helper()
	c, err := probeClasses()
	if err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	oldSys, oldInput, oldState := sys, input, appState
	sys, input, appState = native(), cocoaView{}, probeState{}
	installFakeMacKeySys(t, &fakeMacKeySys{translate: []uint16{'a'}})
	create := func(cls pureobjc.Class) ID { return ID(send(ID(cls), "new")) }
	p := &adapterProbe{view: create(c.view), window: create(c.window), context: create(c.context)}
	probe = p
	windows[p.window] = &WindowState{self: p.window}
	views[p.view] = &ViewState{self: p.view, nsWindow: weakWindow{windows[p.window]}, physModifiers: map[tao.KeyCodeKind]bool{}}
	t.Cleanup(func() {
		for name, id := range map[string]ID{"view": p.view, "window": p.window, "context": p.context} {
			if n := get[uint](id, "retainCount"); n != 1 {
				t.Errorf("%s: %d references", name, n)
			}
			sys.Release(id)
		}
		delete(views, p.view)
		delete(windows, p.window)
		sys, input, appState = oldSys, oldInput, oldState
		runtime.UnlockOSThread()
	})
	return p
}

// check sends an event and compares what AppKit is asked for and what the application gets.
func (p *adapterProbe) check(t *testing.T, name, selector string, event func() ID, calls, events string) {
	t.Helper()
	p.calls, p.events = nil, nil
	objc.AutoreleasePool(func() {
		p.event = event()
		if p.event == 0 {
			t.Fatal(name, "no event")
		}
		send(p.view, selector, obj(p.event))
	})
	if got := strings.Join(p.calls, "; "); got != calls {
		t.Errorf("%s: calls %q, want %q", name, got, calls)
	}
	if got := strings.Join(p.events, "; "); got != events {
		t.Errorf("%s: events\n%q, want\n%q", name, got, events)
	}
}

// keyEvent goes through an NSInvocation: the last two arguments are on the stack, where purego
// does not place a number of two bytes as Apple silicon wants it.
func keyEvent(kind uint, code uint16, characters, ignoring string, flags NSEventModifierFlags, repeat bool) func() ID {
	return func() (event ID) {
		selector := objc.Sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:")
		signature := pureobjc.Send[pureobjc.ID](obj(class("NSEvent")), objc.Sel("methodSignatureForSelector:"), selector)
		call := ID(send(class("NSInvocation"), "invocationWithMethodSignature:", signature))
		send(call, "setSelector:", selector)
		var at NSPoint
		var time float64
		var window int
		var context pureobjc.ID
		chars, without := objc.NSString(characters), objc.NSString(ignoring)
		for i, argument := range []unsafe.Pointer{
			unsafe.Pointer(&kind), unsafe.Pointer(&at), unsafe.Pointer(&flags), unsafe.Pointer(&time), unsafe.Pointer(&window),
			unsafe.Pointer(&context), unsafe.Pointer(&chars), unsafe.Pointer(&without), unsafe.Pointer(&repeat), unsafe.Pointer(&code),
		} {
			send(call, "setArgument:atIndex:", argument, i+2)
		}
		send(call, "invokeWithTarget:", obj(class("NSEvent")))
		send(call, "getReturnValue:", unsafe.Pointer(&event))
		return event
	}
}

func TestViewAdapterKeys(t *testing.T) {
	const down, up, flagsChanged = 10, 11, 12
	p := startAdapterProbe(t)
	mark := func(s pureobjc.ID) {
		send(p.view, "setMarkedText:selectedRange:replacementRange:", s, NSRange{Location: 11, Length: 12}, NSRange{Location: NSNotFound, Length: 13})
	}
	insert := func(s pureobjc.ID) {
		send(p.view, "insertText:replacementRange:", s, NSRange{Location: NSNotFound, Length: 7})
	}

	p.script = func() { mark(objc.NSString("한😀")) }
	p.check(t, "composing", "keyDown:", keyEvent(down, 5, "g", "g", 0, false),
		"interpret 1 same=true", `key KeyG state=0 repeat=false text="-" all="g"`)
	if r := get[NSRange](p.view, "markedRange"); r != (NSRange{Length: 2}) || !get[bool](p.view, "hasMarkedText") {
		t.Error("marked", r)
	}
	p.script = func() {
		attributed := send(ID(send(class("NSAttributedString"), "alloc")), "initWithString:", objc.NSString("한"))
		insert(attributed)
		objc.Release(attributed)
		send(p.view, "doCommandBySelector:", objc.Sel("insertNewline:"))
	}
	p.check(t, "commit", "keyDown:", keyEvent(down, 36, "\r", "\r", 0, false),
		"interpret 1 same=true", `ime 한; key Enter state=0 repeat=false text="-" all="\r"`)
	p.script = nil
	// It has no text, as the key before it belonged to the input method.
	p.check(t, "a repeat is not interpreted", "keyDown:", keyEvent(down, 36, "\r", "\r", 0, true),
		"", `key Enter state=0 repeat=true text="-" all="\r"`)
	p.check(t, "up", "keyUp:", keyEvent(up, 36, "\r", "\r", 0, false),
		"", `key Enter state=1 repeat=false text="-" all="\r"`)

	p.script = func() { mark(objc.NSString("한")) }
	p.check(t, "composing again", "keyDown:", keyEvent(down, 5, "g", "g", 0, false),
		"interpret 1 same=true", `key KeyG state=0 repeat=false text="-" all="g"`)
	p.script = nil
	p.check(t, "a key ends composing", "keyDown:", keyEvent(down, 53, "\x1b", "\x1b", 0, false),
		"interpret 1 same=true; discard", `key Escape state=0 repeat=false text="\x1b" all="\x1b"`)

	// With Option the text is that without the modifiers.
	p.check(t, "Option", "keyDown:", keyEvent(down, 0, "å", "a", NSEventModifierFlagOption, false),
		"interpret 1 same=true", `mods 256; key KeyA state=0 repeat=false text="a" all="å"`)
	p.check(t, "Shift", "flagsChanged:", keyEvent(flagsChanged, 60, "", "", NSEventModifierFlagShift|NSEventModifierFlagOption, false),
		"", `key ShiftRight state=0 repeat=false text="-" all=""; mods 260`)

	p.check(t, "Tab", "insertTab:", func() ID { return p.window }, "next own=true", "")
	p.check(t, "Shift Tab", "insertBackTab:", func() ID { return p.window }, "previous own=true", "")
}

func TestViewAdapterPointer(t *testing.T) {
	p := startAdapterProbe(t)
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
	if err != nil {
		t.Fatal(err)
	}
	var (
		create func(source uintptr) uintptr
		kind   func(event uintptr, kind uint32)
		scroll func(source uintptr, units, wheels uint32, y, x, z int32) uintptr
		set    func(event uintptr, field uint32, value int64)
		drop   func(uintptr)
	)
	purego.RegisterLibFunc(&create, lib, "CGEventCreate")
	purego.RegisterLibFunc(&kind, lib, "CGEventSetType")
	purego.RegisterLibFunc(&scroll, lib, "CGEventCreateScrollWheelEvent2")
	purego.RegisterLibFunc(&set, lib, "CGEventSetIntegerValueField")
	purego.RegisterLibFunc(&drop, lib, "CFRelease")
	// These events are only made, never posted. One without a window has the coordinates of the screen,
	// and this test is about the rest.
	fromCG := func(make func() uintptr) func() ID {
		return func() ID {
			event := make()
			defer drop(event)
			return ID(send(class("NSEvent"), "eventWithCGEvent:", event))
		}
	}
	withoutMoves := func(events []string) (rest []string) {
		for _, e := range events {
			if !strings.HasPrefix(e, "moved ") {
				rest = append(rest, e)
			}
		}
		return
	}

	const leftDown = 1
	p.check(t, "left", "mouseDown:", func() ID {
		return ID(send(class("NSEvent"), "mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:",
			uint(leftDown), NSPoint{X: 3, Y: 4}, uint(NSEventModifierFlagCommand), float64(0), 0, obj(0), 0, 1, float32(1)))
	}, "", "mods 2048; moved 257.5,490; button tao.MouseButtonLeft{} state=0")
	views[p.view].modifiers = 0

	for button, want := range map[uint32]string{2: "button tao.MouseButtonMiddle{} state=0", 4: "button tao.MouseButtonOther{4} state=0"} {
		p.events = nil
		objc.AutoreleasePool(func() {
			send(p.view, "otherMouseDown:", obj(fromCG(func() uintptr {
				event := create(0)
				kind(event, 25)
				set(event, 3, int64(button)) // kCGMouseEventButtonNumber
				return event
			})()))
		})
		if got := strings.Join(withoutMoves(p.events), "; "); !strings.HasSuffix(got, want) {
			t.Errorf("button %d: %q, want %q", button, got, want)
		}
	}
	views[p.view].modifiers = 0

	// Fields 99 and 123 are the phases of the scroll and of its momentum, 1 begins and 4 ends.
	for name, c := range map[string]struct {
		pixels        bool
		phase, moment int64
		delta         string
		want          tao.TouchPhase
	}{
		"lines":    {false, 0, 0, "{X:-3 Y:-2}", tao.TouchPhaseMoved},
		"began":    {true, 1, 0, "{Position:{X:-7.5 Y:-5}}", tao.TouchPhaseStarted},
		"ended":    {true, 4, 0, "{Position:{X:-7.5 Y:-5}}", tao.TouchPhaseEnded},
		"momentum": {true, 0, 1, "{Position:{X:-7.5 Y:-5}}", tao.TouchPhaseMoved},
	} {
		p.events = nil
		objc.AutoreleasePool(func() {
			send(p.view, "scrollWheel:", obj(fromCG(func() uintptr {
				units := uint32(1)
				if c.pixels {
					units = 0
				}
				event := scroll(0, units, 2, -2, 3, 0)
				set(event, 99, c.phase)
				set(event, 123, c.moment)
				return event
			})()))
		})
		want := fmt.Sprintf("wheel %s phase=%d", c.delta, c.want)
		if got := withoutMoves(p.events); len(got) != 2 || got[0] != "tao.DeviceEventMouseWheel" || got[1] != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}

	c, _ := probeClasses()
	p.check(t, "pressure", "pressureChangeWithEvent:", func() ID {
		return ID(send(ID(send(ID(c.pressure), "new")), "autorelease"))
	}, "", "moved 252.5,495; pressure 0.625 stage=-2")

	input.PressedButtons() // the answer depends on the hand of the user, but the call has to work
}
