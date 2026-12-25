// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/platform_impl/macos/mod.rs: TrayTarget, and the functions about
// the mouse. The class itself is in appkit_darwin.go.

package macos

import (
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// trayTarget is TrayTargetIvars.
type trayTarget struct {
	id string
	// menu is 0 without a menu. It and statusItem are owned.
	menu, statusItem                  id
	menuOnLeftClick, menuOnRightClick bool
}

func (v *trayTarget) setMenu(kit appKit, menu id) {
	kit.retain(menu)
	old := v.menu
	v.menu = menu
	kit.release(old)
}

// newTrayTarget returns a new TaoTrayTarget, to be released.
func (b *Backend) newTrayTarget(trayID string, menu, statusItem id, menuOnLeftClick, menuOnRightClick bool, frame nsRect) id {
	target := b.kit.send(b.kit.class(classTrayTarget), "alloc")
	b.kit.retain(menu)
	b.kit.retain(statusItem)
	b.targets[target] = &trayTarget{id: trayID, menu: menu, statusItem: statusItem,
		menuOnLeftClick: menuOnLeftClick, menuOnRightClick: menuOnRightClick}
	return b.kit.send(target, "initWithFrame:", frame)
}

// nativeDealloc drops the instance variable, before dealloc of the superclass.
func (b *Backend) nativeDealloc(self id) {
	if v, ok := b.targets[self]; ok {
		delete(b.targets, self)
		b.kit.release(v.menu)
		b.kit.release(v.statusItem)
	}
}

// callback runs a method of the view. It holds the view, because the application may close the tray icon
// meanwhile, and keeps a panic from unwinding through Objective-C.
func (b *Backend) callback(self id, name sel, fn func(v *trayTarget)) {
	v, ok := b.targets[self]
	if !ok {
		return
	}
	b.kit.retain(self)
	defer b.kit.release(self)
	defer func() {
		if r := recover(); r != nil {
			slog.Error("trayicon: panic in a callback", "callback", string(name), "panic", r, "stack", string(debug.Stack()))
		}
	}()
	fn(v)
}

// middleButton is the buttonNumber of the middle button. Others send no events.
const middleButton = 2

var trayArea sel = func() sel { // scratch
	if os.Getenv("TRAY_BOUNDS") != "" {
		return "bounds"
	}
	return "frame"
}()

// nativeMouse is the nine methods for the mouse. It runs on the main thread, inside a pool.
func (b *Backend) nativeMouse(self id, name sel, event id) {
	println("TRAY", time.Now().UnixMilli(), string(name))
	b.callback(self, name, func(v *trayTarget) {
		click := func(button trayicon.MouseButton, state trayicon.MouseButtonState) {
			b.sendMouseEvent(v, event, trayicon.TrayIconEvent{Kind: trayicon.TrayIconEventClick, Button: button, ButtonState: state})
		}
		switch name {
		case "mouseDown:":
			click(trayicon.MouseButtonLeft, trayicon.MouseButtonStateDown)
			b.onTrayClick(v, trayicon.MouseButtonLeft)
		case "mouseUp:":
			if nsButton := b.kit.send(v.statusItem, "button"); nsButton != 0 {
				b.kit.send(nsButton, "highlight:", false)
			}
			click(trayicon.MouseButtonLeft, trayicon.MouseButtonStateUp)
		case "rightMouseDown:":
			click(trayicon.MouseButtonRight, trayicon.MouseButtonStateDown)
			b.onTrayClick(v, trayicon.MouseButtonRight)
		case "rightMouseUp:":
			click(trayicon.MouseButtonRight, trayicon.MouseButtonStateUp)
		case "otherMouseDown:":
			if b.kit.sendInt(event, "buttonNumber") == middleButton {
				click(trayicon.MouseButtonMiddle, trayicon.MouseButtonStateDown)
			}
		case "otherMouseUp:":
			if b.kit.sendInt(event, "buttonNumber") == middleButton {
				click(trayicon.MouseButtonMiddle, trayicon.MouseButtonStateUp)
			}
		case "mouseEntered:":
			b.sendMouseEvent(v, event, trayicon.TrayIconEvent{Kind: trayicon.TrayIconEventEnter})
		case "mouseExited:":
			b.sendMouseEvent(v, event, trayicon.TrayIconEvent{Kind: trayicon.TrayIconEventLeave})
		case "mouseMoved:":
			b.sendMouseEvent(v, event, trayicon.TrayIconEvent{Kind: trayicon.TrayIconEventMove})
		}
	})
}

const (
	trackingMouseEnteredAndExited uint64 = 0x01
	trackingMouseMoved            uint64 = 0x02
	trackingActiveAlways          uint64 = 0x80
	trackingInVisibleRect         uint64 = 0x200
)

// nativeUpdateTrackingAreas is updateTrackingAreas.
func (b *Backend) nativeUpdateTrackingAreas(self id) {
	b.callback(self, "updateTrackingAreas", func(*trayTarget) {
		areas := b.kit.send(self, "trackingAreas")
		for i := range b.kit.sendInt(areas, "count") {
			b.kit.send(self, "removeTrackingArea:", b.kit.send(areas, "objectAtIndex:", i))
		}

		b.kit.superUpdateTrackingAreas(self)

		options := trackingMouseEnteredAndExited | trackingMouseMoved | trackingActiveAlways | trackingInVisibleRect
		area := b.kit.send(b.kit.send(b.kit.class("NSTrackingArea"), "alloc"),
			"initWithRect:options:owner:userInfo:", nsRect{}, options, self, id(0))
		b.kit.send(self, "addTrackingArea:", area)
		b.kit.release(area)
	})
}

// updateDimensions is TrayTarget::update_dimensions: the view covers the button.
func (b *Backend) updateDimensions(target id) {
	button := b.kit.send(b.targets[target].statusItem, "button")
	if button == 0 {
		return // upstream panics
	}
	b.kit.send(target, "setFrame:", b.kit.sendRect(button, trayArea))
}

func (b *Backend) onTrayClick(v *trayTarget, button trayicon.MouseButton) {
	nsButton := b.kit.send(v.statusItem, "button")
	if nsButton == 0 {
		return // upstream panics
	}
	if v.menuOnRightClick && button == trayicon.MouseButtonRight || v.menuOnLeftClick && button == trayicon.MouseButtonLeft {
		if v.menu != 0 && b.kit.sendInt(v.menu, "numberOfItems") > 0 {
			b.popUp(v.statusItem, nsButton, v.menu)
			return
		}
	}
	b.kit.send(nsButton, "highlight:", true)
}

// getTrayRect returns an error where upstream panics: for a scale factor that dpi refuses.
func (b *Backend) getTrayRect(window id) (rect trayicon.Rect, err error) {
	frame := b.kit.sendRect(window, "frame")
	scaleFactor := b.kit.sendFloat(window, "backingScaleFactor")
	size, err := dpi.LogicalSize{Width: frame.size.width, Height: frame.size.height}.ToPhysicalU32(scaleFactor)
	if err != nil {
		return rect, err
	}
	position, err := dpi.LogicalPosition{
		X: frame.origin.x,
		Y: b.flipWindowScreenCoordinates(frame.origin.y) - frame.size.height,
	}.ToPhysicalF64(scaleFactor)
	return trayicon.Rect{Size: size, Position: position}, err
}

// sendMouseEvent fills in the rest of event and sends it. Without a window it sends nothing, where
// upstream panics.
func (b *Backend) sendMouseEvent(v *trayTarget, nsEvent id, event trayicon.TrayIconEvent) {
	event.Id = trayicon.NewTrayIconId(v.id)
	window := b.kit.send(nsEvent, "window")
	if window == 0 {
		slog.Error("trayicon: a mouse event without a window", "event", fmt.Sprint(event.Kind))
		return
	}

	var err error
	if event.Rect, err = b.getTrayRect(window); err == nil {
		mouseLocation := b.kit.sendPoint(b.kit.class("NSEvent"), "mouseLocation")
		scaleFactor := b.kit.sendFloat(window, "backingScaleFactor")
		event.Position, err = dpi.LogicalPosition{
			X: mouseLocation.x,
			Y: b.flipWindowScreenCoordinates(mouseLocation.y),
		}.ToPhysicalF64(scaleFactor)
	}
	if err != nil {
		slog.Error("trayicon: a mouse event without a position", "event", fmt.Sprint(event.Kind), "error", err)
		return
	}
	trayicon.SendTrayIconEvent(event)
}

// flipWindowScreenCoordinates turns a height from the bottom of the main display into one from its top,
// and back.
func (b *Backend) flipWindowScreenCoordinates(y float64) float64 {
	return float64(b.kit.mainDisplayPixelsHigh()) - y
}
