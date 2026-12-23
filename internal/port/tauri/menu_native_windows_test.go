// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// The real menus of Windows, without a window: they are made, changed and released through this layer.
func TestNativeMenusOfWindows(t *testing.T) {
	main := newMainThread(t)
	b := fakeBuilder(nil)
	o := b.owner.Load()
	o.factory = menuFactory{loop: &menuLoop{handle: main}}
	o.core = []func() (*Plugin, error){menuPlugin}
	app, err := b.Build(&Context{PackageInfo: tauriutils.PackageInfo{Name: "test", Version: "0.1.0"}})
	if err != nil {
		t.Fatal(err)
	}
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
	for _, item := range append(items, icon.Kind(), check.Kind()) {
		item.Close()
	}
	icon.Close()
	check.Close()
	menu.Close()
	main.do(func() {})
	app.CleanupBeforeExit()
}
