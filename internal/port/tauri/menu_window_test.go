// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"slices"
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// Menus for the tests of the windows: those of the port on a system that shows nothing. testMenus has the
// calls that a window makes, and wantMenus counts the owners.

var testMenus = struct {
	sync.Mutex
	made   []*menuInner
	calls  []string
	hook   func(call string)
	themes []muda.MenuTheme
	shown  bool
}{}

// sameThread is a handle of the runtime for whom every thread is the main one.
type sameThread struct{ rt.RuntimeHandle }

func (sameThread) RunOnMainThread(f func()) error     { f(); return nil }
func (sameThread) ReleaseOnMainThread(f func()) error { f(); return nil }

func newTestMenu(t *testing.T, id string) *Menu {
	t.Helper()
	testMenus.Lock()
	defer testMenus.Unlock()
	testMenus.calls, testMenus.hook, testMenus.shown, testMenus.themes = nil, nil, false, nil
	testMenus.made = slices.DeleteFunc(testMenus.made, func(m *menuInner) bool { return m.id == id }) // of another test
	system := testMenuBars{&headless{t: t, os: muda.TargetOSLinux, onMain: func() bool { return true }}}
	native, err := muda.NewMenuWithID(system, muda.NewMenuId(id))
	if err != nil {
		t.Fatal(err)
	}
	app := &AppHandle{handle: sameThread{}, core: &AppManager{state: NewStateManager()}}
	app.managerRef.app = app
	m := &Menu{}
	initMenuHandle(&m.menuHandle, app, system, native)
	testMenus.made = append(testMenus.made, m.inner)
	return m
}

type testMenuBars struct{ *headless }

func (testMenuBars) call(call string) error {
	testMenus.Lock()
	testMenus.calls = append(testMenus.calls, call)
	hook := testMenus.hook
	testMenus.Unlock()
	if hook != nil {
		hook(call)
	}
	return nil
}

// withWindow lends the label as the native window.
func (testMenuBars) withWindow(w *Window, f func(rt.RawWindow) error) error {
	return f(rt.RawWindow{GTKWindow: w.Label()})
}
func (s testMenuBars) initForWindow(_ *muda.Menu, w rt.RawWindow, _ muda.MenuTheme) error {
	label, ok := w.GTKWindow.(string)
	if !ok {
		return nil // while a runtime of the tests makes the window
	}
	return s.call("init " + label)
}
func (s testMenuBars) removeForWindow(_ *muda.Menu, w *Window) error {
	return s.call("remove " + w.Label())
}
func (s testMenuBars) hideForWindow(_ *muda.Menu, w *Window) error {
	return s.call("hide " + w.Label())
}
func (s testMenuBars) showForWindow(_ *muda.Menu, w *Window) error {
	return s.call("show " + w.Label())
}
func (s testMenuBars) isVisibleOnWindow(_ *muda.Menu, w *Window) bool {
	_ = s.call("visible " + w.Label())
	return testMenus.shown
}
func (s testMenuBars) setThemeForWindow(_ *muda.Menu, w *Window, theme muda.MenuTheme) error {
	testMenus.Lock()
	testMenus.themes = append(testMenus.themes, theme)
	testMenus.Unlock()
	return s.call("theme " + w.Label())
}

func (testMenuBars) haccel(*muda.Menu) uintptr           { return 0 }
func (testMenuBars) hpopupmenu(muda.ContextMenu) uintptr { return 0 }

// wantMenus checks how many owners the menus with this id have.
func wantMenus(t *testing.T, id string, want int) {
	t.Helper()
	testMenus.Lock()
	defer testMenus.Unlock()
	n := 0
	for _, m := range testMenus.made {
		if m.id == id {
			n += int(m.refs.Load())
		}
	}
	if n != want {
		t.Errorf("menu %s has %d owners, want %d", id, n, want)
	}
}

func TestApplicationMenuThemeCommand(t *testing.T) {
	for _, system := range []string{"windows", "linux", "darwin"} {
		t.Run(system, func(t *testing.T) {
			saveWindowGOOS(t, system)
			h := newTestHarness(system)
			plugin, err := appPluginForOS(system)
			if err != nil {
				t.Fatal(err)
			}
			menu := newTestMenu(t, "example")
			defer menu.Close()
			h.window.menu = &WindowMenu{Menu: menu}
			h.app.core.windows["no-menu"] = &Window{}
			for _, raw := range []string{`{"theme":"dark"}`, `{"theme":"light"}`, `{"theme":null}`} {
				_, response, _ := dispatchPlugin(t, plugin, h.webview, "plugin:app|set_app_theme", []byte(raw))
				if response.IsErr {
					t.Error(response.Err.Error())
				}
			}
			if h.rtH.themeSetCount != 3 || h.rtH.theme != nil {
				t.Fatal("runtime did not return to system theme")
			}
			var want []muda.MenuTheme
			if system == "windows" {
				want = []muda.MenuTheme{muda.MenuThemeDark, muda.MenuThemeLight, muda.MenuThemeAuto}
			}
			if !slices.Equal(testMenus.themes, want) {
				t.Errorf("menu themes %v, want %v", testMenus.themes, want)
			}
			wantMenus(t, "example", 1)
		})
	}
}
