// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/vibrancy"
	"github.com/choism4/gouri/internal/port/windowvibrancy"
)

// The window effects of tauri take the handle that this runtime gives. With another type they would do nothing.
func TestEffectsTakeTheHandle(t *testing.T) {
	want := windowvibrancy.RawWindowHandle{Kind: windowvibrancy.HandleWin32, HWND: 7}
	if got, ok := vibrancy.HandleOf(win32Handle(7)); !ok || got != want {
		t.Errorf("%+v %v", got, ok)
	}
	if got, ok := vibrancy.HandleOf(win32Handle(0)); ok {
		t.Errorf("no window gives %+v", got)
	}
}
