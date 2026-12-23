// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package vibrancy

import (
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/windowvibrancy"
)

// HandleOf is the handle that System.WindowHandle of tauriruntimewry returns, for window-vibrancy. It says no to
// any other, and to none. A test of tauriruntimewry checks that the two agree.
func HandleOf(handle any) (windowvibrancy.RawWindowHandle, bool) {
	hwnd, ok := handle.(uintptr)
	if !ok || hwnd == 0 {
		return windowvibrancy.RawWindowHandle{}, false
	}
	return windowvibrancy.RawWindowHandle{Kind: windowvibrancy.HandleWin32, HWND: hwnd}, true
}

// SetWindowEffects is vibrancy::set_window_effects for the HWND of a window of the runtime, a uintptr. It removes
// them if effects is nil. As upstream it does nothing with a handle of another system.
func SetWindowEffects(handle any, effects *tauriutils.WindowEffectsConfig) error {
	raw, ok := HandleOf(handle)
	if !ok {
		return nil
	}
	return SetWindowEffectsWindows(windowvibrancy.NativeWindows(), raw, fromConfig(effects))
}
