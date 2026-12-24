// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webkitgtk/synthetic_mouse_events.rs.

package webkitgtk

import (
	"math"
	"strconv"
	"strings"

	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
)

// setupSyntheticMouseEvents is setup. GTK numbers the buttons for back and forward 8 and 9, and WebKitGTK does not
// tell the page about them.
func setupSyntheticMouseEvents(webview ID) {
	sys.WidgetAddEvents(webview, native.Button1MotionMask|native.ButtonPressMask)

	state := new(backForwardState)
	for _, pressed := range []bool{true, false} {
		sys.OnButton(webview, pressed, func(event native.ButtonEvent) (inhibit bool) {
			defer recoverCallback("button event")
			var button backForwardState
			switch event.Button {
			case 8: // back button
				button = back
			case 9: // forward button
				button = forward
			default:
				return false
			}
			if pressed {
				state.set(button)
			} else {
				state.remove(button)
			}
			sys.ViewRunJavaScript(webview, createJSMouseEvent(webview, event, pressed, *state), nil)
			return true
		})
	}
}

// createJSMouseEvent is create_js_mouse_event.
func createJSMouseEvent(webview ID, event native.ButtonEvent, pressed bool, state backForwardState) string {
	eventName := "mouseup"
	if pressed {
		eventName = "mousedown"
	}
	// js equivalent https://developer.mozilla.org/en-US/docs/Web/API/MouseEvent/button
	button := 4
	if event.Button == 8 {
		button = 3
	}
	// The page's own coordinates: CSS pixels. A page zoom scales CSS pixels
	// against the widget's, so a point read off the widget alone can stand
	// past the page's edge, where `elementFromPoint` finds nothing.
	settings := sys.ViewSettings(webview)
	textOnly := settings != 0 && sys.SettingsZoomTextOnly(settings)
	zoom := sys.ViewZoomLevel(webview)
	if !(zoom > 0) || textOnly {
		zoom = 1
	}

	held := func(mask uint32) bool { return event.State&mask != 0 }
	buttons := 0
	for _, b := range []struct {
		held  bool
		value int
	}{
		{held(native.Button1Mask), 1}, // left button
		{held(native.Button3Mask), 2}, // right button
		{held(native.Button2Mask), 4}, // middle button
		{state.has(back), 8},          // back button
		{state.has(forward), 16},      // forward button
	} {
		if b.held {
			buttons += b.value
		}
	}
	detail := uint32(1)
	if event.ClickCount != nil {
		detail = *event.ClickCount
	}
	return strings.NewReplacer(
		"{event_name}", eventName,
		"{x}", number(event.X/zoom),
		"{y}", number(event.Y/zoom),
		"{detail}", strconv.FormatUint(uint64(detail), 10),
		"{ctrl_key}", strconv.FormatBool(held(native.ControlMask)),
		"{alt_key}", strconv.FormatBool(held(native.Mod1Mask)),
		"{shift_key}", strconv.FormatBool(held(native.ShiftMask)),
		"{meta_key}", strconv.FormatBool(held(native.SuperMask)),
		"{button}", strconv.Itoa(button),
		"{buttons}", strconv.Itoa(buttons),
	).Replace(jsMouseEvent)
}

// number is how Rust prints a float: never with an exponent.
func number(v float64) string {
	if math.IsInf(v, 0) {
		return strings.TrimPrefix(strings.ToLower(strconv.FormatFloat(v, 'f', -1, 64)), "+")
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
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

// backForwardState is BackForwardState: which of the two buttons are pressed.
type backForwardState uint8

const (
	back    backForwardState = 0b01
	forward backForwardState = 0b10
)

func (s *backForwardState) set(button backForwardState)     { *s |= button }
func (s *backForwardState) remove(button backForwardState)  { *s &^= button }
func (s backForwardState) has(button backForwardState) bool { return s&^button != s }
