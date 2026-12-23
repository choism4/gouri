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
//   PlatformEventLoopWindowTarget so shared code stays untagged; unsupported
//   platforms must implement them as no-ops.
//
// Thread affinity: EventLoop and EventLoopWindowTarget are !Send / !Sync
// upstream. All methods on PlatformEventLoop (including Run and Close) and
// PlatformEventLoopWindowTarget must be called on the owning event-loop
// thread. Only EventLoopProxy is safe to clone and send across threads.
//
// Equality note: do not compare ControlFlow values with == if you need
// consistent time instant comparison (e.g. monotonic/location); use Equal().

package tao

import (
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
)

// PlatformEventLoopAttributes is platform_impl::PlatformSpecificEventLoopAttributes.
type PlatformEventLoopAttributes any

// PlatformEventLoopBackend constructs a platform event loop.
// NewEventLoop returns an error where upstream panics (e.g. called off the
// main thread without any_thread).
type PlatformEventLoopBackend interface {
	NewEventLoop(attrs *PlatformEventLoopAttributes) (PlatformEventLoop, error)
}

// PlatformEventLoop is the platform_impl::EventLoop interface consumed by
// EventLoop. Bound to the owning event-loop thread.
type PlatformEventLoop interface {
	Run(handler EventHandler)
	CreateProxy() PlatformEventLoopProxy
	WindowTarget() PlatformEventLoopWindowTarget
	// Close releases the underlying event loop window/resources (matching
	// platform_impl Drop). Must be called once on the owning thread.
	Close()
}

// PlatformEventLoopWindowTarget is the platform_impl::EventLoopWindowTarget
// interface consumed by EventLoopWindowTarget. Bound to the owning
// event-loop thread.
type PlatformEventLoopWindowTarget interface {
	AvailableMonitors() []PlatformMonitorHandle
	PrimaryMonitor() (MonitorHandle, bool)
	MonitorFromPoint(x, y float64) (PlatformMonitorHandle, bool)
	SetDeviceEventFilter(filter DeviceEventFilter)
	CursorPosition() (dpi.PhysicalPositionF64, ExternalError)
	SetProgressBar(progress ProgressBarState)
	SetTheme(theme *Theme)
}

// PlatformEventLoopProxy is the platform_impl::EventLoopProxy interface
// consumed by EventLoopProxy. Safe to use from any thread.
type PlatformEventLoopProxy interface {
	Clone() PlatformEventLoopProxy
	SendEvent(event any) error
}

// EventHandler is the callback given to EventLoop.Run.
type EventHandler func(event Event, target *EventLoopWindowTarget, controlFlow *ControlFlow)

// EventLoop provides a way to retrieve events from the system and from windows
// registered to it. Bound to the owning event-loop thread.
type EventLoop struct {
	eventLoop PlatformEventLoop
}

// NewEventLoopFromPlatform wraps a platform event loop.
func NewEventLoopFromPlatform(p PlatformEventLoop) EventLoop {
	return EventLoop{eventLoop: p}
}

// Platform returns the underlying platform event loop.
func (l EventLoop) Platform() PlatformEventLoop {
	return l.eventLoop
}

// Close releases the underlying event loop resources.
func (l *EventLoop) Close() {
	if l == nil || l.eventLoop == nil {
		return
	}
	l.eventLoop.Close()
}

// EventLoopWindowTarget associates windows with an EventLoop. Bound to the
// owning event-loop thread.
type EventLoopWindowTarget struct {
	p PlatformEventLoopWindowTarget
}

// NewEventLoopWindowTarget wraps a platform event loop window target so
// platform implementations can construct the target passed to EventHandler.
func NewEventLoopWindowTarget(p PlatformEventLoopWindowTarget) EventLoopWindowTarget {
	return EventLoopWindowTarget{p: p}
}

// Platform returns the underlying platform event loop window target.
func (t EventLoopWindowTarget) Platform() PlatformEventLoopWindowTarget {
	return t.p
}

func (EventLoop) String() string {
	return "EventLoop { .. }"
}

func (EventLoopWindowTarget) String() string {
	return "EventLoopWindowTarget { .. }"
}

// EventLoopBuilder allows building an EventLoop.
type EventLoopBuilder struct {
	// PlatformSpecific holds platform-specific event loop builder options.
	PlatformSpecific PlatformEventLoopAttributes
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

// Build builds a new event loop using backend. Returns an error where upstream
// panics (e.g. off the main thread without any_thread).
func (b *EventLoopBuilder) Build(backend PlatformEventLoopBackend) (EventLoop, error) {
	el, err := backend.NewEventLoop(&b.PlatformSpecific)
	if err != nil {
		return EventLoop{}, err
	}
	return EventLoop{eventLoop: el}, nil
}

// ControlFlow is set by the user callback given to EventLoop.Run.
// It is a closed set of ControlFlowPoll, ControlFlowWait, ControlFlowWaitUntil
// and ControlFlowExitWithCode. Do not compare with ==; use Equal().
type ControlFlow interface {
	isControlFlow()
	Equal(other ControlFlow) bool
}

// ControlFlowPoll is ControlFlow::Poll.
type ControlFlowPoll struct{}

func (ControlFlowPoll) isControlFlow() {}
func (ControlFlowPoll) Equal(other ControlFlow) bool {
	_, ok := other.(ControlFlowPoll)
	return ok
}

// ControlFlowWait is ControlFlow::Wait.
type ControlFlowWait struct{}

func (ControlFlowWait) isControlFlow() {}
func (ControlFlowWait) Equal(other ControlFlow) bool {
	_, ok := other.(ControlFlowWait)
	return ok
}

// ControlFlowWaitUntil is ControlFlow::WaitUntil(Instant).
type ControlFlowWaitUntil struct {
	Instant time.Time
}

func (ControlFlowWaitUntil) isControlFlow() {}
func (c ControlFlowWaitUntil) Equal(other ControlFlow) bool {
	o, ok := other.(ControlFlowWaitUntil)
	return ok && c.Instant.Equal(o.Instant)
}

// ControlFlowExitWithCode is ControlFlow::ExitWithCode(i32).
type ControlFlowExitWithCode struct {
	Code int32
}

func (ControlFlowExitWithCode) isControlFlow() {}
func (c ControlFlowExitWithCode) Equal(other ControlFlow) bool {
	o, ok := other.(ControlFlowExitWithCode)
	return ok && c.Code == o.Code
}

// ControlFlowExit is an alias for ControlFlowExitWithCode{Code: 0}.
var ControlFlowExit ControlFlow = ControlFlowExitWithCode{Code: 0}

// DefaultControlFlow returns ControlFlow::default() (Poll).
func DefaultControlFlow() ControlFlow {
	return ControlFlowPoll{}
}

// NewEventLoop is an alias for NewEventLoopBuilder().Build(backend).
func NewEventLoop(backend PlatformEventLoopBackend) (EventLoop, error) {
	b := NewEventLoopBuilder()
	return b.Build(backend)
}

// Run runs the event loop with eventHandler on the owning thread.
func (l EventLoop) Run(eventHandler EventHandler) {
	l.eventLoop.Run(eventHandler)
}

// CreateProxy creates an EventLoopProxy that can dispatch user events to the
// main event loop from any thread.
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
func (t EventLoopWindowTarget) CursorPosition() (dpi.PhysicalPositionF64, ExternalError) {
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

// EventLoopProxy is used to send custom events to EventLoop from any thread.
type EventLoopProxy struct {
	eventLoopProxy PlatformEventLoopProxy
}

// NewEventLoopProxy wraps a platform event loop proxy.
func NewEventLoopProxy(p PlatformEventLoopProxy) EventLoopProxy {
	return EventLoopProxy{eventLoopProxy: p}
}

// Inner returns the underlying platform event loop proxy.
func (p EventLoopProxy) Inner() PlatformEventLoopProxy {
	return p.eventLoopProxy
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
