// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build darwin && !ios

package tauri

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

// The runtime gives a window as appKitWindowHandle. Its view has to reach muda.
func TestPopupGetsTheView(t *testing.T) {
	guitest.Headless(t, "the call of muda that opens the menu is replaced")
	_, w, disp, _, _ := newTestWindowEnv(t, "main")
	disp.handle = appKitWindowHandle{NSView: 22}
	planted := errors.New("planted")
	var got []any
	old := showContextMenuForNSView
	defer func() { showContextMenuForNSView = old }()
	showContextMenuForNSView = func(_ muda.ContextMenu, view uintptr, position dpi.Position) (bool, error) {
		got = append(got, view, position)
		return false, planted
	}
	at := dpi.LogicalPosition{X: 3, Y: 4}
	if err := (macosMenus{}).popup(nil, w, at); err != planted {
		t.Error(err)
	}
	if len(got) != 2 || got[0] != uintptr(22) || got[1] != dpi.Position(at) {
		t.Errorf("muda got %v", got)
	}
}

// The window comes from the view, as [view window]. An object of a class of the test answers, not AppKit.
func TestWindowOfAView(t *testing.T) {
	if err := objc.LoadFrameworks(); err != nil {
		t.Fatal(err)
	}
	class, err := pureobjc.RegisterClass("GouriTestViewInAWindow", objc.Class("NSObject"), nil, nil, []pureobjc.MethodDef{
		{Cmd: objc.Sel("window"), Fn: func(pureobjc.ID, pureobjc.SEL) uintptr { return 11 }},
	})
	if err != nil {
		t.Fatal(err)
	}
	view := pureobjc.ID(class).Send(objc.Sel("new"))
	defer objc.Release(view)
	if window := nsViewWindow(uintptr(view)); window != 11 {
		t.Errorf("the window is %d", window)
	}
}

// A window without an NSView shows no context menu, without an error. AppKit is not used for that.
func TestPopupWithoutAView(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and AppKit is not called")
	main := newMainThread(t)
	app := buildOn(t, main, "main", menuPlugin)
	w := app.GetWindow("main")
	main.do(func() {
		if _, err := w.NSView(); err == nil {
			t.Error("the window of the fake has a view")
		} else if err := (macosMenus{}).popup(nil, w, nil); err != nil {
			t.Error(err)
		}
	})
}
