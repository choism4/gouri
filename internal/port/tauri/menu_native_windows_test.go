// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// withoutHandle is a window without an HWND. The one of the fake is a number that Windows does not know.
type withoutHandle struct{ rt.WindowDispatch }

func (withoutHandle) WindowHandle() (any, error) { return nil, rt.FailedToReceiveMessageError{} }

// The real menus of Windows, without a window: they are made, changed and released through this layer.
func TestNativeMenusOfWindows(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	main := newMainThread(t)
	app := buildOn(t, main, "main", menuPlugin)
	menu := need[*Menu](t)(DefaultMenu(app.AppHandle()))
	system := need[menuSystem](t)(menuSystemOf(app.AppHandle()))
	if system.targetOS() != muda.TargetOSWindows {
		t.Error(system.targetOS())
	}
	items := need[[]MenuItemKind](t)(menu.Items())
	if len(items) != 4 {
		t.Fatal(items)
	}
	for _, item := range items {
		sub := need[*Submenu](t)(item.AsSubmenuUnchecked())
		if popup := need[uintptr](t)(sub.HPopupMenu()); popup == 0 {
			t.Error(sub.ID(), "has no native menu")
		}
		if err := sub.SetText("new"); err != nil {
			t.Error(err)
		}
		if text := need[string](t)(sub.Text()); text != "new" {
			t.Error(text)
		}
	}
	icon := need[*IconMenuItem](t)(NewIconMenuItem(app, "I", true, ref(seed(1)), ref("Ctrl+Shift+A")))
	check := need[*CheckMenuItem](t)(NewCheckMenuItem(app, "C", true, true, nil))
	file, _ := items[0].AsSubmenu()
	for _, err := range []error{file.Append(icon), file.Insert(check, 0), icon.SetIcon(ref(seed(2))), check.SetChecked(false), file.Remove(icon)} {
		if err != nil {
			t.Error(err)
		}
	}
	if need[bool](t)(check.IsChecked()) {
		t.Error("checked")
	}
	main.do(func() {
		if menu.haccel() == 0 {
			t.Error("no table of accelerators")
		}
	})
	// The window has no HWND: nothing is shown and nothing is an error, as upstream.
	w := app.GetWindow("main")
	w.detached.Dispatcher = withoutHandle{w.detached.Dispatcher}
	if _, err := w.HWND(); err == nil {
		t.Fatal("the window has an HWND")
	}
	main.do(func() {
		if err := errors.Join(menu.Popup(w), file.PopupAt(w, dpi.PhysicalPosition{X: 1})); err != nil {
			t.Error(err)
		}
		if old, err := menu.SetAsWindowMenu(w); old != nil || err != nil {
			t.Error(old, err)
		}
		if visible, err := w.IsMenuVisible(); visible || err != nil {
			t.Error("a visible menu:", visible, err)
		}
		if err := errors.Join(w.HideMenu(), w.ShowMenu()); err != nil {
			t.Error(err)
		}
		old, err := w.RemoveMenu()
		if err != nil || old == nil || old.ID() != menu.ID() {
			t.Fatal("the menu of the window:", old, err)
		}
		old.Close()
	})
	for _, item := range append(items, icon.Kind(), check.Kind()) {
		item.Close()
	}
	icon.Close()
	check.Close()
	menu.Close()
	main.do(func() {})
	app.CleanupBeforeExit()
}
