// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in tauri-runtime: what std::sync::mpsc does for the events that can be vetoed.

package tauriruntime

import "sync"

// SendError is std::sync::mpsc::SendError: nobody waits for the value any more.
type SendError struct{}

func (SendError) Error() string { return "sending on a closed channel" }

// Sender is the half of a channel that an event carries. Copies are the same sender, and it may be
// used from every goroutine. The zero Sender has no receiver.
type Sender[T any] struct{ c *mpsc[T] }

// Receiver is the half that the runtime keeps while it delivers the event.
type Receiver[T any] struct{ c *mpsc[T] }

type mpsc[T any] struct {
	mu     sync.Mutex
	queue  []T
	closed bool
}

// NewChannel is std::sync::mpsc::channel. It never blocks the sender.
func NewChannel[T any]() (Sender[T], Receiver[T]) {
	c := &mpsc[T]{}
	return Sender[T]{c}, Receiver[T]{c}
}

// Send queues value. It fails with SendError once the runtime has taken its decision, that is when
// the event was kept longer than its delivery.
func (s Sender[T]) Send(value T) error {
	if s.c == nil {
		return SendError{}
	}
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	if s.c.closed {
		return SendError{}
	}
	s.c.queue = append(s.c.queue, value)
	return nil
}

// TryRecv returns the oldest value, or false if there is none. The first value decides.
func (r Receiver[T]) TryRecv() (value T, ok bool) {
	if r.c == nil {
		return value, false
	}
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	if len(r.c.queue) == 0 {
		return value, false
	}
	value = r.c.queue[0]
	r.c.queue = r.c.queue[1:]
	return value, true
}

// Close is the drop of the receiver. The runtime calls it when it has taken its decision.
func (r Receiver[T]) Close() {
	if r.c == nil {
		return
	}
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	r.c.closed, r.c.queue = true, nil
}
