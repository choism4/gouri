// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/event.rs.
//
// Missing / deferred items:
// - Event::SceneRequested is iOS-only and references objc2 types; not translated.
// - Generic user event type T is dropped per port/ARCHITECTURE.md; EventUser
//   holds any until the runtime message type replaces it.
// - KeyCode, Key, KeyLocation and ModifiersState are minimal placeholders
//   until tao/src/keyboard.rs is translated.
// - url::Url is represented by net/url.URL pointer.

package tao

import (
	"fmt"
	"math"
	"net/url"
	"time"
)

// Placeholder types for items declared in tao/src/keyboard.rs (not in slice 3).

// KeyCode is a placeholder for tao::keyboard::KeyCode.
type KeyCode int

// Key is a placeholder for tao::keyboard::Key.
type Key any

// KeyLocation is a placeholder for tao::keyboard::KeyLocation.
type KeyLocation int

// ModifiersState is a placeholder for tao::keyboard::ModifiersState.
type ModifiersState uint32

// PlatformDeviceId is the platform_impl::DeviceId interface consumed by
// DeviceId.
type PlatformDeviceId interface {
	fmt.Stringer
	Equal(other PlatformDeviceId) bool
	Compare(other PlatformDeviceId) int
	isPlatformDeviceId()
}

// PlatformKeyEventExtra is the platform_impl::KeyEventExtra interface consumed
// by KeyEvent.
type PlatformKeyEventExtra interface {
	TextWithAllModifiers() (string, bool)
	KeyWithoutModifiers() Key
}

// Event describes a generic event.
// It is a closed set of Event* structs matching tao::event::Event.
type Event interface {
	isEvent()
	// CloneStatic clones a static event. For an event containing
	// WindowEventScaleFactorChanged (non-static), returns (nil, false) instead
	// of panicking like upstream unreachable!.
	CloneStatic() (Event, bool)
	// MapNonuserEvent returns (ev, true) for non-user events, and (nil, false)
	// for EventUser (matching Ok(...) vs Err(self)).
	MapNonuserEvent() (Event, bool)
	// ToStatic converts the event to a static event, returning (nil, false) if
	// it contains a non-static reference (WindowEventScaleFactorChanged).
	ToStatic() (Event, bool)
}

// EventNewEvents is Event::NewEvents(StartCause).
type EventNewEvents struct {
	Cause StartCause
}

func (EventNewEvents) isEvent() {}

func (e EventNewEvents) CloneStatic() (Event, bool)     { return e, true }
func (e EventNewEvents) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventNewEvents) ToStatic() (Event, bool)        { return e, true }

// EventWindow is Event::WindowEvent { window_id, event }.
type EventWindow struct {
	WindowId WindowId
	Event    WindowEvent
}

func (EventWindow) isEvent() {}

func (e EventWindow) CloneStatic() (Event, bool) {
	if e.Event == nil {
		return nil, false
	}
	cloned, ok := e.Event.CloneStatic()
	if !ok {
		return nil, false
	}
	return EventWindow{WindowId: e.WindowId, Event: cloned}, true
}

func (e EventWindow) MapNonuserEvent() (Event, bool) { return e, true }

func (e EventWindow) ToStatic() (Event, bool) {
	if e.Event == nil {
		return nil, false
	}
	static, ok := e.Event.ToStatic()
	if !ok {
		return nil, false
	}
	return EventWindow{WindowId: e.WindowId, Event: static}, true
}

// EventDevice is Event::DeviceEvent { device_id, event }.
type EventDevice struct {
	DeviceId DeviceId
	Event    DeviceEvent
}

func (EventDevice) isEvent() {}

func (e EventDevice) CloneStatic() (Event, bool)     { return e, true }
func (e EventDevice) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventDevice) ToStatic() (Event, bool)        { return e, true }

// EventUser is Event::UserEvent(T).
type EventUser struct {
	Event any
}

func (EventUser) isEvent() {}

func (e EventUser) CloneStatic() (Event, bool)     { return e, true }
func (e EventUser) MapNonuserEvent() (Event, bool) { return nil, false }
func (e EventUser) ToStatic() (Event, bool)        { return e, true }

// EventMainEventsCleared is Event::MainEventsCleared.
type EventMainEventsCleared struct{}

func (EventMainEventsCleared) isEvent() {}

func (e EventMainEventsCleared) CloneStatic() (Event, bool)     { return e, true }
func (e EventMainEventsCleared) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventMainEventsCleared) ToStatic() (Event, bool)        { return e, true }

// EventRedrawRequested is Event::RedrawRequested(WindowId).
type EventRedrawRequested struct {
	WindowId WindowId
}

func (EventRedrawRequested) isEvent() {}

func (e EventRedrawRequested) CloneStatic() (Event, bool)     { return e, true }
func (e EventRedrawRequested) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventRedrawRequested) ToStatic() (Event, bool)        { return e, true }

// EventRedrawEventsCleared is Event::RedrawEventsCleared.
type EventRedrawEventsCleared struct{}

func (EventRedrawEventsCleared) isEvent() {}

func (e EventRedrawEventsCleared) CloneStatic() (Event, bool)     { return e, true }
func (e EventRedrawEventsCleared) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventRedrawEventsCleared) ToStatic() (Event, bool)        { return e, true }

// EventLoopDestroyed is Event::LoopDestroyed.
type EventLoopDestroyed struct{}

func (EventLoopDestroyed) isEvent() {}

func (e EventLoopDestroyed) CloneStatic() (Event, bool)     { return e, true }
func (e EventLoopDestroyed) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventLoopDestroyed) ToStatic() (Event, bool)        { return e, true }

// EventOpened is Event::Opened { urls }.
type EventOpened struct {
	URLs []*url.URL
}

func (EventOpened) isEvent() {}

func (e EventOpened) CloneStatic() (Event, bool) {
	if e.URLs == nil {
		return EventOpened{}, true
	}
	urls := make([]*url.URL, len(e.URLs))
	for i, u := range e.URLs {
		if u != nil {
			cp := *u
			urls[i] = &cp
		}
	}
	return EventOpened{URLs: urls}, true
}

func (e EventOpened) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventOpened) ToStatic() (Event, bool)        { return e, true }

// EventReopen is Event::Reopen { has_visible_windows }.
type EventReopen struct {
	HasVisibleWindows bool
}

func (EventReopen) isEvent() {}

func (e EventReopen) CloneStatic() (Event, bool)     { return e, true }
func (e EventReopen) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventReopen) ToStatic() (Event, bool)        { return e, true }

// StartCause describes the reason the event loop is resuming.
type StartCause interface {
	isStartCause()
}

// StartCauseResumeTimeReached is StartCause::ResumeTimeReached.
type StartCauseResumeTimeReached struct {
	Start           time.Time
	RequestedResume time.Time
}

func (StartCauseResumeTimeReached) isStartCause() {}

// StartCauseWaitCancelled is StartCause::WaitCancelled.
type StartCauseWaitCancelled struct {
	Start           time.Time
	RequestedResume *time.Time
}

func (StartCauseWaitCancelled) isStartCause() {}

// StartCausePoll is StartCause::Poll.
type StartCausePoll struct{}

func (StartCausePoll) isStartCause() {}

// StartCauseInit is StartCause::Init.
type StartCauseInit struct{}

func (StartCauseInit) isStartCause() {}

// WindowEvent describes an event from a Window.
type WindowEvent interface {
	isWindowEvent()
	// CloneStatic clones a static WindowEvent. For WindowEventScaleFactorChanged
	// it returns (nil, false) instead of panicking like upstream unreachable!.
	CloneStatic() (WindowEvent, bool)
	// ToStatic converts the WindowEvent to a static event, returning (nil, false)
	// for WindowEventScaleFactorChanged.
	ToStatic() (WindowEvent, bool)
}

// WindowEventResized is WindowEvent::Resized(PhysicalSize<u32>).
type WindowEventResized struct{ Size PhysicalSize }

func (WindowEventResized) isWindowEvent()                     {}
func (e WindowEventResized) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventResized) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventMoved is WindowEvent::Moved(PhysicalPosition<i32>).
type WindowEventMoved struct{ Position PhysicalPosition }

func (WindowEventMoved) isWindowEvent()                     {}
func (e WindowEventMoved) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventMoved) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventCloseRequested is WindowEvent::CloseRequested.
type WindowEventCloseRequested struct{}

func (WindowEventCloseRequested) isWindowEvent()                     {}
func (e WindowEventCloseRequested) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventCloseRequested) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventDestroyed is WindowEvent::Destroyed.
type WindowEventDestroyed struct{}

func (WindowEventDestroyed) isWindowEvent()                     {}
func (e WindowEventDestroyed) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventDestroyed) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventStarted is WindowEvent::Started.
type WindowEventStarted struct{}

func (WindowEventStarted) isWindowEvent()                     {}
func (e WindowEventStarted) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventStarted) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventSuspended is WindowEvent::Suspended.
type WindowEventSuspended struct{}

func (WindowEventSuspended) isWindowEvent()                     {}
func (e WindowEventSuspended) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventSuspended) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventResumed is WindowEvent::Resumed.
type WindowEventResumed struct{}

func (WindowEventResumed) isWindowEvent()                     {}
func (e WindowEventResumed) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventResumed) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventStopped is WindowEvent::Stopped.
type WindowEventStopped struct{}

func (WindowEventStopped) isWindowEvent()                     {}
func (e WindowEventStopped) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventStopped) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventDroppedFile is WindowEvent::DroppedFile(PathBuf).
type WindowEventDroppedFile struct{ Path string }

func (WindowEventDroppedFile) isWindowEvent()                     {}
func (e WindowEventDroppedFile) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventDroppedFile) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventHoveredFile is WindowEvent::HoveredFile(PathBuf).
type WindowEventHoveredFile struct{ Path string }

func (WindowEventHoveredFile) isWindowEvent()                     {}
func (e WindowEventHoveredFile) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventHoveredFile) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventHoveredFileCancelled is WindowEvent::HoveredFileCancelled.
type WindowEventHoveredFileCancelled struct{}

func (WindowEventHoveredFileCancelled) isWindowEvent()                     {}
func (e WindowEventHoveredFileCancelled) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventHoveredFileCancelled) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventReceivedImeText is WindowEvent::ReceivedImeText(String).
type WindowEventReceivedImeText struct{ Text string }

func (WindowEventReceivedImeText) isWindowEvent()                     {}
func (e WindowEventReceivedImeText) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventReceivedImeText) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventFocused is WindowEvent::Focused(bool).
type WindowEventFocused struct{ Focused bool }

func (WindowEventFocused) isWindowEvent()                     {}
func (e WindowEventFocused) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventFocused) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventKeyboardInput is WindowEvent::KeyboardInput.
type WindowEventKeyboardInput struct {
	DeviceId    DeviceId
	Event       KeyEvent
	IsSynthetic bool
}

func (WindowEventKeyboardInput) isWindowEvent() {}
func (e WindowEventKeyboardInput) CloneStatic() (WindowEvent, bool) {
	cp := e
	if e.Event.Text != nil {
		s := *e.Event.Text
		cp.Event.Text = &s
	}
	return cp, true
}
func (e WindowEventKeyboardInput) ToStatic() (WindowEvent, bool) { return e, true }

// WindowEventModifiersChanged is WindowEvent::ModifiersChanged(ModifiersState).
type WindowEventModifiersChanged struct{ Modifiers ModifiersState }

func (WindowEventModifiersChanged) isWindowEvent()                     {}
func (e WindowEventModifiersChanged) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventModifiersChanged) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventCursorMoved is WindowEvent::CursorMoved.
type WindowEventCursorMoved struct {
	DeviceId DeviceId
	Position PhysicalPositionF64
	// Modifiers is deprecated in favor of WindowEventModifiersChanged.
	Modifiers ModifiersState
}

func (WindowEventCursorMoved) isWindowEvent()                     {}
func (e WindowEventCursorMoved) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventCursorMoved) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventCursorEntered is WindowEvent::CursorEntered.
type WindowEventCursorEntered struct{ DeviceId DeviceId }

func (WindowEventCursorEntered) isWindowEvent()                     {}
func (e WindowEventCursorEntered) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventCursorEntered) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventCursorLeft is WindowEvent::CursorLeft.
type WindowEventCursorLeft struct{ DeviceId DeviceId }

func (WindowEventCursorLeft) isWindowEvent()                     {}
func (e WindowEventCursorLeft) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventCursorLeft) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventMouseWheel is WindowEvent::MouseWheel.
type WindowEventMouseWheel struct {
	DeviceId DeviceId
	Delta    MouseScrollDelta
	Phase    TouchPhase
	// Modifiers is deprecated in favor of WindowEventModifiersChanged.
	Modifiers ModifiersState
}

func (WindowEventMouseWheel) isWindowEvent()                     {}
func (e WindowEventMouseWheel) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventMouseWheel) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventMouseInput is WindowEvent::MouseInput.
type WindowEventMouseInput struct {
	DeviceId DeviceId
	State    ElementState
	Button   MouseButton
	// Modifiers is deprecated in favor of WindowEventModifiersChanged.
	Modifiers ModifiersState
}

func (WindowEventMouseInput) isWindowEvent()                     {}
func (e WindowEventMouseInput) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventMouseInput) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventTouchpadPressure is WindowEvent::TouchpadPressure.
type WindowEventTouchpadPressure struct {
	DeviceId DeviceId
	Pressure float32
	Stage    int64
}

func (WindowEventTouchpadPressure) isWindowEvent()                     {}
func (e WindowEventTouchpadPressure) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventTouchpadPressure) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventAxisMotion is WindowEvent::AxisMotion.
type WindowEventAxisMotion struct {
	DeviceId DeviceId
	Axis     AxisId
	Value    float64
}

func (WindowEventAxisMotion) isWindowEvent()                     {}
func (e WindowEventAxisMotion) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventAxisMotion) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventTouch is WindowEvent::Touch(Touch).
type WindowEventTouch struct{ Touch Touch }

func (WindowEventTouch) isWindowEvent()                     {}
func (e WindowEventTouch) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventTouch) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventScaleFactorChanged is WindowEvent::ScaleFactorChanged.
type WindowEventScaleFactorChanged struct {
	ScaleFactor  float64
	NewInnerSize *PhysicalSize
}

func (WindowEventScaleFactorChanged) isWindowEvent() {}

// CloneStatic returns (nil, false) instead of panicking like upstream
// unreachable!("Static event can't be about scale factor changing").
func (WindowEventScaleFactorChanged) CloneStatic() (WindowEvent, bool) { return nil, false }
func (WindowEventScaleFactorChanged) ToStatic() (WindowEvent, bool)    { return nil, false }

// WindowEventThemeChanged is WindowEvent::ThemeChanged(Theme).
type WindowEventThemeChanged struct{ Theme Theme }

func (WindowEventThemeChanged) isWindowEvent()                     {}
func (e WindowEventThemeChanged) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventThemeChanged) ToStatic() (WindowEvent, bool)    { return e, true }

// WindowEventDecorationsClick is WindowEvent::DecorationsClick.
type WindowEventDecorationsClick struct{}

func (WindowEventDecorationsClick) isWindowEvent()                     {}
func (e WindowEventDecorationsClick) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventDecorationsClick) ToStatic() (WindowEvent, bool)    { return e, true }

// DeviceId is an identifier of an input device.
type DeviceId struct {
	inner PlatformDeviceId
}

// DeviceIdDummy returns a dummy DeviceId produced by dummyFn.
func DeviceIdDummy(dummyFn func() PlatformDeviceId) DeviceId {
	return DeviceId{inner: dummyFn()}
}

// Equal reports whether d and other identify the same device.
func (d DeviceId) Equal(other DeviceId) bool {
	if d.inner == nil || other.inner == nil {
		return d.inner == other.inner
	}
	return d.inner.Equal(other.inner)
}

// Compare orders two DeviceIds using the platform ordering.
func (d DeviceId) Compare(other DeviceId) int {
	if d.inner == nil && other.inner == nil {
		return 0
	}
	if d.inner == nil {
		return -1
	}
	if other.inner == nil {
		return 1
	}
	return d.inner.Compare(other.inner)
}

func (d DeviceId) String() string {
	if d.inner == nil {
		return "<nil>"
	}
	return d.inner.String()
}

// DeviceEvent represents raw hardware events that are not associated with any
// particular window.
type DeviceEvent interface {
	isDeviceEvent()
}

// DeviceEventAdded is DeviceEvent::Added.
type DeviceEventAdded struct{}

func (DeviceEventAdded) isDeviceEvent() {}

// DeviceEventRemoved is DeviceEvent::Removed.
type DeviceEventRemoved struct{}

func (DeviceEventRemoved) isDeviceEvent() {}

// DeviceEventMouseMotion is DeviceEvent::MouseMotion { delta }.
type DeviceEventMouseMotion struct{ Delta [2]float64 }

func (DeviceEventMouseMotion) isDeviceEvent() {}

// DeviceEventMouseWheel is DeviceEvent::MouseWheel { delta }.
type DeviceEventMouseWheel struct{ Delta MouseScrollDelta }

func (DeviceEventMouseWheel) isDeviceEvent() {}

// DeviceEventMotion is DeviceEvent::Motion { axis, value }.
type DeviceEventMotion struct {
	Axis  AxisId
	Value float64
}

func (DeviceEventMotion) isDeviceEvent() {}

// DeviceEventButton is DeviceEvent::Button { button, state }.
type DeviceEventButton struct {
	Button ButtonId
	State  ElementState
}

func (DeviceEventButton) isDeviceEvent() {}

// DeviceEventKey is DeviceEvent::Key(RawKeyEvent).
type DeviceEventKey struct{ Event RawKeyEvent }

func (DeviceEventKey) isDeviceEvent() {}

// DeviceEventText is DeviceEvent::Text { codepoint }.
type DeviceEventText struct{ Codepoint rune }

func (DeviceEventText) isDeviceEvent() {}

// RawKeyEvent describes a keyboard input as a raw device event.
type RawKeyEvent struct {
	PhysicalKey KeyCode
	State       ElementState
}

// KeyEvent describes a keyboard input targeting a window.
type KeyEvent struct {
	PhysicalKey      KeyCode
	LogicalKey       Key
	Text             *string
	Location         KeyLocation
	State            ElementState
	Repeat           bool
	platformSpecific PlatformKeyEventExtra
}

// TextWithAllModifiers returns the text produced by this keypress including
// Ctrl. On desktop it delegates to platformSpecific; on iOS/Android upstream
// returns Text directly.
func (e KeyEvent) TextWithAllModifiers() (string, bool) {
	if e.platformSpecific == nil {
		return "", false
	}
	return e.platformSpecific.TextWithAllModifiers()
}

// KeyWithoutModifiers returns the key ignoring all modifiers. On desktop it
// delegates to platformSpecific; on iOS/Android upstream returns LogicalKey.
func (e KeyEvent) KeyWithoutModifiers() Key {
	if e.platformSpecific == nil {
		return nil
	}
	return e.platformSpecific.KeyWithoutModifiers()
}

// TouchPhase describes touch-screen input state.
type TouchPhase int

// TouchPhase variants in upstream order.
const (
	TouchPhaseStarted TouchPhase = iota
	TouchPhaseMoved
	TouchPhaseEnded
	TouchPhaseCancelled
)

// Touch represents a touch event.
type Touch struct {
	DeviceId DeviceId
	Phase    TouchPhase
	Location PhysicalPositionF64
	Force    Force
	Id       uint64
}

// Force describes the force of a touch event.
type Force interface {
	isForce()
	// Normalized returns the force normalized to [0.0, 1.0].
	Normalized() float64
}

// ForceCalibrated is Force::Calibrated.
type ForceCalibrated struct {
	Force            float64
	MaxPossibleForce float64
	AltitudeAngle    *float64
}

func (ForceCalibrated) isForce() {}

// Normalized implements Force::normalized for Force::Calibrated.
func (f ForceCalibrated) Normalized() float64 {
	force := f.Force
	if f.AltitudeAngle != nil {
		force = force / math.Sin(*f.AltitudeAngle)
	}
	return force / f.MaxPossibleForce
}

// ForceNormalized is Force::Normalized(f64).
type ForceNormalized struct {
	Force float64
}

func (ForceNormalized) isForce() {}

// Normalized implements Force::normalized for Force::Normalized.
func (f ForceNormalized) Normalized() float64 {
	return f.Force
}

// AxisId is an identifier for a specific analog axis on some device.
type AxisId = uint32

// ButtonId is an identifier for a specific button on some device.
type ButtonId = uint32

// ElementState describes the input state of a key or button.
type ElementState int

// ElementState variants in upstream order.
const (
	ElementStatePressed ElementState = iota
	ElementStateReleased
)

// MouseButton describes a button of a mouse controller.
type MouseButton interface {
	isMouseButton()
}

// MouseButtonLeft is MouseButton::Left.
type MouseButtonLeft struct{}

func (MouseButtonLeft) isMouseButton() {}

// MouseButtonRight is MouseButton::Right.
type MouseButtonRight struct{}

func (MouseButtonRight) isMouseButton() {}

// MouseButtonMiddle is MouseButton::Middle.
type MouseButtonMiddle struct{}

func (MouseButtonMiddle) isMouseButton() {}

// MouseButtonOther is MouseButton::Other(u16).
type MouseButtonOther struct{ Button uint16 }

func (MouseButtonOther) isMouseButton() {}

// MouseScrollDelta describes a difference in the mouse scroll wheel state.
type MouseScrollDelta interface {
	isMouseScrollDelta()
}

// MouseScrollDeltaLineDelta is MouseScrollDelta::LineDelta(f32, f32).
type MouseScrollDeltaLineDelta struct{ X, Y float32 }

func (MouseScrollDeltaLineDelta) isMouseScrollDelta() {}

// MouseScrollDeltaPixelDelta is MouseScrollDelta::PixelDelta(PhysicalPosition<f64>).
type MouseScrollDeltaPixelDelta struct{ Position PhysicalPositionF64 }

func (MouseScrollDeltaPixelDelta) isMouseScrollDelta() {}
