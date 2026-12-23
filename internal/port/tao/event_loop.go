// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/event_loop.rs.
//
// Missing / deferred items:
// - Generic event type T is dropped per port/ARCHITECTURE.md; event payloads
//   use any until the runtime message type replaces it.
// - raw-window-handle (rwh_05, rwh_06) trait impls are Rust crate interop and
//   not translated.
// - Platform-specific cfg guards on set_device_event_filter, set_progress_bar
//   and set_theme are represented as interface methods on
//   PlatformEventLoopWindowTarget so shared code stays untagged.

package tao

import "time"

// PlatformEventLoopAttributes is platform_impl::PlatformSpecificEventLoopAttributes.
type PlatformEventLoopAttributes any

// PlatformEventLoopBackend constructs a platform event loop.
type PlatformEventLoopBackend interface {
	NewEventLoop(attrs *PlatformEventLoopAttributes) PlatformEventLoop
}

// PlatformEventLoop is the platform_impl::EventLoop interface consumed by
// EventLoop.
type PlatformEventLoop interface {
	Run(handler EventHandler)
	CreateProxy() PlatformEventLoopProxy
	WindowTarget() PlatformEventLoopWindowTarget
}

// PlatformEventLoopWindowTarget is the platform_impl::EventLoopWindowTarget
// interface consumed by EventLoopWindowTarget.
type PlatformEventLoopWindowTarget interface {
	AvailableMonitors() []PlatformMonitorHandle
	PrimaryMonitor() (MonitorHandle, bool)
	MonitorFromPoint(x, y float64) (PlatformMonitorHandle, bool)
	SetDeviceEventFilter(filter DeviceEventFilter)
	CursorPosition() (PhysicalPositionF64, ExternalError)
	SetProgressBar(progress ProgressBarState)
	SetTheme(theme *Theme)
}

// PlatformEventLoopProxy is the platform_impl::EventLoopProxy interface
// consumed by EventLoopProxy.
type PlatformEventLoopProxy interface {
	Clone() PlatformEventLoopProxy
	SendEvent(event any) error
}

// EventHandler is the callback given to EventLoop.Run.
type EventHandler func(event Event, target *EventLoopWindowTarget, controlFlow *ControlFlow)

// EventLoop provides a way to retrieve events from the system and from windows
// registered to it.
type EventLoop struct {
	eventLoop PlatformEventLoop
}

// EventLoopWindowTarget associates windows with an EventLoop.
type EventLoopWindowTarget struct {
	p PlatformEventLoopWindowTarget
}

func (EventLoop) String() string {
	return "EventLoop { .. }"
}

func (EventLoopWindowTarget) String() string {
	return "EventLoopWindowTarget { .. }"
}

// EventLoopBuilder allows building an EventLoop.
type EventLoopBuilder struct {
	platformSpecific PlatformEventLoopAttributes
}

// NewEventLoopBuilder starts building a new event loop.
func NewEventLoopBuilder() EventLoopBuilder {
	return NewEventLoopBuilderWithUserEvent()
}

// NewEventLoopBuilderWithUserEvent starts building a new event loop with a user
// event payload.
func NewEventLoopBuilderWithUserEvent() EventLoopBuilder {
	return EventLoopBuilder{}
}

// Build builds a new event loop using backend.
func (b *EventLoopBuilder) Build(backend PlatformEventLoopBackend) EventLoop {
	return EventLoop{
		eventLoop: backend.NewEventLoop(&b.platformSpecific),
	}
}

// ControlFlow is set by the user callback given to EventLoop.Run.
// It is a closed set of ControlFlowPoll, ControlFlowWait, ControlFlowWaitUntil
// and ControlFlowExitWithCode.
type ControlFlow interface {
	isControlFlow()
}

// ControlFlowPoll is ControlFlow::Poll.
type ControlFlowPoll struct{}

func (ControlFlowPoll) isControlFlow() {}

// ControlFlowWait is ControlFlow::Wait.
type ControlFlowWait struct{}

func (ControlFlowWait) isControlFlow() {}

// ControlFlowWaitUntil is ControlFlow::WaitUntil(Instant).
type ControlFlowWaitUntil struct {
	Instant time.Time
}

func (ControlFlowWaitUntil) isControlFlow() {}

// ControlFlowExitWithCode is ControlFlow::ExitWithCode(i32).
type ControlFlowExitWithCode struct {
	Code int32
}

func (ControlFlowExitWithCode) isControlFlow() {}

// ControlFlowExit is an alias for ControlFlowExitWithCode{Code: 0}.
var ControlFlowExit ControlFlow = ControlFlowExitWithCode{Code: 0}

// DefaultControlFlow returns ControlFlow::default() (Poll).
func DefaultControlFlow() ControlFlow {
	return ControlFlowPoll{}
}

// NewEventLoop is an alias for NewEventLoopBuilder().Build(backend).
func NewEventLoop(backend PlatformEventLoopBackend) EventLoop {
	b := NewEventLoopBuilder()
	return b.Build(backend)
}

// Run runs the event loop with eventHandler.
func (l EventLoop) Run(eventHandler EventHandler) {
	l.eventLoop.Run(eventHandler)
}

// CreateProxy creates an EventLoopProxy that can dispatch user events to the
// main event loop.
func (l EventLoop) CreateProxy() EventLoopProxy {
	return EventLoopProxy{
		eventLoopProxy: l.eventLoop.CreateProxy(),
	}
}

// WindowTarget corresponds to EventLoop's Deref to EventLoopWindowTarget.
func (l EventLoop) WindowTarget() EventLoopWindowTarget {
	return EventLoopWindowTarget{p: l.eventLoop.WindowTarget()}
}

// AvailableMonitors returns the list of all monitors available on the system.
func (t EventLoopWindowTarget) AvailableMonitors() []MonitorHandle {
	handles := t.p.AvailableMonitors()
	out := make([]MonitorHandle, len(handles))
	for i, inner := range handles {
		out[i] = MonitorHandle{inner: inner}
	}
	return out
}

// PrimaryMonitor returns the primary monitor of the system, or false if none
// can be identified.
func (t EventLoopWindowTarget) PrimaryMonitor() (MonitorHandle, bool) {
	return t.p.PrimaryMonitor()
}

// MonitorFromPoint returns the monitor that contains (x, y), or false if none.
func (t EventLoopWindowTarget) MonitorFromPoint(x, y float64) (MonitorHandle, bool) {
	inner, ok := t.p.MonitorFromPoint(x, y)
	if !ok {
		return MonitorHandle{}, false
	}
	return MonitorHandle{inner: inner}, true
}

// SetDeviceEventFilter changes the DeviceEvent filter mode.
func (t EventLoopWindowTarget) SetDeviceEventFilter(filter DeviceEventFilter) {
	t.p.SetDeviceEventFilter(filter)
}

// CursorPosition returns the current cursor position.
func (t EventLoopWindowTarget) CursorPosition() (PhysicalPositionF64, ExternalError) {
	return t.p.CursorPosition()
}

// SetProgressBar sets the progress bar state.
func (t EventLoopWindowTarget) SetProgressBar(progress ProgressBarState) {
	t.p.SetProgressBar(progress)
}

// SetTheme sets the theme for the application.
func (t EventLoopWindowTarget) SetTheme(theme *Theme) {
	t.p.SetTheme(theme)
}

// EventLoopProxy is used to send custom events to EventLoop.
type EventLoopProxy struct {
	eventLoopProxy PlatformEventLoopProxy
}

// Clone returns a copy of the proxy.
func (p EventLoopProxy) Clone() EventLoopProxy {
	return EventLoopProxy{
		eventLoopProxy: p.eventLoopProxy.Clone(),
	}
}

// SendEvent sends an event to the EventLoop from which this proxy was created.
// Returns EventLoopClosed if the associated EventLoop no longer exists.
func (p EventLoopProxy) SendEvent(event any) error {
	return p.eventLoopProxy.SendEvent(event)
}

func (EventLoopProxy) String() string {
	return "EventLoopProxy { .. }"
}

// EventLoopClosed is returned when an EventLoopProxy attempts to wake up an
// EventLoop that no longer exists. Contains the original event given to
// SendEvent.
type EventLoopClosed struct {
	Event any
}

func (EventLoopClosed) Error() string {
	return "Tried to wake up a closed `EventLoop`"
}

// DeviceEventFilter controls the propagation of device events.
type DeviceEventFilter int

// DeviceEventFilter variants in upstream order.
const (
	DeviceEventFilterAlways DeviceEventFilter = iota
	DeviceEventFilterUnfocused
	DeviceEventFilterNever
)

// DefaultDeviceEventFilter returns DeviceEventFilter::default() (Unfocused).
func DefaultDeviceEventFilter() DeviceEventFilter {
	return DeviceEventFilterUnfocused
}
