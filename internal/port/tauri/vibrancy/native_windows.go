// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package vibrancy

import (
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/windowvibrancy"
)

// SetWindowEffects is vibrancy::set_window_effects for the HWND of a window of the runtime, a uintptr. It removes
// them if effects is nil. As upstream it does nothing with a handle of another system.
func SetWindowEffects(handle any, effects *tauriutils.WindowEffectsConfig) error {
	hwnd, ok := handle.(uintptr)
	if !ok || hwnd == 0 {
		return nil
	}
	raw := windowvibrancy.RawWindowHandle{Kind: windowvibrancy.HandleWin32, HWND: hwnd}
	return SetWindowEffectsWindows(windowvibrancy.NativeWindows(), raw, fromConfig(effects))
}
