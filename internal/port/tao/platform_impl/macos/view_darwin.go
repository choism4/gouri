//go:build darwin && !ios

package macos

import (
	"unsafe"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

func init() { input = cocoaView{} }

type cocoaView struct{}
type cocoaEvent ID

func (cocoaView) Key(e ID) KeyEventSource { return cocoaEvent(e) }
func (e cocoaEvent) KeyCode() uint16      { return get[uint16](ID(e), "keyCode") }
func (e cocoaEvent) ModifierFlags() NSEventModifierFlags {
	return get[NSEventModifierFlags](ID(e), "modifierFlags")
}
func (e cocoaEvent) Characters() string { return viewString(send(ID(e), "characters")) }
func (e cocoaEvent) CharactersIgnoringModifiers() string {
	return viewString(send(ID(e), "charactersIgnoringModifiers"))
}

// UTF8String alone would truncate an embedded NUL. Copy while the object
// and the callback pool are live.
func viewString(s pureobjc.ID) string {
	if s == 0 {
		return ""
	}
	n := get[uint](ID(s), "lengthOfBytesUsingEncoding:", uint(4)) // NSUTF8StringEncoding
	p := get[*byte](ID(s), "UTF8String")
	if p == nil {
		return ""
	}
	return string(unsafe.Slice(p, n))
}
func (cocoaView) IsRepeat(e ID) bool { return get[bool](e, "isARepeat") }
func (cocoaView) Interpret(v, e ID)  { send(v, "interpretKeyEvents:", objc.NSArray(obj(e))) }
func (cocoaView) DiscardMarkedText(v ID) {
	context := owned(send(v, "inputContext"))
	if context != 0 {
		defer sys.Release(context)
		if state := views[v]; state != nil && state.live() {
			send(context, "discardMarkedText")
		}
	}
}
func (cocoaView) Window(v ID) ID                { return owned(send(v, "window")) }
func (cocoaView) IsFirstResponder(w, v ID) bool { return send(w, "firstResponder") == obj(v) }
func (cocoaView) SelectKeyView(w, v ID, back bool) {
	if back {
		send(w, "selectPreviousKeyView:", obj(v))
	} else {
		send(w, "selectNextKeyView:", obj(v))
	}
}
func (cocoaView) Location(v, e ID) NSPoint {
	return get[NSPoint](v, "convertPoint:fromView:", get[NSPoint](e, "locationInWindow"), obj(0))
}
func (cocoaView) PressedButtons() uint  { return get[uint](class("NSEvent"), "pressedMouseButtons") }
func (cocoaView) ButtonNumber(e ID) int { return get[int](e, "buttonNumber") }
func (cocoaView) Scrolling(e ID) (float64, float64, bool) {
	return get[float64](e, "scrollingDeltaX"), get[float64](e, "scrollingDeltaY"), get[bool](e, "hasPreciseScrollingDeltas")
}
func (cocoaView) Phase(e ID) uint { return get[uint](e, "phase") }
func (cocoaView) Pressure(e ID) (float32, int64) {
	return get[float32](e, "pressure"), get[int64](e, "stage")
}

func viewText(self ID, name string, s pureobjc.ID, fn func(*ViewState, string)) {
	enterView(self, name, func(v *ViewState) {
		if !v.live() {
			return
		}
		if isKind(s, "NSAttributedString") {
			s = send(ID(s), "string")
		} else if !isKind(s, "NSString") {
			return
		}
		text := viewString(s)
		if v.live() {
			fn(v, text)
		}
	})
}

// Return the autoreleased array in the caller's pool, after enterView pops its own.
func viewValidAttributes(self ID) (result pureobjc.ID) {
	defer recoverCallback("validAttributesForMarkedText")
	enterView(self, "validAttributesForMarkedText", func(*ViewState) { result = send(class("NSArray"), "new") })
	if result != 0 {
		return send(ID(result), "autorelease")
	}
	return 0
}

func viewMethods(method func(string, any) pureobjc.MethodDef, notified func(string, func(ID)) pureobjc.MethodDef) []pureobjc.MethodDef {
	type id = pureobjc.ID
	type sel = pureobjc.SEL
	methods := []pureobjc.MethodDef{
		method("viewDidMoveToWindow", func(self id, _ sel) { viewDidMoveToWindow(ID(self)) }),
		notified("frameDidChange:", viewFrameDidChange),
		method("drawRect:", func(self id, _ sel, _ objc.NSRect) { viewDrawRect(ID(self)) }),
		method("acceptsFirstResponder", func(self id, _ sel) bool { return viewAcceptsFirstResponder(ID(self)) }),
		method("resetCursorRects", func(self id, _ sel) { viewResetCursorRects(ID(self)) }),
		method("selectedRange", func(self id, _ sel) NSRange { return viewSelectedRange(ID(self)) }),
		method("validAttributesForMarkedText", func(self id, _ sel) id { return viewValidAttributes(ID(self)) }),
		method("attributedSubstringForProposedRange:actualRange:", func(_ id, _ sel, _ NSRange, _ uintptr) id { return obj(viewAttributedSubstring()) }),
		method("characterIndexForPoint:", func(self id, _ sel, p NSPoint) uint { return viewCharacterIndexForPoint(ID(self), p) }),
		method("firstRectForCharacterRange:actualRange:", func(self id, _ sel, _ NSRange, _ uintptr) NSRect {
			return viewFirstRectForCharacterRange(ID(self))
		}),

		method("touchBar", func(id, sel) id { return obj(viewTouchBar()) }),
		method("_wantsKeyDownForEvent:", func(id, sel, id) bool { return viewWantsKeyDownForEvent() }),
		method("acceptsFirstMouse:", func(id, sel, id) bool { return viewAcceptsFirstMouse() }),
		method("hasMarkedText", func(self id, _ sel) (has bool) {
			enterView(ID(self), "hasMarkedText", func(v *ViewState) { has = v.hasMarkedText() })
			return
		}),
		method("markedRange", func(self id, _ sel) NSRange {
			r := emptyRange
			enterView(ID(self), "markedRange", func(v *ViewState) { r = v.markedRange() })
			return r
		}),
		method("setMarkedText:selectedRange:replacementRange:", func(self id, _ sel, s id, _, _ NSRange) {
			viewText(ID(self), "setMarkedText:selectedRange:replacementRange:", s, (*ViewState).setMarkedText)
		}),
		method("unmarkText", func(self id, _ sel) { enterView(ID(self), "unmarkText", (*ViewState).unmarkText) }),
		method("insertText:replacementRange:", func(self id, _ sel, s id, _ NSRange) {
			viewText(ID(self), "insertText:replacementRange:", s, (*ViewState).insertText)
		}),
		method("doCommandBySelector:", func(self id, _, _ sel) { enterView(ID(self), "doCommandBySelector:", (*ViewState).doCommandBySelector) }),
	}
	for name := range viewEvents {
		methods = append(methods, method(name, func(self id, _ sel, e id) { viewEvent(ID(self), name, ID(e)) }))
	}
	return methods
}
