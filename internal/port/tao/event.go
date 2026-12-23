// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/event.rs.
//
// Missing / deferred items:
// - Generic user event type T is dropped per port/ARCHITECTURE.md; EventUser
//   holds any until the runtime message type replaces it.
//
// Equality note: do not compare Event, WindowEvent, KeyEvent, StartCause or
// ControlFlow values with Go's == operator; some variants hold slices
// (EventOpened panics with ==) or pointers (compared by address). Use Equal().

package tao

import (
	"fmt"
	"math"
	"reflect"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/url"
)

// PlatformDeviceId is the platform_impl::DeviceId interface consumed by
// DeviceId.
type PlatformDeviceId interface {
	fmt.Stringer
	Equal(other PlatformDeviceId) bool
	Compare(other PlatformDeviceId) int
}

// PlatformKeyEventExtra is the platform_impl::KeyEventExtra interface consumed
// by KeyEvent.
type PlatformKeyEventExtra interface {
	TextWithAllModifiers() (string, bool)
	KeyWithoutModifiers() Key
}

// Event describes a generic event.
// It is a closed set of Event* structs matching tao::event::Event.
// Do not compare with ==; use Equal().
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
	// Equal compares two events for value equality (matching PartialEq).
	Equal(other Event) bool
}

// EventNewEvents is Event::NewEvents(StartCause).
type EventNewEvents struct {
	Cause StartCause
}

func (EventNewEvents) isEvent() {}

func (e EventNewEvents) CloneStatic() (Event, bool)     { return e, true }
func (e EventNewEvents) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventNewEvents) ToStatic() (Event, bool)        { return e, true }
func (e EventNewEvents) Equal(other Event) bool {
	o, ok := other.(EventNewEvents)
	if !ok {
		return false
	}
	if e.Cause == nil || o.Cause == nil {
		return e.Cause == o.Cause
	}
	return e.Cause.Equal(o.Cause)
}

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

func (e EventWindow) Equal(other Event) bool {
	o, ok := other.(EventWindow)
	if !ok || !e.WindowId.Equal(o.WindowId) {
		return false
	}
	if e.Event == nil || o.Event == nil {
		return e.Event == o.Event
	}
	return e.Event.Equal(o.Event)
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
func (e EventDevice) Equal(other Event) bool {
	o, ok := other.(EventDevice)
	if !ok || !e.DeviceId.Equal(o.DeviceId) {
		return false
	}
	return reflect.DeepEqual(e.Event, o.Event)
}

// EventUser is Event::UserEvent(T).
type EventUser struct {
	Event any
}

func (EventUser) isEvent() {}

func (e EventUser) CloneStatic() (Event, bool)     { return e, true }
func (e EventUser) MapNonuserEvent() (Event, bool) { return nil, false }
func (e EventUser) ToStatic() (Event, bool)        { return e, true }
func (e EventUser) Equal(other Event) bool {
	o, ok := other.(EventUser)
	return ok && reflect.DeepEqual(e.Event, o.Event)
}

// EventMainEventsCleared is Event::MainEventsCleared.
type EventMainEventsCleared struct{}

func (EventMainEventsCleared) isEvent() {}

func (e EventMainEventsCleared) CloneStatic() (Event, bool)     { return e, true }
func (e EventMainEventsCleared) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventMainEventsCleared) ToStatic() (Event, bool)        { return e, true }
func (EventMainEventsCleared) Equal(other Event) bool {
	_, ok := other.(EventMainEventsCleared)
	return ok
}

// EventRedrawRequested is Event::RedrawRequested(WindowId).
type EventRedrawRequested struct {
	WindowId WindowId
}

func (EventRedrawRequested) isEvent() {}

func (e EventRedrawRequested) CloneStatic() (Event, bool)     { return e, true }
func (e EventRedrawRequested) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventRedrawRequested) ToStatic() (Event, bool)        { return e, true }
func (e EventRedrawRequested) Equal(other Event) bool {
	o, ok := other.(EventRedrawRequested)
	return ok && e.WindowId.Equal(o.WindowId)
}

// EventRedrawEventsCleared is Event::RedrawEventsCleared.
type EventRedrawEventsCleared struct{}

func (EventRedrawEventsCleared) isEvent() {}

func (e EventRedrawEventsCleared) CloneStatic() (Event, bool)     { return e, true }
func (e EventRedrawEventsCleared) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventRedrawEventsCleared) ToStatic() (Event, bool)        { return e, true }
func (EventRedrawEventsCleared) Equal(other Event) bool {
	_, ok := other.(EventRedrawEventsCleared)
	return ok
}

// EventLoopDestroyed is Event::LoopDestroyed.
type EventLoopDestroyed struct{}

func (EventLoopDestroyed) isEvent() {}

func (e EventLoopDestroyed) CloneStatic() (Event, bool)     { return e, true }
func (e EventLoopDestroyed) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventLoopDestroyed) ToStatic() (Event, bool)        { return e, true }
func (EventLoopDestroyed) Equal(other Event) bool {
	_, ok := other.(EventLoopDestroyed)
	return ok
}

// EventOpened is Event::Opened { urls }. URLs retain the url crate's
// components, including present but empty queries and fragments.
// Equal compares the serialized addresses in order.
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
func (e EventOpened) Equal(other Event) bool {
	o, ok := other.(EventOpened)
	if !ok || len(e.URLs) != len(o.URLs) {
		return false
	}
	for i := range e.URLs {
		if (e.URLs[i] == nil) != (o.URLs[i] == nil) {
			return false
		}
		if e.URLs[i] != nil && e.URLs[i].String() != o.URLs[i].String() {
			return false
		}
	}
	return true
}

// EventReopen is Event::Reopen { has_visible_windows }.
type EventReopen struct {
	HasVisibleWindows bool
}

func (EventReopen) isEvent() {}

func (e EventReopen) CloneStatic() (Event, bool)     { return e, true }
func (e EventReopen) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventReopen) ToStatic() (Event, bool)        { return e, true }
func (e EventReopen) Equal(other Event) bool {
	o, ok := other.(EventReopen)
	return ok && e.HasVisibleWindows == o.HasVisibleWindows
}

// StartCause describes the reason the event loop is resuming.
// Do not compare with ==; use Equal().
type StartCause interface {
	isStartCause()
	Equal(other StartCause) bool
}

// StartCauseResumeTimeReached is StartCause::ResumeTimeReached.
type StartCauseResumeTimeReached struct {
	Start           time.Time
	RequestedResume time.Time
}

func (StartCauseResumeTimeReached) isStartCause() {}
func (s StartCauseResumeTimeReached) Equal(other StartCause) bool {
	o, ok := other.(StartCauseResumeTimeReached)
	return ok && s.Start.Equal(o.Start) && s.RequestedResume.Equal(o.RequestedResume)
}

// StartCauseWaitCancelled is StartCause::WaitCancelled.
type StartCauseWaitCancelled struct {
	Start           time.Time
	RequestedResume *time.Time
}

func (StartCauseWaitCancelled) isStartCause() {}
func (s StartCauseWaitCancelled) Equal(other StartCause) bool {
	o, ok := other.(StartCauseWaitCancelled)
	if !ok || !s.Start.Equal(o.Start) {
		return false
	}
	if s.RequestedResume == nil || o.RequestedResume == nil {
		return s.RequestedResume == o.RequestedResume
	}
	return s.RequestedResume.Equal(*o.RequestedResume)
}

// StartCausePoll is StartCause::Poll.
type StartCausePoll struct{}

func (StartCausePoll) isStartCause() {}
func (StartCausePoll) Equal(other StartCause) bool {
	_, ok := other.(StartCausePoll)
	return ok
}

// StartCauseInit is StartCause::Init.
type StartCauseInit struct{}

func (StartCauseInit) isStartCause() {}
func (StartCauseInit) Equal(other StartCause) bool {
	_, ok := other.(StartCauseInit)
	return ok
}

// WindowEvent describes an event from a Window.
// Do not compare with ==; use Equal().
type WindowEvent interface {
	isWindowEvent()
	// CloneStatic clones a static WindowEvent. For WindowEventScaleFactorChanged
	// it returns (nil, false) instead of panicking like upstream unreachable!.
	CloneStatic() (WindowEvent, bool)
	// ToStatic converts the WindowEvent to a static event, returning (nil, false)
	// for WindowEventScaleFactorChanged.
	ToStatic() (WindowEvent, bool)
	// Equal compares two WindowEvents for value equality (matching PartialEq).
	Equal(other WindowEvent) bool
}

// WindowEventResized is WindowEvent::Resized(PhysicalSize<u32>).
type WindowEventResized struct{ Size dpi.PhysicalSize }

func (WindowEventResized) isWindowEvent()                     {}
func (e WindowEventResized) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventResized) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventResized) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventResized)
	return ok && e == x
}

// WindowEventMoved is WindowEvent::Moved(PhysicalPosition<i32>).
type WindowEventMoved struct{ Position dpi.PhysicalPosition }

func (WindowEventMoved) isWindowEvent()                     {}
func (e WindowEventMoved) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventMoved) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventMoved) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventMoved)
	return ok && e == x
}

// WindowEventCloseRequested is WindowEvent::CloseRequested.
type WindowEventCloseRequested struct{}

func (WindowEventCloseRequested) isWindowEvent()                     {}
func (e WindowEventCloseRequested) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventCloseRequested) ToStatic() (WindowEvent, bool)    { return e, true }
func (WindowEventCloseRequested) Equal(o WindowEvent) bool {
	_, ok := o.(WindowEventCloseRequested)
	return ok
}

// WindowEventDestroyed is WindowEvent::Destroyed.
type WindowEventDestroyed struct{}

func (WindowEventDestroyed) isWindowEvent()                     {}
func (e WindowEventDestroyed) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventDestroyed) ToStatic() (WindowEvent, bool)    { return e, true }
func (WindowEventDestroyed) Equal(o WindowEvent) bool           { _, ok := o.(WindowEventDestroyed); return ok }

// WindowEventStarted is WindowEvent::Started.
type WindowEventStarted struct{}

func (WindowEventStarted) isWindowEvent()                     {}
func (e WindowEventStarted) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventStarted) ToStatic() (WindowEvent, bool)    { return e, true }
func (WindowEventStarted) Equal(o WindowEvent) bool           { _, ok := o.(WindowEventStarted); return ok }

// WindowEventSuspended is WindowEvent::Suspended.
type WindowEventSuspended struct{}

func (WindowEventSuspended) isWindowEvent()                     {}
func (e WindowEventSuspended) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventSuspended) ToStatic() (WindowEvent, bool)    { return e, true }
func (WindowEventSuspended) Equal(o WindowEvent) bool           { _, ok := o.(WindowEventSuspended); return ok }

// WindowEventResumed is WindowEvent::Resumed.
type WindowEventResumed struct{}

func (WindowEventResumed) isWindowEvent()                     {}
func (e WindowEventResumed) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventResumed) ToStatic() (WindowEvent, bool)    { return e, true }
func (WindowEventResumed) Equal(o WindowEvent) bool           { _, ok := o.(WindowEventResumed); return ok }

// WindowEventStopped is WindowEvent::Stopped.
type WindowEventStopped struct{}

func (WindowEventStopped) isWindowEvent()                     {}
func (e WindowEventStopped) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventStopped) ToStatic() (WindowEvent, bool)    { return e, true }
func (WindowEventStopped) Equal(o WindowEvent) bool           { _, ok := o.(WindowEventStopped); return ok }

// WindowEventDroppedFile is WindowEvent::DroppedFile(PathBuf).
type WindowEventDroppedFile struct{ Path string }

func (WindowEventDroppedFile) isWindowEvent()                     {}
func (e WindowEventDroppedFile) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventDroppedFile) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventDroppedFile) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventDroppedFile)
	return ok && e == x
}

// WindowEventHoveredFile is WindowEvent::HoveredFile(PathBuf).
type WindowEventHoveredFile struct{ Path string }

func (WindowEventHoveredFile) isWindowEvent()                     {}
func (e WindowEventHoveredFile) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventHoveredFile) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventHoveredFile) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventHoveredFile)
	return ok && e == x
}

// WindowEventHoveredFileCancelled is WindowEvent::HoveredFileCancelled.
type WindowEventHoveredFileCancelled struct{}

func (WindowEventHoveredFileCancelled) isWindowEvent()                     {}
func (e WindowEventHoveredFileCancelled) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventHoveredFileCancelled) ToStatic() (WindowEvent, bool)    { return e, true }
func (WindowEventHoveredFileCancelled) Equal(o WindowEvent) bool {
	_, ok := o.(WindowEventHoveredFileCancelled)
	return ok
}

// WindowEventReceivedImeText is WindowEvent::ReceivedImeText(String).
type WindowEventReceivedImeText struct{ Text string }

func (WindowEventReceivedImeText) isWindowEvent()                     {}
func (e WindowEventReceivedImeText) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventReceivedImeText) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventReceivedImeText) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventReceivedImeText)
	return ok && e == x
}

// WindowEventFocused is WindowEvent::Focused(bool).
type WindowEventFocused struct{ Focused bool }

func (WindowEventFocused) isWindowEvent()                     {}
func (e WindowEventFocused) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventFocused) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventFocused) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventFocused)
	return ok && e == x
}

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
	if dead, ok := e.Event.LogicalKey.(KeyDead); ok && dead.Char != nil {
		ch := *dead.Char
		cp.Event.LogicalKey = KeyDead{Char: &ch}
	}
	return cp, true
}
func (e WindowEventKeyboardInput) ToStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventKeyboardInput) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventKeyboardInput)
	return ok && e.DeviceId.Equal(x.DeviceId) && e.IsSynthetic == x.IsSynthetic && e.Event.Equal(x.Event)
}

// WindowEventModifiersChanged is WindowEvent::ModifiersChanged(ModifiersState).
type WindowEventModifiersChanged struct{ Modifiers ModifiersState }

func (WindowEventModifiersChanged) isWindowEvent()                     {}
func (e WindowEventModifiersChanged) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventModifiersChanged) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventModifiersChanged) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventModifiersChanged)
	return ok && e == x
}

// WindowEventCursorMoved is WindowEvent::CursorMoved.
type WindowEventCursorMoved struct {
	DeviceId DeviceId
	Position dpi.PhysicalPositionF64
	// Modifiers is deprecated in favor of WindowEventModifiersChanged.
	Modifiers ModifiersState
}

func (WindowEventCursorMoved) isWindowEvent()                     {}
func (e WindowEventCursorMoved) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventCursorMoved) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventCursorMoved) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventCursorMoved)
	return ok && e.DeviceId.Equal(x.DeviceId) && e.Position == x.Position && e.Modifiers == x.Modifiers
}

// WindowEventCursorEntered is WindowEvent::CursorEntered.
type WindowEventCursorEntered struct{ DeviceId DeviceId }

func (WindowEventCursorEntered) isWindowEvent()                     {}
func (e WindowEventCursorEntered) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventCursorEntered) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventCursorEntered) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventCursorEntered)
	return ok && e.DeviceId.Equal(x.DeviceId)
}

// WindowEventCursorLeft is WindowEvent::CursorLeft.
type WindowEventCursorLeft struct{ DeviceId DeviceId }

func (WindowEventCursorLeft) isWindowEvent()                     {}
func (e WindowEventCursorLeft) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventCursorLeft) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventCursorLeft) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventCursorLeft)
	return ok && e.DeviceId.Equal(x.DeviceId)
}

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
func (e WindowEventMouseWheel) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventMouseWheel)
	return ok && e.DeviceId.Equal(x.DeviceId) && e.Delta == x.Delta && e.Phase == x.Phase && e.Modifiers == x.Modifiers
}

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
func (e WindowEventMouseInput) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventMouseInput)
	return ok && e.DeviceId.Equal(x.DeviceId) && e.State == x.State && e.Button == x.Button && e.Modifiers == x.Modifiers
}

// WindowEventTouchpadPressure is WindowEvent::TouchpadPressure.
type WindowEventTouchpadPressure struct {
	DeviceId DeviceId
	Pressure float32
	Stage    int64
}

func (WindowEventTouchpadPressure) isWindowEvent()                     {}
func (e WindowEventTouchpadPressure) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventTouchpadPressure) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventTouchpadPressure) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventTouchpadPressure)
	return ok && e.DeviceId.Equal(x.DeviceId) && e.Pressure == x.Pressure && e.Stage == x.Stage
}

// WindowEventAxisMotion is WindowEvent::AxisMotion.
type WindowEventAxisMotion struct {
	DeviceId DeviceId
	Axis     AxisId
	Value    float64
}

func (WindowEventAxisMotion) isWindowEvent()                     {}
func (e WindowEventAxisMotion) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventAxisMotion) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventAxisMotion) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventAxisMotion)
	return ok && e.DeviceId.Equal(x.DeviceId) && e.Axis == x.Axis && e.Value == x.Value
}

// WindowEventTouch is WindowEvent::Touch(Touch).
type WindowEventTouch struct{ Touch Touch }

func (WindowEventTouch) isWindowEvent()                     {}
func (e WindowEventTouch) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventTouch) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventTouch) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventTouch)
	return ok && e.Touch.Equal(x.Touch)
}

// WindowEventScaleFactorChanged is WindowEvent::ScaleFactorChanged.
// NewInnerSize matches upstream &'a mut PhysicalSize<u32>; note
// port/ARCHITECTURE.md's summary table also mentions returning the size.
type WindowEventScaleFactorChanged struct {
	ScaleFactor  float64
	NewInnerSize *dpi.PhysicalSize
}

func (WindowEventScaleFactorChanged) isWindowEvent() {}

// CloneStatic returns (nil, false) instead of panicking like upstream
// unreachable!("Static event can't be about scale factor changing").
func (WindowEventScaleFactorChanged) CloneStatic() (WindowEvent, bool) { return nil, false }
func (WindowEventScaleFactorChanged) ToStatic() (WindowEvent, bool)    { return nil, false }
func (e WindowEventScaleFactorChanged) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventScaleFactorChanged)
	if !ok || e.ScaleFactor != x.ScaleFactor {
		return false
	}
	if e.NewInnerSize == nil || x.NewInnerSize == nil {
		return e.NewInnerSize == x.NewInnerSize
	}
	return *e.NewInnerSize == *x.NewInnerSize
}

// WindowEventThemeChanged is WindowEvent::ThemeChanged(Theme).
type WindowEventThemeChanged struct{ Theme Theme }

func (WindowEventThemeChanged) isWindowEvent()                     {}
func (e WindowEventThemeChanged) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventThemeChanged) ToStatic() (WindowEvent, bool)    { return e, true }
func (e WindowEventThemeChanged) Equal(o WindowEvent) bool {
	x, ok := o.(WindowEventThemeChanged)
	return ok && e == x
}

// WindowEventDecorationsClick is WindowEvent::DecorationsClick.
type WindowEventDecorationsClick struct{}

func (WindowEventDecorationsClick) isWindowEvent()                     {}
func (e WindowEventDecorationsClick) CloneStatic() (WindowEvent, bool) { return e, true }
func (e WindowEventDecorationsClick) ToStatic() (WindowEvent, bool)    { return e, true }
func (WindowEventDecorationsClick) Equal(o WindowEvent) bool {
	_, ok := o.(WindowEventDecorationsClick)
	return ok
}

// DeviceId is an identifier of an input device.
type DeviceId struct {
	inner PlatformDeviceId
}

// NewDeviceId wraps a platform device ID.
func NewDeviceId(inner PlatformDeviceId) DeviceId {
	return DeviceId{inner: inner}
}

// DeviceIdDummy returns a dummy DeviceId produced by dummyFn.
func DeviceIdDummy(dummyFn func() PlatformDeviceId) DeviceId {
	return DeviceId{inner: dummyFn()}
}

// Inner returns the underlying platform device ID.
func (d DeviceId) Inner() PlatformDeviceId {
	return d.inner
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
// Do not compare with ==; use Equal().
type KeyEvent struct {
	PhysicalKey      KeyCode
	LogicalKey       Key
	Text             *string
	Location         KeyLocation
	State            ElementState
	Repeat           bool
	PlatformSpecific PlatformKeyEventExtra
}

// Equal reports value equality matching upstream PartialEq.
func (e KeyEvent) Equal(o KeyEvent) bool {
	if !e.PhysicalKey.Equal(o.PhysicalKey) ||
		e.Location != o.Location ||
		e.State != o.State ||
		e.Repeat != o.Repeat {
		return false
	}
	if (e.LogicalKey == nil) != (o.LogicalKey == nil) {
		return false
	}
	if e.LogicalKey != nil && !e.LogicalKey.Equal(o.LogicalKey) {
		return false
	}
	if (e.Text == nil) != (o.Text == nil) {
		return false
	}
	if e.Text != nil && *e.Text != *o.Text {
		return false
	}
	return reflect.DeepEqual(e.PlatformSpecific, o.PlatformSpecific)
}

// TextWithAllModifiers returns the text produced by this keypress including
// Ctrl. When PlatformSpecific is set (desktop), it delegates to it; when nil
// (matching iOS/Android where KeyEventExtra is empty, event.rs:827), it falls
// back to Text.
func (e KeyEvent) TextWithAllModifiers() (string, bool) {
	if e.PlatformSpecific != nil {
		return e.PlatformSpecific.TextWithAllModifiers()
	}
	if e.Text == nil {
		return "", false
	}
	return *e.Text, true
}

// KeyWithoutModifiers returns the key ignoring all modifiers. When
// PlatformSpecific is set (desktop), it delegates to it; when nil (matching
// iOS/Android where KeyEventExtra is empty, event.rs:832), it falls back to
// LogicalKey.
func (e KeyEvent) KeyWithoutModifiers() Key {
	if e.PlatformSpecific != nil {
		return e.PlatformSpecific.KeyWithoutModifiers()
	}
	return e.LogicalKey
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
	Location dpi.PhysicalPositionF64
	Force    Force
	Id       uint64
}

// Equal reports value equality matching upstream PartialEq.
func (t Touch) Equal(o Touch) bool {
	if !t.DeviceId.Equal(o.DeviceId) || t.Phase != o.Phase || t.Location != o.Location || t.Id != o.Id {
		return false
	}
	if t.Force == nil || o.Force == nil {
		return t.Force == o.Force
	}
	return t.Force.Equal(o.Force)
}

// Force describes the force of a touch event.
type Force interface {
	isForce()
	// Normalized returns the force normalized to [0.0, 1.0].
	Normalized() float64
	Equal(other Force) bool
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

func (f ForceCalibrated) Equal(other Force) bool {
	o, ok := other.(ForceCalibrated)
	if !ok || f.Force != o.Force || f.MaxPossibleForce != o.MaxPossibleForce {
		return false
	}
	if f.AltitudeAngle == nil || o.AltitudeAngle == nil {
		return f.AltitudeAngle == o.AltitudeAngle
	}
	return *f.AltitudeAngle == *o.AltitudeAngle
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

func (f ForceNormalized) Equal(other Force) bool {
	o, ok := other.(ForceNormalized)
	return ok && f.Force == o.Force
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
type MouseScrollDeltaPixelDelta struct{ Position dpi.PhysicalPositionF64 }

func (MouseScrollDeltaPixelDelta) isMouseScrollDelta() {}

// EventSceneRequested carries UIKit handles borrowed through delivery. CloneStatic
// creates an independent retained event. Its owner must call Close on main.
type EventSceneRequested struct {
	scene, options  uintptr
	retain, release func(uintptr)
	owner           *bool
}

func NewSceneRequested(scene, options uintptr, retain, release func(uintptr)) EventSceneRequested {
	retain(scene)
	retain(options)
	return EventSceneRequested{scene, options, retain, release, new(bool)}
}
func (e EventSceneRequested) Scene() uintptr   { return e.scene }
func (e EventSceneRequested) Options() uintptr { return e.options }
func (e EventSceneRequested) Close() {
	if e.owner != nil && !*e.owner {
		*e.owner = true
		e.release(e.scene)
		e.release(e.options)
	}
}
func (EventSceneRequested) isEvent() {}
func (e EventSceneRequested) CloneStatic() (Event, bool) {
	if e.owner == nil || *e.owner {
		return nil, false
	}
	return NewSceneRequested(e.scene, e.options, e.retain, e.release), true
}
func (e EventSceneRequested) ToStatic() (Event, bool)        { return e, true }
func (e EventSceneRequested) MapNonuserEvent() (Event, bool) { return e, true }
func (e EventSceneRequested) Equal(other Event) bool {
	o, ok := other.(EventSceneRequested)
	return ok && e.scene == o.scene && e.options == o.options
}
