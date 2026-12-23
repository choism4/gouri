// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/ios/app_state.rs.
package ios

import (
	"log/slog"
	"math"
	"time"

	t "github.com/choism4/gouri/internal/port/tao"
)

type phase uint8

const (
	notLaunched phase = iota
	launching
	processingEvents
	inUserCallback
	processingRedraws
	waiting
	pollFinished
	terminated
)

// A callback must restore its own origin, not just any legal callback edge.
var transitions = [8]uint8{
	notLaunched:       1 << launching,
	launching:         1 << processingEvents,
	processingEvents:  1<<inUserCallback | 1<<processingRedraws | 1<<terminated,
	inUserCallback:    1<<processingEvents | 1<<processingRedraws,
	processingRedraws: 1<<inUserCallback | 1<<waiting | 1<<pollFinished,
	waiting:           1 << processingEvents,
	pollFinished:      1 << processingEvents,
}

type appState struct {
	phase                     phase
	flow, active              t.ControlFlow
	start                     time.Time
	ready, firstScene         bool
	key, awaiting, unassigned []*Window
	queue                     []eventWrapper
	gpu                       map[*Window]bool
}

func (s *appState) move(next phase) {
	if transitions[s.phase]&(1<<next) == 0 {
		panic("invalid iOS event loop transition")
	}
	s.phase = next
}

type eventWrapper struct {
	event   t.Event
	dpi     *Window
	release func()
}

func (e eventWrapper) drop() {
	if e.release != nil {
		e.release()
	}
}

func wrap(e t.Event) eventWrapper   { return eventWrapper{event: e} }
func (l *EventLoop) emit(e t.Event) { l.dispatch(false, wrap(e)) }
func (l *EventLoop) dispatch(users bool, batch ...eventWrapper) {
	l.main()
	s := &l.state
	if l.closed {
		for _, e := range batch {
			e.drop()
		}
		return
	}
	origin := s.phase
	switch origin {
	case notLaunched, launching, inUserCallback:
		s.queue = append(s.queue, batch...)
		return
	case waiting, pollFinished, terminated:
		for _, e := range batch {
			e.drop()
		}
		if origin != terminated {
			panic("unexpected iOS event outside turn")
		}
		return
	}
	s.move(inUserCallback)
	flow := s.flow
	defer func() { s.flow = flow; s.move(origin) }()
	if users {
		l.drainUsers(&flow)
	}
	l.deliver(batch, &flow)
	for len(s.queue) > 0 {
		batch, s.queue = s.queue, nil
		l.deliver(batch, &flow)
		if users {
			l.drainUsers(&flow)
		}
	}
}

func (l *EventLoop) deliver(batch []eventWrapper, flow *t.ControlFlow) {
	defer func() {
		for _, e := range batch {
			e.drop()
		}
	}()
	for _, e := range batch {
		if l.closed {
			return
		}
		if e.dpi != nil {
			e.dpi.hidpi(e.event, *flow)
			continue
		}
		l.handler(e.event, &l.target, flow)
	}
}

func (l *EventLoop) DidFinishLaunching() {
	l.main()
	if !l.ui.SceneManifest() {
		l.ready()
	}
}

func (l *EventLoop) ready() {
	s := &l.state
	if l.closed || s.ready {
		return
	}
	s.ready = true
	keys := s.key
	s.key = nil
	l.fire(-math.MaxFloat64)
	for _, w := range keys {
		if w.live() && l.ui.RetainCount(w.id) > 1 {
			screen := l.ui.Screen(w.id)
			l.ui.Retain(screen)
			l.ui.SetScreen(w.id, 0)
			if w.live() {
				l.ui.SetScreen(w.id, screen)
			}
			l.ui.Release(screen)
			if w.live() {
				l.ui.SetRoot(w.id, 0)
			}
			if w.live() {
				l.ui.SetRoot(w.id, w.controller)
			}
			if w.live() {
				l.ui.MakeKey(w.id)
			}
		}
		l.ui.Release(w.id)
	}
	s.move(processingEvents)
	s.active = t.ControlFlowPoll{}
	batch := append([]eventWrapper{wrap(t.EventNewEvents{Cause: t.StartCauseInit{}})}, s.queue...)
	s.queue = nil
	l.dispatch(false, batch...)
}

func (l *EventLoop) fire(date float64) { l.api.CFRunLoopTimerSetNextFireDate(l.timer, date) }
func (l *EventLoop) Wakeup() {
	l.main()
	s := &l.state
	if l.closed || s.phase < processingEvents || s.phase == terminated {
		return
	}
	var cause t.StartCause
	switch f := s.flow.(type) {
	case t.ControlFlowPoll:
		cause = t.StartCausePoll{}
	case t.ControlFlowWait:
		cause = t.StartCauseWaitCancelled{Start: s.start}
	case t.ControlFlowWaitUntil:
		if l.now().Before(f.Instant) {
			cause = t.StartCauseWaitCancelled{Start: s.start, RequestedResume: &f.Instant}
		} else {
			cause = t.StartCauseResumeTimeReached{Start: s.start, RequestedResume: f.Instant}
		}
	}
	if s.phase != waiting && s.phase != pollFinished {
		panic("unexpected iOS wakeup")
	}
	s.move(processingEvents)
	s.active = s.flow
	l.emit(t.EventNewEvents{Cause: cause})
}

func (l *EventLoop) MainEventsCleared() {
	l.main()
	s := &l.state
	if l.closed || s.phase < processingEvents || s.phase == terminated {
		return
	}
	if s.phase != processingEvents {
		panic("unexpected iOS main end")
	}
	l.dispatch(true)
	l.emit(t.EventMainEventsCleared{})
	if l.closed {
		return
	}
	s.move(processingRedraws)
	var batch []eventWrapper
	for w := range s.gpu {
		if w.live() {
			batch = append(batch, wrap(t.EventRedrawRequested{WindowId: w.windowID()}))
		}
	}
	clear(s.gpu)
	if len(batch) > 0 {
		batch = append(batch, wrap(t.EventRedrawEventsCleared{}))
	}
	l.dispatch(false, batch...)
}

func (l *EventLoop) EventsCleared() {
	l.main()
	s := &l.state
	if l.closed || s.phase < processingEvents || s.phase == terminated {
		return
	}
	if _, exit := s.flow.(t.ControlFlowExitWithCode); exit {
		slog.Warn("tao: ControlFlow::Exit ignored on iOS")
		s.flow = s.active
	}
	changed := !s.active.Equal(s.flow)
	switch f := s.flow.(type) {
	case t.ControlFlowPoll:
		s.move(pollFinished)
		if changed {
			l.fire(-math.MaxFloat64)
		}
	case t.ControlFlowWait:
		s.start = l.now()
		s.move(waiting)
		if changed {
			l.fire(math.MaxFloat64)
		}
	case t.ControlFlowWaitUntil:
		s.start = l.now()
		s.move(waiting)
		if changed {
			delay := f.Instant.Sub(l.now())
			if delay <= 0 {
				l.fire(-math.MaxFloat64)
			} else {
				l.fire(l.api.CFAbsoluteTimeGetCurrent() + delay.Seconds())
			}
		}
	}
}

func (l *EventLoop) Terminate() {
	l.main()
	if l.closed || l.state.phase == terminated {
		return
	}
	l.legacy(t.WindowEventDestroyed{})
	l.state.move(terminated)
	handler := l.handler
	l.handler = nil
	flow := l.state.flow
	defer l.Close()
	handler(t.EventLoopDestroyed{}, &l.target, &flow)
}

func (l *EventLoop) atLeast(major, minor int) bool {
	v := l.ui.Version()
	return v.Major > major || v.Major == major && v.Minor >= minor
}
