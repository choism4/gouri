// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/vibrancy/windows.rs.
//
// Upstream quirk preserved verbatim:
//   - ClearEffectsWindows clears blur, acrylic, and mica, and does NOT call
//     clear_tabbed (matching src/vibrancy/windows.rs:48-52).

package vibrancy

import "github.com/choism4/gouri/internal/port/windowvibrancy"

// ApplyEffectsWindows mirrors vibrancy::windows::apply_effects.
func ApplyEffectsWindows(sys windowvibrancy.WindowsVibrancySys, handle windowvibrancy.RawWindowHandle, effects WindowEffectsConfig) {
	var chosen Effect
	found := false
	for _, e := range effects.Effects {
		switch e {
		case EffectMica, EffectMicaDark, EffectMicaLight,
			EffectAcrylic, EffectBlur,
			EffectTabbed, EffectTabbedDark, EffectTabbedLight:
			chosen = e
			found = true
		}
		if found {
			break
		}
	}
	if !found {
		return
	}

	t := true
	f := false
	switch chosen {
	case EffectBlur:
		_ = windowvibrancy.ApplyBlur(sys, handle, effects.Color)
	case EffectAcrylic:
		_ = windowvibrancy.ApplyAcrylic(sys, handle, effects.Color)
	case EffectMica:
		_ = windowvibrancy.ApplyMica(sys, handle, nil)
	case EffectMicaDark:
		_ = windowvibrancy.ApplyMica(sys, handle, &t)
	case EffectMicaLight:
		_ = windowvibrancy.ApplyMica(sys, handle, &f)
	case EffectTabbed:
		_ = windowvibrancy.ApplyTabbed(sys, handle, nil)
	case EffectTabbedDark:
		_ = windowvibrancy.ApplyTabbed(sys, handle, &t)
	case EffectTabbedLight:
		_ = windowvibrancy.ApplyTabbed(sys, handle, &f)
	}
}

// ClearEffectsWindows mirrors vibrancy::windows::clear_effects.
// Note: upstream does not call clear_tabbed.
func ClearEffectsWindows(sys windowvibrancy.WindowsVibrancySys, handle windowvibrancy.RawWindowHandle) {
	_ = windowvibrancy.ClearBlur(sys, handle)
	_ = windowvibrancy.ClearAcrylic(sys, handle)
	_ = windowvibrancy.ClearMica(sys, handle)
}
