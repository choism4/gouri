// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Not in upstream: what objc2 does for a class made with define_class!. The state of an
// object is found from self and dropped in dealloc, and an object is kept alive while one of
// its methods runs. See OWNERSHIP.md.

package macos

import (
	"log/slog"
	"runtime/debug"
)

// The ivars of the live objects of the three classes. Main thread only.
var (
	windows   = map[ID]*WindowState{}
	views     = map[ID]*ViewState{}
	delegates = map[ID]*WindowDelegate{}
)

// moveState follows an init that returned another object than alloc.
func moveState[S any](m map[ID]*S, from, to ID, renamed func(*S)) {
	state, ok := m[from]
	delete(m, from)
	if ok && to != 0 {
		renamed(state)
		m[to] = state
	}
}

// ownedRef is a reference that several copies of a Go value share, so that it is released once
// and no copy uses it afterwards. Main thread only.
type ownedRef struct{ id ID }

// get returns the object, not retained for the caller, or 0 once it has been released.
func (r *ownedRef) get() ID {
	if r == nil {
		return 0
	}
	return r.id
}

// take returns the object with the reference, and 0 from then on.
func (r *ownedRef) take() ID {
	id := r.get()
	if id != 0 {
		r.id = 0
	}
	return id
}

// weakWindow is objc2::rc::Weak<NSWindow>. It points to the state, not to the address,
// which a later window can get.
type weakWindow struct{ state *WindowState }

// load returns the window, owned by the caller, or 0 if it is gone.
func (w weakWindow) load() ID {
	if w.state == nil || windows[w.state.self] != w.state {
		return 0
	}
	return sys.Retain(w.state.self)
}

// closed tells whether the window has been closed, also if it is gone since.
func (w weakWindow) closed() bool { return w.state != nil && w.state.closed }

// Keep self alive across reentrant calls and catch panics before they can
// cross the native boundary. Use the existing pool during event dispatch.
func enterInCurrentPool[S any](m map[ID]*S, self ID, name string, fn func(*S)) {
	state, ok := m[self]
	if !ok {
		return // being deallocated
	}
	sys.Retain(self)
	defer sys.Release(self)
	defer recoverCallback(name)
	fn(state)
}

func enter[S any](m map[ID]*S, self ID, name string, fn func(*S)) {
	enterInCurrentPool(m, self, name, func(state *S) {
		sys.AutoreleasePool(func() { fn(state) })
	})
}

// A window goes on to the superclass in its callbacks, also when it has been closed. A view
// and a delegate do nothing after that: the last event has been delivered.

func enterWindow(self ID, name string, fn func(*WindowState)) { enter(windows, self, name, fn) }

func enterView(self ID, name string, fn func(*ViewState)) {
	enter(views, self, name, func(v *ViewState) {
		if !v.nsWindow.closed() {
			fn(v)
		}
	})
}

func enterDelegate(self ID, name string, fn func(*WindowDelegate)) {
	enter(delegates, self, name, func(d *WindowDelegate) {
		if !d.closed() {
			fn(d)
		}
	})
}

func recoverCallback(name string) {
	if r := recover(); r != nil {
		slog.Error("tao: panic in callback", "callback", name, "panic", r, "stack", string(debug.Stack()))
	}
}

// deallocWindow, deallocView and deallocDelegate are called by dealloc, before it goes on
// to that of the superclass.
func deallocWindow(self ID) { delete(windows, self) }
func deallocView(self ID)   { delete(views, self) }

func deallocDelegate(self ID) {
	if d, ok := delegates[self]; ok {
		delete(delegates, self)
		defer recoverCallback("dealloc")
		d.drop()
	}
}
