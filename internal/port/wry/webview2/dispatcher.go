// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webview2/mod.rs: dispatch_handler,
// main_thread_dispatcher_proc and attach_main_thread_dispatcher (1281-1361).
//
// Upstream sends the address of a boxed function through the message queue. Here it is a
// number, and the dispatcher of the container has the functions. So a message of another
// process cannot run an address of its choice, and what the queue loses when the
// window ends is not lost here.

package webview2

import (
	"sync"
	"sync/atomic"
)

const mainThreadDispatcherSubclassID = uintptr(WM_USER + 0x66)

const execMessageName = "Wry::ExecMsg"

// dispatcher belongs to the life of a container. Everything except post, and what post
// uses, is for the thread of the window.
type dispatcher struct {
	life    *windowLife
	message uint32 // EXEC_MSG_ID

	mu     sync.Mutex
	ended  bool
	posted map[uintptr]postedFunction

	// requests are the web resource requests without an answer.
	requests map[*protocolRequest]struct{}
	cell     *DragDropCell
}

// postedFunction is the boxed FnOnce. drop releases what it has if it never runs. It may
// be nil.
type postedFunction struct{ run, drop func() }

var postedLast atomic.Uintptr

// dispatcherOf returns the dispatcher of a container that exists, or nil.
func dispatcherOf(sys Sys, hwnd HWND) *dispatcher {
	windowMu.Lock()
	defer windowMu.Unlock()
	life := windowLives[windowKey{sys, hwnd}]
	if life == nil {
		return nil
	}
	if life.dispatcher == nil {
		life.dispatcher = &dispatcher{
			life:     life,
			message:  sys.RegisterWindowMessageA(execMessageName),
			posted:   map[uintptr]postedFunction{},
			requests: map[*protocolRequest]struct{}{},
		}
	}
	return life.dispatcher
}

// post is dispatch_handler (1290). It may be called on every thread if drop is nil.
//
// Upstream ignores that the message cannot be posted, as when the queue is full, and the
// function never runs. So does this.
func (d *dispatcher) post(run, drop func()) {
	// The window cannot end under the lock, so the number is still its own.
	d.mu.Lock()
	ended := d.ended
	if !ended {
		id := postedLast.Add(1)
		d.posted[id] = postedFunction{run, drop}
		_ = d.life.sys.PostMessageW(d.life.hwnd, d.message, id, 0)
	}
	d.mu.Unlock()
	if ended && drop != nil {
		drop()
	}
}

func (d *dispatcher) take(id uintptr) (postedFunction, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	function, ok := d.posted[id]
	delete(d.posted, id)
	return function, ok
}

// end is called when the window ends, before Windows can use its number again.
func (d *dispatcher) end() {
	d.mu.Lock()
	d.ended = true
	posted := d.posted
	d.posted = nil
	d.mu.Unlock()
	for _, function := range posted {
		if function.drop != nil {
			function.drop()
		}
	}
	for request := range d.requests {
		delete(d.requests, request)
		request.release()
	}
}

// mainThreadDispatcherProc is main_thread_dispatcher_proc (1318).
var mainThreadDispatcherProc = &SubclassProc{}

func init() { mainThreadDispatcherProc.Fn = mainThreadDispatcher }

func mainThreadDispatcher(sys Sys, hwnd HWND, msg uint32, wparam, lparam, _, dwRefData uintptr) uintptr {
	if d := dispatcherOf(sys, hwnd); d != nil {
		if msg == d.message {
			if function, ok := d.take(wparam); ok {
				function.run()
				if !d.life.gone {
					sys.RedrawWindow(hwnd, RDW_INTERNALPAINT)
				}
			}
			return 0
		}
		if msg == WM_DESTROY && dwRefData != 0 {
			// Drop the drag drop controller to revoke its drop targets: the descendants of the
			// container they are registered on still exist at this point.
			d.attach(nil)
			cell := d.cell
			d.cell = nil
			cell.Take()
			if d.life.gone {
				return 0
			}
		}
	}
	return sys.DefSubclassProc(hwnd, msg, wparam, lparam)
}

// attach is attach_main_thread_dispatcher (1353). It subclasses the container, or updates
// the reference data of the subclass if it is already attached. cell, if there is one, is
// emptied on WM_DESTROY.
//
// Upstream quirk: a failure is ignored. Then no posted function runs.
func (d *dispatcher) attach(cell *DragDropCell) {
	if d.life.gone {
		return
	}
	data := uintptr(0)
	if cell != nil {
		d.cell, data = cell, 1
	}
	d.life.sys.SetWindowSubclass(d.life.hwnd, mainThreadDispatcherProc, mainThreadDispatcherSubclassID, data)
}
