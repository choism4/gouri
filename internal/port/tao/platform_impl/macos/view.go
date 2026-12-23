// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/view.rs: what the window needs of
// it. That is the state, the traffic lights, drawing, the cursor rectangles and the
// position of the input method. Keyboard, mouse, text input and touch bar are slice M5; of
// the text input client there is what NSTextInputContext asks for without a key.

package macos

import (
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

	nsWindow          weakWindow
	cursorState       CursorState
	imeSpot           *NSPoint
	modifiers         tao.ModifiersState
	trackingRect      *int
	trafficLightInset *dpi.LogicalPosition
}

// newView returns an owned TaoView, or 0.
func newView(nsWindow ID) ID {
	view := sys.AllocTaoView()
	if view == 0 {
		return 0
	}
	views[view] = &ViewState{
		self:        view,
		nsWindow:    weakWindow{windows[nsWindow]},
		cursorState: CursorState{visible: true},
	}
	inited := sys.InitTaoView(view)
	if inited != view {
		moveState(views, view, inited, func(s *ViewState) { s.self = inited })
	}
	if inited == 0 {
		return 0
	}
	sys.ViewSetPostsFrameChangedNotifications(inited, true)
	sys.ViewObserveFrameChanges(inited)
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
	contentRect := sys.WindowContentRectForFrameRect(window, sys.WindowFrame(window))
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
	tag := sys.ViewAddTrackingRect(v.self, sys.ViewVisibleRect(v.self))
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
		defer sys.Release(window)
		if position := v.trafficLightInset; position != nil {
			insetTrafficLights(window, *position)
		}

		if v.nsWindow.closed() {
			return
		}

		appState.HandleRedraw(tao.NewWindowId(getWindowId(window)))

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
		if v.cursorState.visible {
			cursor = v.cursorState.cursor.load()
		} else {
			cursor = invisibleCursor()
		}
		if cursor != 0 {
			sys.ViewAddCursorRect(self, bounds, cursor)
			sys.Release(cursor)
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
		contentRect := sys.WindowContentRectForFrameRect(window, sys.WindowFrame(window))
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
