// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/menu_event.rs.
//
// MENU_EVENT_HANDLER is a OnceCell: the first call of SetMenuEventHandler, or the first event sent
// without a handler, decides for the rest of the process.

package muda

import "sync"

// MenuEvent describes a menu event emitted when a menu item is activated.
type MenuEvent struct {
	// Id is the identifier of the menu item which triggered this event.
	Id MenuId
}

// ID returns the MenuId of the menu item which triggered this event.
func (e MenuEvent) ID() MenuId { return e.Id }

// MenuEventHandler is the callback registered via SetMenuEventHandler.
type MenuEventHandler func(event MenuEvent)

// EventReceiver is the receiving end of an unbounded channel (crossbeam_channel::unbounded).
// Sending never waits and never drops, and events come out in the order they were sent. It may be
// used from any goroutine; each event goes to one receiver.
type EventReceiver struct {
	mu    sync.Mutex
	queue []MenuEvent
	ready chan struct{}
}

func newEventReceiver() *EventReceiver {
	return &EventReceiver{ready: make(chan struct{}, 1)}
}

func (r *EventReceiver) send(event MenuEvent) {
	r.mu.Lock()
	r.queue = append(r.queue, event)
	r.mu.Unlock()
	r.signal()
}

func (r *EventReceiver) signal() {
	select {
	case r.ready <- struct{}{}:
	default:
	}
}

// TryRecv returns the next event, or false if there is none now.
func (r *EventReceiver) TryRecv() (MenuEvent, bool) {
	r.mu.Lock()
	if len(r.queue) == 0 {
		r.mu.Unlock()
		return MenuEvent{}, false
	}
	event := r.queue[0]
	r.queue[0] = MenuEvent{}
	r.queue = r.queue[1:]
	more := len(r.queue) > 0
	if !more {
		r.queue = nil
	}
	r.mu.Unlock()
	if more {
		// Ready holds one signal, which another receiver may be waiting for.
		r.signal()
	}
	return event, true
}

// Recv waits for the next event.
func (r *EventReceiver) Recv() MenuEvent {
	for {
		if event, ok := r.TryRecv(); ok {
			return event
		}
		<-r.ready
	}
}

// Ready is for a select statement: it delivers a value when there may be events. Call TryRecv until
// it returns false after that.
func (r *EventReceiver) Ready() <-chan struct{} { return r.ready }

// Len returns the number of events waiting.
func (r *EventReceiver) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.queue)
}

var (
	menuChannel      = newEventReceiver()
	menuEventMu      sync.Mutex
	menuEventInit    bool
	menuEventHandler MenuEventHandler
)

// MenuEventReceiver returns the process-wide receiver. It gets no events if SetMenuEventHandler was
// called with a handler.
func MenuEventReceiver() *EventReceiver { return menuChannel }

// SetMenuEventHandler sets a handler for new menu events, or, with nil, settles on the receiver.
// Only the first call counts.
func SetMenuEventHandler(handler MenuEventHandler) {
	menuEventMu.Lock()
	defer menuEventMu.Unlock()
	if !menuEventInit {
		menuEventInit = true
		menuEventHandler = handler
	}
}

// SendMenuEvent hands event to the handler if there is one, otherwise to the receiver. No lock is
// held while the handler runs.
func SendMenuEvent(event MenuEvent) {
	menuEventMu.Lock()
	menuEventInit = true
	handler := menuEventHandler
	menuEventMu.Unlock()
	if handler != nil {
		handler(event)
		return
	}
	menuChannel.send(event)
}
