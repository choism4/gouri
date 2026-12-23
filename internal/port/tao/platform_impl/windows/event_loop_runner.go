// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/event_loop/runner.rs.
//
// It is in the package of event_loop.go, not in one of its own as upstream, because it
// and util.go need each other.
//
// Everything here belongs to the thread of the event loop, as upstream's Cells do, and
// needs no lock.
//
// Departures from upstream:
// - A buffered ScaleFactorChanged resizes its window only while that window is open, and
//   ownedWindows leaves out windows that are gone. Their handles can belong to others.
// - If that resize fails, it is logged. Upstream panics.
// - A caught panic is logged with its stack, which is lost when it is raised again.
//   Upstream's panic hook prints it at the same moment.
// - The time of ControlFlow::WaitUntil is converted to the performance counter when the
//   handler returns (resumeTime). Rust's Instant is that counter already.

package windows

import (
	"log/slog"
	"maps"
	"math"
	"runtime/debug"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// eventLoopRunner is EventLoopRunner: it calls the event handler of the application in
// the promised order, one event at a time.
type eventLoopRunner struct {
	// The event loop's win32 handles
	threadMsgTarget HWND
	waitThreadID    uint32

	controlFlow       tao.ControlFlow
	runnerState       runnerState
	lastEventsCleared time.Time

	// eventHandler is nil while it runs, and when there is none.
	eventHandler func(tao.Event, *tao.ControlFlow)
	eventBuffer  []bufferedEvent

	// ownedWindowsSet has the Window of each handle, nil if the owner did not give it.
	// It is empty during ownedWindows, as upstream's is.
	ownedWindowsSet map[HWND]*Window
	// windows is not in upstream: ownedWindowsSet for looking up a handle, which is
	// also right during ownedWindows.
	windows map[HWND]*Window

	// resume is resumeInstant on the performance counter. See resumeTime.
	resumeInstant time.Time
	resume        time.Duration

	panicError *panicError
}

// panicError is PanicError: the value of a panic that must not cross a native frame.
type panicError struct{ value any }

// runnerState is RunnerState. See moveStateTo for how the state loop works.
type runnerState int

const (
	// stateUninitialized: the event loop has just been created, and an Init event must
	// be sent.
	stateUninitialized runnerState = iota
	// stateIdle: the event loop is idling.
	stateIdle
	// stateHandlingMainEvents: the event loop is handling the OS's events and sending
	// them to the user's callback. NewEvents has been sent, and MainEventsCleared hasn't.
	stateHandlingMainEvents
	// stateHandlingRedrawEvents: the event loop is handling the redraw events and sending
	// them to the user's callback. MainEventsCleared has been sent, and
	// RedrawEventsCleared hasn't.
	stateHandlingRedrawEvents
	// stateDestroyed: the event loop has been destroyed. No other events will be emitted.
	stateDestroyed
)

// bufferedEvent is BufferedEvent. For ScaleFactorChanged, event is nil.
type bufferedEvent struct {
	event tao.Event

	windowID     tao.WindowId
	scaleFactor  float64
	newInnerSize dpi.PhysicalSize
	// window is not in upstream: the Window at the time of the event.
	window *Window
}

func newEventLoopRunner(threadMsgTarget HWND, waitThreadID uint32) *eventLoopRunner {
	return &eventLoopRunner{
		threadMsgTarget:   threadMsgTarget,
		waitThreadID:      waitThreadID,
		runnerState:       stateUninitialized,
		controlFlow:       tao.ControlFlowPoll{},
		lastEventsCleared: time.Now(),
		ownedWindowsSet:   map[HWND]*Window{},
		windows:           map[HWND]*Window{},
	}
}

func (r *eventLoopRunner) setEventHandler(f func(tao.Event, *tao.ControlFlow)) {
	old := r.eventHandler
	r.eventHandler = f
	if old != nil {
		panic("tao: the event loop has an event handler already")
	}
}

// resetRunner leaves the buffered events and the windows, as upstream.
func (r *eventLoopRunner) resetRunner() {
	r.runnerState = stateUninitialized
	r.panicError = nil
	r.controlFlow = tao.ControlFlowPoll{}
	r.eventHandler = nil
}

// State retrieval functions.

func (r *eventLoopRunner) redrawing() bool { return r.runnerState == stateHandlingRedrawEvents }

// takePanicError returns the panic that was caught and forgets it, nil if there is none.
func (r *eventLoopRunner) takePanicError() *panicError {
	err := r.panicError
	r.panicError = nil
	return err
}

func (r *eventLoopRunner) handlingEvents() bool { return r.runnerState != stateIdle }

func (r *eventLoopRunner) shouldBuffer() bool { return r.eventHandler == nil }

// Misc. functions

// catchUnwind runs f and keeps a panic for the event loop to raise again. It returns
// false if there was one, also in a nested call. While one is waiting, f does not run.
func (r *eventLoopRunner) catchUnwind(f func()) (ok bool) {
	if r.panicError != nil {
		return false
	}
	defer func() {
		// A panic caught by a nested call takes priority.
		if v := recover(); v != nil {
			slog.Error("tao: panic in the event loop", "recover", v, "stack", string(debug.Stack()))
			if r.panicError == nil {
				r.panicError = &panicError{v}
			}
		}
		ok = r.panicError == nil
	}()
	f()
	return true
}

func (r *eventLoopRunner) registerWindow(window HWND, w *Window) {
	r.ownedWindowsSet[window] = w
	r.windows[window] = w
}

func (r *eventLoopRunner) removeWindow(window HWND) {
	delete(r.ownedWindowsSet, window)
	delete(r.windows, window)
}

// resumeTime is the time of ControlFlow::WaitUntil on the performance counter, which is
// what Rust's Instant reads. time.Now moves only with the timer of Windows, by default
// every 15.6 ms: a loop that waits for it to pass a given moment is late and keeps the
// processor busy until then.
//
// An instant is converted once, when it first gets here. That is right after the handler
// has returned, so that an instant made there from time.Now is as far away as the handler
// said, unless the timer moved in between. As time.Now can be behind, it can still be
// before the instant when the event loop resumes.
func (r *eventLoopRunner) resumeTime(instant time.Time) time.Duration {
	if !instant.Equal(r.resumeInstant) {
		remaining := time.Until(instant)
		now := sys.PerformanceCounter()
		r.resumeInstant = instant
		// Sub stops at the limits of a Duration, and so does this.
		r.resume = now + min(remaining, math.MaxInt64-now)
	}
	return r.resume
}

// ownedWindows calls f for every window. f may add windows, which are not visited. If it
// removes one, that has no effect, as upstream, unless the window is gone.
func (r *eventLoopRunner) ownedWindows(f func(HWND)) {
	owned := r.ownedWindowsSet
	r.ownedWindowsSet = map[HWND]*Window{}
	// Upstream loses the set if f panics. It is empty here then, too.
	for hwnd, w := range owned {
		if w == nil || !w.life.isDestroyed() {
			f(hwnd)
		}
	}
	maps.DeleteFunc(owned, func(_ HWND, w *Window) bool { return w != nil && w.life.isDestroyed() })
	maps.Copy(owned, r.ownedWindowsSet)
	r.ownedWindowsSet = owned
}

// Event dispatch functions.

func (r *eventLoopRunner) poll() { r.moveStateTo(stateHandlingMainEvents) }

func (r *eventLoopRunner) sendEvent(event tao.Event) {
	if _, ok := event.(tao.EventRedrawRequested); ok {
		if r.runnerState != stateHandlingRedrawEvents {
			slog.Debug("tao: RedrawRequested dispatched without explicit MainEventsCleared")
			r.moveStateTo(stateHandlingRedrawEvents)
		}
		r.callEventHandler(event)
	} else if r.shouldBuffer() {
		// If the runner is already borrowed, we're in the middle of an event loop
		// invocation. Add the event to a buffer to be processed later.
		r.eventBuffer = append(r.eventBuffer, r.bufferedEventFromEvent(event))
	} else {
		r.moveStateTo(stateHandlingMainEvents)
		r.callEventHandler(event)
		r.dispatchBufferedEvents()
	}
}

func (r *eventLoopRunner) mainEventsCleared() { r.moveStateTo(stateHandlingRedrawEvents) }

func (r *eventLoopRunner) redrawEventsCleared() { r.moveStateTo(stateIdle) }

func (r *eventLoopRunner) loopDestroyed() { r.moveStateTo(stateDestroyed) }

// callEventHandler takes the handler and the control flow while the handler runs. If it
// panics, both are gone: from then on events are buffered.
func (r *eventLoopRunner) callEventHandler(event tao.Event) {
	r.catchUnwind(func() {
		controlFlow := r.controlFlow
		r.controlFlow = tao.ControlFlowPoll{}
		eventHandler := r.eventHandler
		r.eventHandler = nil
		if eventHandler == nil {
			panic("either event handler is re-entrant (likely), or no event handler is registered (very unlikely)")
		}

		if exit, ok := controlFlow.(tao.ControlFlowExitWithCode); ok {
			// The handler gets a copy: it cannot take back the exit.
			var fixed tao.ControlFlow = exit
			eventHandler(event, &fixed)
		} else {
			eventHandler(event, &controlFlow)
			if controlFlow == nil { // not possible upstream
				controlFlow = tao.DefaultControlFlow()
			}
		}

		if r.eventHandler != nil {
			panic("tao: the event handler was replaced while it ran")
		}
		r.eventHandler = eventHandler
		r.controlFlow = controlFlow
		if c, ok := controlFlow.(tao.ControlFlowWaitUntil); ok {
			r.resumeTime(c.Instant)
		}
	})
}

func (r *eventLoopRunner) dispatchBufferedEvents() {
	// An event can add others to the buffer.
	for len(r.eventBuffer) > 0 {
		e := r.eventBuffer[0]
		r.eventBuffer[0] = bufferedEvent{}
		r.eventBuffer = r.eventBuffer[1:]
		e.dispatchEvent(r.callEventHandler)
	}
}

// moveStateTo dispatches control flow events (NewEvents, MainEventsCleared,
// RedrawEventsCleared, and LoopDestroyed) as necessary to bring the state to the new
// one.
//
// The state transitions are defined as follows:
//
//	   Uninitialized
//	         |
//	         V
//	 HandlingMainEvents
//	  ^            |
//	  |            V
//	Idle <--- HandlingRedrawEvents
//	  |
//	  V
//	Destroyed
//
// Attempting to transition back to Uninitialized will result in a panic. Attempting to
// transition from Destroyed will also result in a panic. Transitioning to the current
// state is a no-op. Even if the new state isn't the immediate next state in the runner
// state machine (e.g. from HandlingMainEvents to Idle), the intermediate state
// transitions will still be executed.
func (r *eventLoopRunner) moveStateTo(newState runnerState) {
	oldState := r.runnerState
	r.runnerState = newState
	if oldState == newState {
		return
	}
	if newState == stateUninitialized {
		panic("cannot move state to Uninitialized")
	}

	switch oldState {
	// State transitions that initialize the event loop.
	case stateUninitialized:
		r.callNewEvents(true)
		switch newState {
		case stateHandlingRedrawEvents:
			r.callEventHandler(tao.EventMainEventsCleared{})
		case stateIdle:
			r.callEventHandler(tao.EventMainEventsCleared{})
			r.callRedrawEventsCleared()
		case stateDestroyed:
			r.callEventHandler(tao.EventMainEventsCleared{})
			r.callRedrawEventsCleared()
			r.callEventHandler(tao.EventLoopDestroyed{})
		}

	// State transitions that start the event handling process.
	case stateIdle:
		switch newState {
		case stateHandlingMainEvents:
			r.callNewEvents(false)
		case stateHandlingRedrawEvents:
			r.callNewEvents(false)
			r.callEventHandler(tao.EventMainEventsCleared{})
		case stateDestroyed:
			r.callEventHandler(tao.EventLoopDestroyed{})
		}

	case stateHandlingMainEvents:
		switch newState {
		case stateHandlingRedrawEvents:
			r.callEventHandler(tao.EventMainEventsCleared{})
		case stateIdle:
			slog.Debug("tao: RedrawEventsCleared emitted without explicit MainEventsCleared")
			r.callEventHandler(tao.EventMainEventsCleared{})
			r.callRedrawEventsCleared()
		case stateDestroyed:
			r.callEventHandler(tao.EventMainEventsCleared{})
			r.callRedrawEventsCleared()
			r.callEventHandler(tao.EventLoopDestroyed{})
		}

	case stateHandlingRedrawEvents:
		switch newState {
		case stateIdle:
			r.callRedrawEventsCleared()
		case stateHandlingMainEvents:
			slog.Debug("tao: NewEvents emitted without explicit RedrawEventsCleared")
			r.callRedrawEventsCleared()
			r.callNewEvents(false)
		case stateDestroyed:
			r.callRedrawEventsCleared()
			r.callEventHandler(tao.EventLoopDestroyed{})
		}

	case stateDestroyed:
		panic("cannot move state from Destroyed")
	}
}

func (r *eventLoopRunner) callNewEvents(init bool) {
	var startCause tao.StartCause
	if init {
		startCause = tao.StartCauseInit{}
	} else {
		switch c := r.controlFlow.(type) {
		case tao.ControlFlowPoll:
			startCause = tao.StartCausePoll{}
		case tao.ControlFlowWaitUntil:
			requestedResume := c.Instant
			if sys.PerformanceCounter() < r.resumeTime(requestedResume) {
				startCause = tao.StartCauseWaitCancelled{RequestedResume: &requestedResume, Start: r.lastEventsCleared}
			} else {
				startCause = tao.StartCauseResumeTimeReached{RequestedResume: requestedResume, Start: r.lastEventsCleared}
			}
		default: // ExitWithCode, Wait
			startCause = tao.StartCauseWaitCancelled{Start: r.lastEventsCleared}
		}
	}
	r.callEventHandler(tao.EventNewEvents{Cause: startCause})
	r.dispatchBufferedEvents()
	sys.RedrawWindow(r.threadMsgTarget, RDW_INTERNALPAINT)
}

func (r *eventLoopRunner) callRedrawEventsCleared() {
	r.callEventHandler(tao.EventRedrawEventsCleared{})
	r.lastEventsCleared = time.Now()
}

func (r *eventLoopRunner) bufferedEventFromEvent(event tao.Event) bufferedEvent {
	if e, ok := event.(tao.EventWindow); ok {
		if s, ok := e.Event.(tao.WindowEventScaleFactorChanged); ok {
			return bufferedEvent{
				windowID:     e.WindowId,
				scaleFactor:  s.ScaleFactor,
				newInnerSize: *s.NewInnerSize,
				window:       r.windows[hwndOf(e.WindowId)],
			}
		}
	}
	static, ok := event.ToStatic()
	if !ok {
		panic("tao: an event cannot be buffered")
	}
	return bufferedEvent{event: static}
}

func (e bufferedEvent) dispatchEvent(dispatch func(tao.Event)) {
	if e.event != nil {
		dispatch(e.event)
		return
	}

	newInnerSize := e.newInnerSize
	osInnerSize := newInnerSize

	dispatch(tao.EventWindow{
		WindowId: e.windowID,
		Event:    tao.WindowEventScaleFactorChanged{ScaleFactor: e.scaleFactor, NewInnerSize: &newInnerSize},
	})

	if newInnerSize != osInnerSize {
		open := func() bool { return e.window == nil || !e.window.isClosed() }
		if !open() {
			return
		}
		if err := setInnerSizePhysical(hwndOf(e.windowID), int32(newInnerSize.Width), int32(newInnerSize.Height), true, open); err != nil && open() {
			slog.Error("tao: the size chosen for a new scale factor was not set", "window", e.windowID, "err", err)
		}
	}
}
