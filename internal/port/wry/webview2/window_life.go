// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not a translation: knows whether a window still exists. Upstream keeps bare HWNDs and
// uses them after the windows are gone. Windows gives the numbers out again, so that
// can move, hide or destroy a window of somebody else.

package webview2

import "sync"

type windowKey struct {
	sys  Sys
	hwnd HWND
}

// windowLife is one window from its creation to its end. Another window that gets the
// same number later has another windowLife.
type windowLife struct {
	sys  Sys
	hwnd HWND
	gone bool // set from WM_NCDESTROY

	// watched is false if the system refused the subclass that reports the end, as it does
	// for a window of another thread. Then gone says nothing.
	watched bool
	users   int // calls of watchWindow and retain without unwatch

	// slot is the reference data of the parent subclass on this window, or 0.
	slot uintptr

	dispatcher *dispatcher // of a container, see dispatcherOf
}

var (
	windowMu    sync.Mutex
	windowLives = map[windowKey]*windowLife{} // the watched windows that exist
)

const lifeSubclassID = uintptr(1)

// lifeSubclassProc reports the end of a window that has another class.
var lifeSubclassProc = &SubclassProc{}

func init() { lifeSubclassProc.Fn = lifeSubclass }

func lifeSubclass(sys Sys, hwnd HWND, msg uint32, wparam, lparam, _, _ uintptr) uintptr {
	if msg == WM_NCDESTROY {
		windowDestroyed(sys, hwnd)
		sys.RemoveWindowSubclass(hwnd, lifeSubclassProc, lifeSubclassID)
	}
	return sys.DefSubclassProc(hwnd, msg, wparam, lparam)
}

// windowCreated is called from WM_NCCREATE of the container class.
func windowCreated(sys Sys, hwnd HWND) {
	windowDestroyed(sys, hwnd) // whatever had the number does not exist anymore
	windowMu.Lock()
	windowLives[windowKey{sys, hwnd}] = &windowLife{sys: sys, hwnd: hwnd, watched: true}
	windowMu.Unlock()
}

func windowDestroyed(sys Sys, hwnd HWND) {
	key := windowKey{sys, hwnd}
	windowMu.Lock()
	life := windowLives[key]
	if life != nil {
		life.gone = true
		delete(windowLives, key)
	}
	windowMu.Unlock()
	if life != nil {
		// WM_DESTROY has done this, unless somebody kept the message.
		dropSubclassEntry(life.slot)
		if life.dispatcher != nil {
			life.dispatcher.end()
		}
	}
}

// watchWindow returns the life of a window that exists now.
func watchWindow(sys Sys, hwnd HWND) *windowLife {
	key := windowKey{sys, hwnd}
	windowMu.Lock()
	defer windowMu.Unlock()
	life := windowLives[key]
	if life == nil {
		life = &windowLife{sys: sys, hwnd: hwnd}
		// This sends no message.
		life.watched = sys.SetWindowSubclass(hwnd, lifeSubclassProc, lifeSubclassID, 0)
		if life.watched {
			windowLives[key] = life
		}
	}
	life.users++
	return life
}

// retain is watchWindow for a window that is watched already.
func (l *windowLife) retain() *windowLife {
	windowMu.Lock()
	l.users++
	windowMu.Unlock()
	return l
}

// unwatch gives the life back. The last one takes the subclass away. A window of the
// container class has none, and stays known until its end.
func (l *windowLife) unwatch() {
	windowMu.Lock()
	defer windowMu.Unlock()
	l.users--
	if l.users > 0 || l.gone || !l.watched {
		return
	}
	if l.sys.RemoveWindowSubclass(l.hwnd, lifeSubclassProc, lifeSubclassID) {
		delete(windowLives, windowKey{l.sys, l.hwnd})
	}
}

// containerLife returns the life of a container that CreateWindowExW has just returned,
// or nil if its end cannot be noticed. ownClass says that the class has our procedure.
func containerLife(sys Sys, parent, hwnd HWND, ownClass bool) *windowLife {
	if ownClass {
		windowMu.Lock()
		defer windowMu.Unlock()
		if life := windowLives[windowKey{sys, hwnd}]; life != nil {
			life.users++
			return life
		}
	} else if sys.IsChild(parent, hwnd) {
		life := watchWindow(sys, hwnd)
		if life.watched {
			return life
		}
		life.unwatch()
		return nil
	}
	// Destroyed while it was made. The number may be somebody else's by now.
	return &windowLife{sys: sys, hwnd: hwnd, gone: true, watched: true, users: 1}
}

// destroy destroys the window, unless that has happened.
func (l *windowLife) destroy() error {
	if l.gone {
		return nil
	}
	return l.sys.DestroyWindow(l.hwnd)
}
