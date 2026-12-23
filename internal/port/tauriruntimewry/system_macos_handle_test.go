// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build darwin && !ios

package tauriruntimewry

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/vibrancy"
	"github.com/choism4/gouri/internal/port/windowvibrancy"
)

// The window effects of tauri take the handle that this runtime gives. With another type they would do nothing.
func TestEffectsTakeTheHandle(t *testing.T) {
	want := windowvibrancy.RawWindowHandle{Kind: windowvibrancy.HandleAppKit, NSView: 7}
	if got, ok := vibrancy.HandleOf(appKitHandle(7)); !ok || got != want {
		t.Errorf("%+v %v", got, ok)
	}
	if got, ok := vibrancy.HandleOf(appKitHandle(0)); ok {
		t.Errorf("no view gives %+v", got)
	}
}
