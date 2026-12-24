// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

// Translated from tao 0.37.3, src/platform_impl/macos/app.rs.
package macos

import "github.com/choism4/gouri/internal/port/tao"

func (s *loopState) deviceEvents(kind uint, x, y float64, button uint32) {
	push := func(e tao.DeviceEvent) {
		s.QueueEvent(StaticEvent{Event: tao.EventDevice{DeviceId: tao.NewDeviceId(DeviceId{}), Event: e}})
	}
	switch kind {
	case 5, 6, 7, 27:
		if x != 0 {
			push(tao.DeviceEventMotion{Axis: 0, Value: x})
		}
		if y != 0 {
			push(tao.DeviceEventMotion{Axis: 1, Value: y})
		}
		if x != 0 || y != 0 {
			push(tao.DeviceEventMouseMotion{Delta: [2]float64{x, y}})
		}
	case 1, 3, 25:
		push(tao.DeviceEventButton{Button: button, State: tao.ElementStatePressed})
	case 2, 4, 26:
		push(tao.DeviceEventButton{Button: button, State: tao.ElementStateReleased})
	}
}

// applicationEvent is what sendEvent: looks at.
type applicationEvent struct {
	kind           uint
	flags          NSEventModifierFlags
	deltaX, deltaY float64
	button         uint32
}

// sendEvent handles sendEvent: of the application. The event goes on either to the key window
// or to the superclass.
func (s *loopState) sendEvent(e applicationEvent, toKeyWindow, toSuper func()) {
	if commandKeyUp(e.kind, e.flags) {
		toKeyWindow()
		return
	}
	s.deviceEvents(e.kind, e.deltaX, e.deltaY, e.button)
	toSuper()
}

// Command-key releases bypass normal application dispatch, including when
// there is no key window.
func commandKeyUp(kind uint, flags NSEventModifierFlags) bool {
	return kind == 11 && flags.Contains(NSEventModifierFlagCommand)
}
