// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream: what objc2 does for a class made with define_class!. The state of an
// object is found from self and dropped in dealloc, and an object is kept alive while one of
// its methods runs. See OWNERSHIP.md.

package wkwebview

import (
	"log/slog"
	"runtime/debug"
)

// The ivars of the live objects. Main thread only.
var (
	webviews            = map[ID]*wryWebViewIvars{}
	parents             = map[ID]*wryWebViewParentIvars{}
	messageDelegates    = map[ID]*wryWebViewDelegateIvars{}
	titleObservers      = map[ID]*documentTitleChangedObserverIvars{}
	schemeHandlers      = map[ID]*urlSchemeHandlerIvars{}
	navigationDelegates = map[ID]*wryNavigationDelegateIvars{}
	downloadDelegates   = map[ID]*wryDownloadDelegateIvars{}
	uiDelegates         = map[ID]*wryWebViewUIDelegateIvars{}
	windowDelegates     = map[ID]*wryNSWindowDelegateIvars{}
)

// newObject is alloc, set_ivars and init. It returns an owned reference, or 0. The object
// owns what is in state, which dealloc drops, also if init fails. Only if there is no object at
// all, unused has to do that.
func newObject[S any](m map[ID]*S, state *S, alloc func() ID, init func(ID) ID, unused func()) ID {
	self := allocObject(m, state, alloc)
	if self == 0 {
		unused()
		return 0
	}
	return init(self)
}

// allocObject is alloc and set_ivars. It returns an owned object that init has to be called on, or 0.
func allocObject[S any](m map[ID]*S, state *S, alloc func() ID) ID {
	self := alloc()
	if self != 0 {
		m[self] = state
	}
	return self
}

// enterObject runs a callback of the object self, which stays alive until it returns, in an
// autorelease pool. A panic is logged and not passed on into the native caller.
func enterObject[S any](m map[ID]*S, self ID, name string, fn func(*S)) {
	state, ok := m[self]
	if !ok {
		return // being deallocated
	}
	sys.Retain(self)
	defer sys.Release(self)
	defer recoverCallback(name)
	sys.AutoreleasePool(func() { fn(state) })
}

func recoverCallback(name string) {
	if r := recover(); r != nil {
		slog.Error("wry: panic in callback", "callback", name, "panic", r, "stack", string(debug.Stack()))
	}
}

// deallocObject is called by dealloc of every class of this package, before it goes on to that of
// the superclass.
func deallocObject(self ID) {
	defer recoverCallback("dealloc")
	delete(webviews, self)
	delete(parents, self)
	delete(schemeHandlers, self)
	delete(downloadDelegates, self)
	delete(uiDelegates, self)
	delete(windowDelegates, self)
	if d, ok := navigationDelegates[self]; ok {
		delete(navigationDelegates, self)
		d.drop()
	}
	if d, ok := messageDelegates[self]; ok {
		delete(messageDelegates, self)
		sys.Release(d.controller)
	}
	if o, ok := titleObservers[self]; ok {
		delete(titleObservers, self)
		o.drop(self)
	}
}
