// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/app_state.rs.
// EventWrapper and EventProxy are from event.rs.

package macos

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// EventWrapper is an event on its way to the application: StaticEvent or
// *DpiChangedProxy. Whoever gets one closes it.
type EventWrapper interface{ Close() }

// StaticEvent is EventWrapper::StaticEvent.
type StaticEvent struct {
	Event tao.Event
	// window is the closed window of a Destroyed. Its address is the id in the event, so no other window
	// can get the id before the application has the event.
	window *closedWindow
}

type closedWindow struct {
	ref           ownedRef
	detachContent bool
}

// detachViews lets native children observe viewWillMoveToWindow:nil
// before the application sees Destroyed. Keep the event's window reference
// until that callback returns, even if detaching the view reenters AppKit.
func (e StaticEvent) detachViews() {
	if w := e.window; w != nil && w.detachContent {
		w.detachContent = false
		sys.WindowSetContentView(w.ref.get(), 0)
	}
}

// Close releases the window even when the loop discarded the event.
// It is for the main thread.
func (e StaticEvent) Close() {
	if e.window != nil {
		e.detachViews()
		sys.Release(e.window.ref.take())
	}
}

// DpiChangedProxy is EventProxy::DpiChangedProxy. It is not an event yet, as the
// application may answer it with another size.
type DpiChangedProxy struct {
	window        *ownedRef // shared by the copies
	SuggestedSize dpi.LogicalSize
	ScaleFactor   float64
}

// NsWindow is alive until the event, or a copy of it, is closed, and 0 after that. It is for
// the main thread.
func (p *DpiChangedProxy) NsWindow() ID { return p.window.get() }

// Close releases the window. Calling it again, or on a copy, does nothing. It is for the main
// thread.
func (p *DpiChangedProxy) Close() { sys.Release(p.window.take()) }

// AppState is what this package needs from app_state.rs. All methods are called on the
// main thread, from inside native callbacks and window methods. An implementation may
// call the application at once, which may then close the window.
type AppState interface {
	// QueueEvent takes over wrapper and closes it.
	QueueEvent(wrapper EventWrapper)
	QueueRedraw(id tao.WindowId)
	HandleRedraw(id tao.WindowId)
}

type noAppState struct{}

func (noAppState) QueueEvent(w EventWrapper) { w.Close() }

func (noAppState) QueueRedraw(tao.WindowId) {}

func (noAppState) HandleRedraw(tao.WindowId) {}

var appState AppState = noAppState{}

// SetAppState sets who gets the events. It is called once, on the main thread, before the
// first window is created.
func SetAppState(s AppState) { appState = s }

// SetProgressIndicator is set_progress_indicator of progress_bar.rs, which draws in the Dock.
var SetProgressIndicator = setProgressIndicator

type handler struct {
	ready, inCallback bool
	delegateWaits     bool // a call of the delegate is in events
	flow, prev        tao.ControlFlow
	start             tao.Instant
	callback          tao.EventHandler
	events            []EventWrapper
	redraw            []tao.WindowId
}

func (s *loopState) dispatch(e tao.Event) {
	if s.callback == nil || s.firstPanic != nil {
		return
	}
	flow := s.flow
	s.callback(e, &s.root, &flow)
	if _, sticky := s.flow.(tao.ControlFlowExitWithCode); !sticky {
		s.flow = flow
	}
}

func (s *loopState) batch(f func()) {
	s.inCallback = true
	defer func() { s.inCallback = false }()
	f()
}

func (s *loopState) exit() int32 {
	s.batch(func() { s.dispatch(tao.EventLoopDestroyed{}) })
	s.callback = nil
	if exit, ok := s.flow.(tao.ControlFlowExitWithCode); ok {
		return exit.Code
	}
	return 0
}

func (s *loopState) launched() {
	s.native.activate(s.aux.policy, s.aux.ignore)
	if !s.aux.visible {
		s.dock(false)
	}
	s.ready = true
	s.native.arm(timerStart)
	s.batch(func() { s.dispatch(tao.EventNewEvents{Cause: tao.StartCauseInit{}}) })
}

func (s *loopState) wakeup() {
	if s.firstPanic != nil || !s.ready || s.inCallback {
		return
	}
	s.prev = s.flow
	var cause tao.StartCause = tao.StartCausePoll{}
	switch c := s.flow.(type) {
	case tao.ControlFlowWait:
		cause = tao.StartCauseWaitCancelled{Start: s.start}
	case tao.ControlFlowWaitUntil:
		if tao.InstantNow().Compare(c.Instant) >= 0 {
			cause = tao.StartCauseResumeTimeReached{Start: s.start, RequestedResume: c.Instant}
		} else {
			cause = tao.StartCauseWaitCancelled{Start: s.start, RequestedResume: &c.Instant}
		}
	}
	s.batch(func() { s.dispatch(tao.EventNewEvents{Cause: cause}) })
}

func (s *loopState) QueueRedraw(id tao.WindowId) {
	for _, v := range s.redraw {
		if id == v {
			s.native.wake()
			return
		}
	}
	s.redraw = append(s.redraw, id)
	s.native.wake()
}

func (s *loopState) HandleRedraw(id tao.WindowId) {
	defer s.stopAppOnPanic()
	if s.inCallback {
		s.QueueRedraw(id)
		return
	}
	s.batch(func() { s.dispatch(tao.EventRedrawRequested{WindowId: id}) })
}

func (s *loopState) QueueEvent(e EventWrapper) {
	if !isMainThread() {
		panic("Event queued from different thread")
	}
	if s.closed {
		e.Close()
		return
	}
	s.events = append(s.events, e)
}

func (s *loopState) QueueEvents(events []EventWrapper) {
	if !isMainThread() {
		panic("Events queued from different thread")
	}
	for _, e := range events {
		s.QueueEvent(e)
	}
}

func (s *loopState) deliver(w EventWrapper) {
	defer w.Close()
	switch e := w.(type) {
	case StaticEvent:
		e.detachViews()
		s.dispatch(e.Event)
	case *DpiChangedProxy:
		window := e.NsWindow()
		if window == 0 {
			return
		}
		old := orZero(e.SuggestedSize.ToPhysicalU32(e.ScaleFactor))
		size := old
		s.dispatch(tao.EventWindow{WindowId: tao.NewWindowId(getWindowId(window)), Event: tao.WindowEventScaleFactorChanged{ScaleFactor: e.ScaleFactor, NewInnerSize: &size}})
		// The proxy still retains the object, but a callback can close it.
		// Never manipulate a closed AppKit window (see WindowState.closed).
		if state := windows[window]; size != old && state != nil && !state.closed {
			logical := orZero(size.ToLogicalF64(e.ScaleFactor))
			sys.WindowSetContentSize(window, NSSize{Width: logical.Width, Height: logical.Height})
		}
	}
}

func (s *loopState) drain() {
	// Between two runs there is no handler. User events wait for the next run; the others
	// are lost, as in tao.
	for s.callback != nil {
		e, ok := s.queue.pop()
		if !ok {
			break
		}
		s.dispatch(tao.EventUser{Event: e})
	}
	pending := s.events
	s.events = nil
	s.delegateWaits = false
	defer func() {
		for _, e := range pending {
			e.Close()
		}
	}()
	for len(pending) > 0 {
		w := pending[0]
		pending = pending[1:]
		s.deliver(w)
	}
	s.dispatch(tao.EventMainEventsCleared{})
	ids := s.redraw
	s.redraw = nil
	for _, id := range ids {
		s.dispatch(tao.EventRedrawRequested{WindowId: id})
	}
	s.dispatch(tao.EventRedrawEventsCleared{})
}

func (s *loopState) cleared() {
	if s.firstPanic != nil || !s.ready || s.inCallback {
		return
	}
	s.batch(s.drain)
	if s.delegateWaits {
		// It came after the queued events were taken, and the loop is about to sleep. A wake at
		// that time would not do: the loop of a dialog in the handler uses it up.
		s.native.wake()
	}
	_, exit := s.flow.(tao.ControlFlowExitWithCode)
	if exit {
		sys.AutoreleasePool(s.native.stopAndPost)
	}
	s.start = tao.InstantNow()
	if _, wasExit := s.prev.(tao.ControlFlowExitWithCode); wasExit || exit || s.prev.Equal(s.flow) {
		return
	}
	switch c := s.flow.(type) {
	case tao.ControlFlowWait:
		s.native.arm(timerStop)
	case tao.ControlFlowPoll:
		s.native.arm(timerStart)
	case tao.ControlFlowWaitUntil:
		s.startAt(c.Instant)
	}
}
