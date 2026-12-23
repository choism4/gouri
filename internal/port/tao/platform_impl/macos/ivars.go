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

// enter runs a callback of the object self, which stays alive until it returns, in an
// autorelease pool. A panic is logged and not passed on into the native caller.
func enter[S any](m map[ID]*S, self ID, name string, fn func(*S)) {
	state, ok := m[self]
	if !ok {
		return // being deallocated
	}
	sys.Retain(self)
	defer sys.Release(self)
	defer recoverCallback(name)
	sys.AutoreleasePool(func() { fn(state) })
}

func enterWindow(self ID, name string, fn func(*WindowState))      { enter(windows, self, name, fn) }
func enterView(self ID, name string, fn func(*ViewState))          { enter(views, self, name, fn) }
func enterDelegate(self ID, name string, fn func(*WindowDelegate)) { enter(delegates, self, name, fn) }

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
