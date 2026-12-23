// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/synthetic_mouse_events.rs. macOS only.

package wkwebview

import (
	"strconv"
	"strings"
)

func otherMouseDown(this, event ID) {
	if mac.EventType(event) == nsEventTypeOtherMouseDown {
		switch mac.EventButtonNumber(event) {
		case 3: // back button
			sys.WebViewEvaluateJavaScript(this, createJSClickScript(this, event, true, true), nil)
			return
		case 4: // forward button
			sys.WebViewEvaluateJavaScript(this, createJSClickScript(this, event, true, false), nil)
			return
		}
	}

	mac.ViewMouseDown(this, event)
}

func otherMouseUp(this, event ID) {
	if mac.EventType(event) == nsEventTypeOtherMouseUp {
		switch mac.EventButtonNumber(event) {
		case 3: // back button
			sys.WebViewEvaluateJavaScript(this, createJSClickScript(this, event, false, true), nil)
			return
		case 4: // forward button
			sys.WebViewEvaluateJavaScript(this, createJSClickScript(this, event, false, false), nil)
			return
		}
	}

	mac.ViewMouseUp(this, event)
}

// createJSClickScript is create_js_mouse_event.
func createJSClickScript(view, event ID, down, backButton bool) string {
	eventName := "mouseup"
	if down {
		eventName = "mousedown"
	}
	// js equivalent https://developer.mozilla.org/en-US/docs/Web/API/MouseEvent/button
	button := 4
	if backButton {
		button = 3
	}
	modsFlags := mac.EventModifierFlags(event)
	windowPoint := mac.EventLocationInWindow(event)
	viewPoint := mac.ViewConvertPointFromWindow(view, windowPoint)
	// The page's own coordinates: CSS pixels from the top left. A view that
	// is not flipped counts y from its bottom, and a page zoom scales CSS
	// pixels against the view's points, so a point read off the view alone
	// can stand past the page's edge, where elementFromPoint finds nothing.
	topDown := viewPoint.Y
	if !mac.ViewIsFlipped(view) {
		topDown = sys.ViewFrame(view).Size.Height - viewPoint.Y
	}
	zoom := mac.WebViewPageZoom(view)
	if !(zoom > 0) {
		zoom = 1
	}
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	has := func(flag uint) string { return strconv.FormatBool(modsFlags&flag != 0) }

	return strings.NewReplacer(
		"{event_name}", eventName,
		"{x}", number(viewPoint.X/zoom),
		"{y}", number(topDown/zoom),
		"{detail}", strconv.Itoa(mac.EventClickCount(event)),
		"{ctrl_key}", has(nsEventModifierFlagControl),
		"{alt_key}", has(nsEventModifierFlagOption),
		"{shift_key}", has(nsEventModifierFlagShift),
		"{meta_key}", has(nsEventModifierFlagCommand),
		"{button}", strconv.Itoa(button),
		// js equivalent https://developer.mozilla.org/en-US/docs/Web/API/MouseEvent/buttons
		"{buttons}", strconv.FormatUint(uint64(mac.PressedMouseButtons()), 10),
	).Replace(jsMouseEvent)
}

const jsMouseEvent = `(() => {
        const el = document.elementFromPoint({x},{y}) ?? document.documentElement;
        const ev = new MouseEvent('{event_name}', {
          view: window,
          button: {button},
          buttons: {buttons},
          x: {x},
          y: {y},
          bubbles: true,
          detail: {detail},
          cancelBubble: false,
          cancelable: true,
          clientX: {x},
          clientY: {y},
          composed: true,
          layerX: {x},
          layerY: {y},
          pageX: {x},
          pageY: {y},
          screenX: window.screenX + {x},
          screenY: window.screenY + {y},
          ctrlKey: {ctrl_key},
          metaKey: {meta_key},
          shiftKey: {shift_key},
          altKey: {alt_key},
        });
        el.dispatchEvent(ev)
        if (!ev.defaultPrevented && "{event_name}" === "mouseup") {
          if (ev.button === 3) {
            window.history.back();
          }
          if (ev.button === 4) {
            window.history.forward();
          }
        }
      })()`
