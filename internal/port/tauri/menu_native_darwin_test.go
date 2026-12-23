// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build darwin && !ios

package tauri

import (
	"testing"

	"github.com/choism4/gouri/internal/guitest"
)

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
