// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/view.rs.

package macos

import (
	"math"
	"strings"
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// CursorState says how the pointer looks over the view.
type CursorState struct {
	visible bool
	cursor  Cursor
}

// ViewState is the state of a TaoView. Main thread only, so the cursor state needs no
// mutex as upstream's has.
type ViewState struct {
	self ID // the view that has this state; not retained

	nsWindow     weakWindow
	cursorState  CursorState
	imeSpot      *NSPoint
	modifiers    tao.ModifiersState
	trackingRect *int
	// The only observation tao makes of the copy of the attributed string
	// is its UTF-16 length. Never keep an AppKit string past the callback.
	markedLength                             uint
	inIMEPreedit, keyTriggeredIME, isKeyDown bool
	physModifiers                            map[tao.KeyCodeKind]bool
	trafficLightInset                        *dpi.LogicalPosition
}

// newView returns an owned TaoView, or 0.
func newView(nsWindow ID) ID {
	view := sys.AllocTaoView()
	if view == 0 {
		return 0
	}
	views[view] = &ViewState{
		self:          view,
		physModifiers: make(map[tao.KeyCodeKind]bool),
		nsWindow:      weakWindow{windows[nsWindow]},
		cursorState:   CursorState{visible: true},
	}
	inited := sys.InitTaoView(view)
	if inited != view {
		moveState(views, view, inited, func(s *ViewState) { s.self = inited })
	}
	if inited == 0 {
		return 0
	}
	sys.ViewSetPostsFrameChangedNotifications(inited, true)
	if v := views[inited]; v != nil && v.live() {
		sys.ViewObserveFrameChanges(inited)
	}
	return inited
}

func (v *ViewState) scaleFactor() float64 {
	window := v.nsWindow.load()
	if window == 0 {
		return 1
	}
	defer sys.Release(window)
	return sys.WindowBackingScaleFactor(window)
}

// setImePosition tells the input method where the text cursor is. Upstream panics if the
// window is gone.
func (v *ViewState) setImePosition(inputContext ID, x, y float64) {
	window := v.nsWindow.load()
	if window == 0 {
		return
	}
	defer sys.Release(window)
	frame := sys.WindowFrame(window)
	if !v.live() {
		return
	}
	contentRect := sys.WindowContentRectForFrameRect(window, frame)
	if !v.live() {
		return
	}
	baseX := contentRect.Origin.X
	baseY := contentRect.Origin.Y + contentRect.Size.Height
	v.imeSpot = &NSPoint{X: baseX + x, Y: baseY - y}
	sys.InputContextInvalidateCharacterCoordinates(inputContext)
}

// resetTrackingRect is the body of viewDidMoveToWindow and frameDidChange:.
func (v *ViewState) resetTrackingRect() {
	if tag := v.trackingRect; tag != nil {
		v.trackingRect = nil
		sys.ViewRemoveTrackingRect(v.self, *tag)
	}
	if !v.live() {
		return
	}
	rect := sys.ViewVisibleRect(v.self)
	if !v.live() {
		return
	}
	tag := sys.ViewAddTrackingRect(v.self, rect)
	v.trackingRect = &tag
}

// viewDidMoveToWindow handles viewDidMoveToWindow.
func viewDidMoveToWindow(self ID) {
	enterView(self, "viewDidMoveToWindow", (*ViewState).resetTrackingRect)
}

// viewFrameDidChange handles frameDidChange:.
func viewFrameDidChange(self ID) {
	enterView(self, "frameDidChange:", (*ViewState).resetTrackingRect)
}

// viewDrawRect handles drawRect:.
func viewDrawRect(self ID) {
	enterView(self, "drawRect:", func(v *ViewState) {
		window := v.nsWindow.load()
		if window == 0 {
			return
		}
		id := tao.NewWindowId(getWindowId(window))
		func() {
			defer sys.Release(window)
			if position := v.trafficLightInset; position != nil {
				insetTrafficLights(window, *position)
			}
		}()

		if !v.live() {
			return
		}

		appState.HandleRedraw(id)

		// This is a direct subclass of NSView, no need to call superclass' drawRect:
	})
}

// viewAcceptsFirstResponder handles acceptsFirstResponder.
func viewAcceptsFirstResponder(ID) bool { return true }

// viewResetCursorRects handles resetCursorRects.
func viewResetCursorRects(self ID) {
	enterView(self, "resetCursorRects", func(v *ViewState) {
		bounds := sys.ViewBounds(self)
		var cursor ID
		if !v.live() {
			return
		}
		if v.cursorState.visible {
			cursor = v.cursorState.cursor.load()
		} else {
			cursor = invisibleCursor()
		}
		if cursor != 0 {
			defer sys.Release(cursor)
			if v.live() {
				sys.ViewAddCursorRect(self, bounds, cursor)
			}
		}
	})
}

// The methods of NSTextInputClient that do not depend on a key. The view has to have all of
// them, since AppKit raises an exception when it creates an input context for another one.

var emptyRange = NSRange{Location: NSNotFound}

// viewSelectedRange handles selectedRange.
func viewSelectedRange(ID) NSRange { return emptyRange }

// viewCharacterIndexForPoint handles characterIndexForPoint:.
func viewCharacterIndexForPoint(ID, NSPoint) uint { return 0 }

// viewFirstRectForCharacterRange handles firstRectForCharacterRange:actualRange:. Upstream
// panics if the window is gone.
func viewFirstRectForCharacterRange(self ID) (rect NSRect) {
	enterView(self, "firstRectForCharacterRange:actualRange:", func(v *ViewState) {
		if v.imeSpot != nil {
			rect.Origin = *v.imeSpot
			return
		}
		window := v.nsWindow.load()
		if window == 0 {
			return
		}
		defer sys.Release(window)
		frame := sys.WindowFrame(window)
		if !v.live() {
			return
		}
		contentRect := sys.WindowContentRectForFrameRect(window, frame)
		if !v.live() {
			return
		}
		rect.Origin = NSPoint{X: contentRect.Origin.X, Y: bottomLeftToTopLeft(contentRect)}
	})
	return rect
}

// insetTrafficLights moves the three buttons of the title bar. Upstream panics when a
// window has none of them; here it then does nothing.
func insetTrafficLights(window ID, position dpi.LogicalPosition) {
	x, y := position.X, position.Y

	close := sys.WindowStandardWindowButton(window, NSWindowCloseButton)
	defer sys.Release(close)
	miniaturize := sys.WindowStandardWindowButton(window, NSWindowMiniaturizeButton)
	defer sys.Release(miniaturize)
	zoom := sys.WindowStandardWindowButton(window, NSWindowZoomButton)
	defer sys.Release(zoom)
	if close == 0 || miniaturize == 0 || zoom == 0 {
		return
	}

	titleBarView := sys.ViewSuperview(close)
	if titleBarView == 0 {
		return
	}
	defer sys.Release(titleBarView)
	titleBarContainerView := sys.ViewSuperview(titleBarView)
	if titleBarContainerView == 0 {
		return
	}
	defer sys.Release(titleBarContainerView)

	closeRect := sys.ViewFrame(close)
	titleBarFrameHeight := closeRect.Size.Height + y
	titleBarRect := sys.ViewFrame(titleBarContainerView)
	titleBarRect.Size.Height = titleBarFrameHeight
	titleBarRect.Origin.Y = sys.WindowFrame(window).Size.Height - titleBarFrameHeight
	sys.ViewSetFrame(titleBarContainerView, titleBarRect)

	spaceBetween := sys.ViewFrame(miniaturize).Origin.X - closeRect.Origin.X

	for i, button := range []ID{close, miniaturize, zoom} {
		rect := sys.ViewFrame(button)
		rect.Origin.X = x + float64(i)*spaceBetween
		sys.ViewSetFrameOrigin(button, rect.Origin)
	}
}

// reapplyTrafficLightInset re-applies the custom traffic light inset stored on the view,
// if one was set. AppKit resets the buttons to their default position on some events
// (title change, leaving fullscreen) without triggering a `drawRect:`, so callers use this
// to restore the configured position afterwards (#13044, #15451).
func reapplyTrafficLightInset(nsWindow, nsView ID) {
	view, ok := views[nsView]
	if !ok {
		return
	}
	if position := view.trafficLightInset; position != nil {
		insetTrafficLights(nsWindow, *position)
	}
}

// live also rejects reuse of a native window address. AppState may run
// application code synchronously and close the window at any queue point.
func (v *ViewState) live() bool {
	s := v.nsWindow.state
	return s != nil && !s.closed && windows[s.self] == s
}

var viewDevice = tao.NewDeviceId(DeviceId{})

func (v *ViewState) emit(event tao.WindowEvent) bool {
	if !v.live() {
		return false
	}
	w := v.nsWindow.load()
	if w == 0 {
		return false
	}
	id := tao.NewWindowId(getWindowId(w))
	sys.Release(w)
	if !v.live() {
		return false
	}
	appState.QueueEvent(StaticEvent{Event: tao.EventWindow{WindowId: id, Event: event}})
	return v.live()
}

func isArrowKey(k tao.KeyCode) bool {
	switch k.Kind() {
	case tao.KeyCodeKindArrowUp, tao.KeyCodeKindArrowDown, tao.KeyCodeKindArrowLeft, tao.KeyCodeKindArrowRight:
		return true
	}
	return false
}

func (v *ViewState) updatePotentiallyStaleModifiers(e KeyEventSource) bool {
	if !v.live() {
		return false
	}
	mods := EventMods(e)
	if v.modifiers == mods {
		return v.live()
	}
	v.modifiers = mods
	return v.emit(tao.WindowEventModifiersChanged{Modifiers: mods})
}

func (v *ViewState) keyboardInput(k tao.KeyEvent) {
	v.emit(tao.WindowEventKeyboardInput{DeviceId: viewDevice, Event: k})
}

func (v *ViewState) keyDown(event ID) {
	repeat := input.IsRepeat(event)
	e := input.Key(event)
	if !v.updatePotentiallyStaleModifiers(e) {
		return
	}
	pass := !repeat || !v.isKeyDown
	if pass {
		v.markedLength = 0
		v.keyTriggeredIME = false
		// Synchronously calls back into the text client, possibly more than once.
		input.Interpret(v.self, event)
		if !v.live() {
			return
		}
	}
	k := CreateKeyEvent(e, true, repeat, v.keyTriggeredIME, nil)
	if pass && v.inIMEPreedit && !v.keyTriggeredIME && !isArrowKey(k.PhysicalKey) {
		v.unmarkText()
		v.inIMEPreedit = false
	}
	v.keyboardInput(k)
}

func (v *ViewState) keyUp(event ID) {
	v.isKeyDown = false
	e := input.Key(event)
	if v.updatePotentiallyStaleModifiers(e) {
		v.keyboardInput(CreateKeyEvent(e, false, false, false, nil))
	}
}

func (v *ViewState) flagsChanged(event ID) {
	e := input.Key(event)
	sc := GetScancode(e)
	override := tao.NewKeyCode(tao.KeyCodeKindSuperLeft)
	base := CreateKeyEvent(e, false, false, false, &override)
	var pending []tao.KeyEvent
	// process_event! updates both sets before dispatch. A zero scancode
	// (KeyA) tests the original code for membership before substituting each side.
	process := func(mod tao.ModifiersState, mask NSEventModifierFlags, target tao.KeyCodeKind) {
		active := e.ModifierFlags().Contains(mask)
		actual := KeyCodeFromScancode(uint32(sc)).Kind()
		was := v.physModifiers[actual]
		if actual != tao.KeyCodeKindKeyA && actual != target {
			return
		}
		pressed := active && !(actual == target && was)
		if pressed == was {
			return
		}
		k := base
		if pressed {
			k.State = tao.ElementStatePressed
		}
		k.PhysicalKey = tao.NewKeyCode(target)
		k.LogicalKey = CodeToKey(k.PhysicalKey, sc)
		pending = append(pending, k)
		v.physModifiers[target] = pressed
		v.modifiers.Set(mod, active)
	}
	process(tao.ModifiersStateShift, NSEventModifierFlagShift, tao.KeyCodeKindShiftLeft)
	process(tao.ModifiersStateShift, NSEventModifierFlagShift, tao.KeyCodeKindShiftRight)
	process(tao.ModifiersStateControl, NSEventModifierFlagControl, tao.KeyCodeKindControlLeft)
	process(tao.ModifiersStateControl, NSEventModifierFlagControl, tao.KeyCodeKindControlRight)
	process(tao.ModifiersStateAlt, NSEventModifierFlagOption, tao.KeyCodeKindAltLeft)
	process(tao.ModifiersStateAlt, NSEventModifierFlagOption, tao.KeyCodeKindAltRight)
	process(tao.ModifiersStateSuper, NSEventModifierFlagCommand, tao.KeyCodeKindSuperLeft)
	process(tao.ModifiersStateSuper, NSEventModifierFlagCommand, tao.KeyCodeKindSuperRight)
	for _, k := range pending {
		v.keyboardInput(k)
		if !v.live() {
			return
		}
	}
	v.emit(tao.WindowEventModifiersChanged{Modifiers: v.modifiers})
}

func (v *ViewState) insertTab(back bool) {
	w := input.Window(v.self)
	if w == 0 {
		return
	}
	defer sys.Release(w)
	if v.live() && input.IsFirstResponder(w, v.self) && v.live() {
		input.SelectKeyView(w, v.self, back)
	}
}

func (v *ViewState) cancelOperation() {
	event := sys.AppCurrentEvent()
	if event == 0 {
		return
	}
	defer sys.Release(event)
	e := input.Key(event)
	if v.updatePotentiallyStaleModifiers(e) {
		period := KeyCodeFromScancode(0x2f)
		v.keyboardInput(CreateKeyEvent(e, true, false, false, &period))
	}
}

func isCorporateCharacter(c rune) bool {
	return c >= 0xf700 && c <= 0xf747 ||
		c >= 0xf802 && c <= 0xf850 ||
		c == 0xf85c || c == 0xf85d ||
		c >= 0xf85f && c <= 0xf86b ||
		c >= 0xf870 && c <= 0xf8ff
}

func (v *ViewState) hasMarkedText() bool { return v.markedLength > 0 }

func (v *ViewState) markedRange() NSRange {
	if !v.hasMarkedText() {
		return emptyRange
	}
	// tao subtracts one, even for a single BMP character.
	return NSRange{Length: v.markedLength - 1}
}

func (v *ViewState) setMarkedText(text string) {
	v.markedLength = 0
	for _, r := range text {
		v.markedLength += uint(utf16.RuneLen(r))
	}
	v.inIMEPreedit = true
	v.keyTriggeredIME = true
}

func (v *ViewState) unmarkText() {
	v.markedLength = 0
	if v.live() {
		input.DiscardMarkedText(v.self)
	}
}

func (v *ViewState) insertText(text string) {
	text = strings.Map(func(c rune) rune {
		if isCorporateCharacter(c) {
			return -1
		}
		return c
	}, text)
	v.isKeyDown = true
	if v.emit(tao.WindowEventReceivedImeText{Text: text}) && v.inIMEPreedit {
		v.inIMEPreedit = false
		v.keyTriggeredIME = true
	}
}

// tao deliberately leaves the old ReceivedCharacter implementation commented out.
func (v *ViewState) doCommandBySelector() {}

func otherMouseButton(n int) tao.MouseButton {
	if n == 2 {
		return tao.MouseButtonMiddle{}
	}
	return tao.MouseButtonOther{Button: uint16(n)}
}

func (v *ViewState) mouseMotion(event ID) {
	p := input.Location(v.self, event)
	if !v.live() {
		return
	}
	size := sys.ViewFrame(v.self).Size
	if !v.live() {
		return
	}
	if (math.Signbit(p.X) || math.Signbit(p.Y) || p.X > size.Width || p.Y > size.Height) && input.PressedButtons() == 0 {
		return
	}
	e := input.Key(event)
	if !v.updatePotentiallyStaleModifiers(e) {
		return
	}
	pos, err := (dpi.LogicalPosition{X: p.X, Y: size.Height - p.Y}).ToPhysicalF64(v.scaleFactor())
	if err == nil {
		v.emit(tao.WindowEventCursorMoved{DeviceId: viewDevice, Position: pos, Modifiers: EventMods(e)})
	}
}

func (v *ViewState) mouseClick(event ID, button tao.MouseButton, state tao.ElementState) {
	v.mouseMotion(event)
	if !v.live() {
		return
	}
	if button == nil {
		button = otherMouseButton(input.ButtonNumber(event))
	}
	e := input.Key(event)
	if v.updatePotentiallyStaleModifiers(e) {
		v.emit(tao.WindowEventMouseInput{DeviceId: viewDevice, Button: button, State: state, Modifiers: EventMods(e)})
	}
}

func (v *ViewState) scrollWheel(event ID) {
	v.mouseMotion(event)
	if !v.live() {
		return
	}
	x, y, precise := input.Scrolling(event)
	var delta tao.MouseScrollDelta = tao.MouseScrollDeltaLineDelta{X: float32(-x), Y: float32(y)}
	if precise {
		p, err := (dpi.LogicalPosition{X: -x, Y: y}).ToPhysicalF64(v.scaleFactor())
		if err != nil || !v.live() {
			return
		}
		delta = tao.MouseScrollDeltaPixelDelta{Position: p}
	}
	phase := tao.TouchPhaseMoved
	switch input.Phase(event) {
	case 1, 32:
		phase = tao.TouchPhaseStarted // Began, MayBegin
	case 8:
		phase = tao.TouchPhaseEnded
	}
	e := input.Key(event)
	if !v.updatePotentiallyStaleModifiers(e) {
		return
	}
	wheel := tao.WindowEventMouseWheel{DeviceId: viewDevice, Delta: delta, Phase: phase, Modifiers: EventMods(e)}
	appState.QueueEvent(StaticEvent{Event: tao.EventDevice{DeviceId: viewDevice, Event: tao.DeviceEventMouseWheel{Delta: delta}}})
	v.emit(wheel)
}

func (v *ViewState) pressureChange(event ID) {
	v.mouseMotion(event)
	if !v.live() {
		return
	}
	pressure, stage := input.Pressure(event)
	v.emit(tao.WindowEventTouchpadPressure{DeviceId: viewDevice, Pressure: pressure, Stage: stage})
}

func viewTouchBar() ID               { return 0 }
func viewAcceptsFirstMouse() bool    { return true }
func viewWantsKeyDownForEvent() bool { return true }
func viewAttributedSubstring() ID    { return 0 }

// Each of these selectors takes a single borrowed object.
var viewEvents = map[string]func(*ViewState, ID){
	"keyDown:":                 (*ViewState).keyDown,
	"keyUp:":                   (*ViewState).keyUp,
	"flagsChanged:":            (*ViewState).flagsChanged,
	"insertTab:":               func(v *ViewState, _ ID) { v.insertTab(false) },
	"insertBackTab:":           func(v *ViewState, _ ID) { v.insertTab(true) },
	"cancelOperation:":         func(v *ViewState, _ ID) { v.cancelOperation() },
	"mouseDown:":               func(v *ViewState, e ID) { v.mouseClick(e, tao.MouseButtonLeft{}, tao.ElementStatePressed) },
	"mouseUp:":                 func(v *ViewState, e ID) { v.mouseClick(e, tao.MouseButtonLeft{}, tao.ElementStateReleased) },
	"rightMouseDown:":          func(v *ViewState, e ID) { v.mouseClick(e, tao.MouseButtonRight{}, tao.ElementStatePressed) },
	"rightMouseUp:":            func(v *ViewState, e ID) { v.mouseClick(e, tao.MouseButtonRight{}, tao.ElementStateReleased) },
	"otherMouseDown:":          func(v *ViewState, e ID) { v.mouseClick(e, nil, tao.ElementStatePressed) },
	"otherMouseUp:":            func(v *ViewState, e ID) { v.mouseClick(e, nil, tao.ElementStateReleased) },
	"mouseMoved:":              (*ViewState).mouseMotion,
	"mouseDragged:":            (*ViewState).mouseMotion,
	"rightMouseDragged:":       (*ViewState).mouseMotion,
	"otherMouseDragged:":       (*ViewState).mouseMotion,
	"mouseEntered:":            (*ViewState).mouseEntered,
	"mouseExited:":             (*ViewState).mouseExited,
	"scrollWheel:":             (*ViewState).scrollWheel,
	"pressureChangeWithEvent:": (*ViewState).pressureChange,
}

func viewEvent(self ID, name string, event ID) {
	enterView(self, name, func(v *ViewState) {
		if v.live() {
			viewEvents[name](v, event)
		}
	})
}

func (v *ViewState) mouseEntered(_ ID) { v.emit(tao.WindowEventCursorEntered{DeviceId: viewDevice}) }

func (v *ViewState) mouseExited(_ ID) { v.emit(tao.WindowEventCursorLeft{DeviceId: viewDevice}) }
