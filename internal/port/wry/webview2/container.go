// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not a translation: knows whether a container window still exists. Upstream keeps the
// bare HWND and uses it after the window is gone. Windows gives handles out again, so
// that can hit a window of somebody else, and DestroyWindow then destroys it.

package webview2

import "sync"

type containerKey struct {
	sys  Sys
	hwnd HWND
}

// container is a container window. gone is set from its own WM_NCDESTROY.
type container struct {
	sys  Sys
	hwnd HWND
	gone bool
}

var (
	containersMu sync.Mutex
	containers   = map[containerKey]*container{}
)

func containerCreated(sys Sys, hwnd HWND) {
	containersMu.Lock()
	containers[containerKey{sys, hwnd}] = &container{sys: sys, hwnd: hwnd}
	containersMu.Unlock()
}

func containerDestroyed(sys Sys, hwnd HWND) {
	key := containerKey{sys, hwnd}
	containersMu.Lock()
	if c := containers[key]; c != nil {
		c.gone = true
		delete(containers, key)
	}
	containersMu.Unlock()
}

// containerOf returns the container for a window that was just created. If the class has
// the procedure of another module, no message arrives here, and the container counts as
// alive for good. Otherwise an unknown window is one that was destroyed already.
func containerOf(sys Sys, hwnd HWND, ownClass bool) *container {
	containersMu.Lock()
	defer containersMu.Unlock()
	if c := containers[containerKey{sys, hwnd}]; c != nil {
		return c
	}
	return &container{sys: sys, hwnd: hwnd, gone: ownClass}
}

// destroy destroys the window, unless that has happened.
func (c *container) destroy() {
	if !c.gone {
		_ = c.sys.DestroyWindow(c.hwnd)
	}
}
