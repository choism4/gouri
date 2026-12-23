// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// The menu slice brings Clone, Close and the native hooks of Menu. Until then these stand in for
// them, and count: every handle has to be closed once.

var testMenus = struct {
	sync.Mutex
	open  map[*Menu]bool
	twice int
	calls []string
	hook  func(call string)
	shown bool
}{open: map[*Menu]bool{}}

func newTestMenu(t *testing.T, id string) *Menu {
	t.Helper()
	testMenus.Lock()
	defer testMenus.Unlock()
	testMenus.calls, testMenus.hook, testMenus.shown = nil, nil, false
	for old := range testMenus.open { // left by a window of another test
		if old.id == id {
			delete(testMenus.open, old)
		}
	}
	m := &Menu{id: id}
	testMenus.open[m] = true
	return m
}

func (m *Menu) Clone() *Menu {
	testMenus.Lock()
	defer testMenus.Unlock()
	if !testMenus.open[m] {
		panic("clone of a closed menu")
	}
	c := &Menu{id: m.id}
	testMenus.open[c] = true
	return c
}

func (m *Menu) Close() {
	testMenus.Lock()
	defer testMenus.Unlock()
	if !testMenus.open[m] {
		testMenus.twice++
	}
	delete(testMenus.open, m)
}

func (m *Menu) native(call string) {
	testMenus.Lock()
	if !testMenus.open[m] {
		testMenus.twice++
	}
	testMenus.calls = append(testMenus.calls, call)
	hook := testMenus.hook
	testMenus.Unlock()
	if hook != nil {
		hook(call)
	}
}

func (m *Menu) initForWindowNative(w *Window, _ *tauriutils.Theme) { m.native("init " + w.Label()) }
func (m *Menu) removeForWindowNative(w *Window)                    { m.native("remove " + w.Label()) }
func (m *Menu) hideForWindowNative(w *Window)                      { m.native("hide " + w.Label()) }
func (m *Menu) showForWindowNative(w *Window)                      { m.native("show " + w.Label()) }
func (m *Menu) isVisibleOnWindowNative(w *Window) bool {
	m.native("visible " + w.Label())
	return testMenus.shown
}
func (m *Menu) setThemeForWindowNative(w *Window, _ *tauriutils.Theme) {
	m.native("theme " + w.Label())
}

// wantMenus checks how many handles for id are open, and that none was used after its Close.
func wantMenus(t *testing.T, id string, want int) {
	t.Helper()
	testMenus.Lock()
	defer testMenus.Unlock()
	n := 0
	for m := range testMenus.open {
		if m.id == id {
			n++
		}
	}
	if n != want || testMenus.twice != 0 {
		t.Errorf("%d open handles of menu %s, want %d; %d uses of a closed one", n, id, want, testMenus.twice)
	}
	testMenus.twice = 0
}
