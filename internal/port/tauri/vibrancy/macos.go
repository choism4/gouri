// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/vibrancy/macos.rs.

package vibrancy

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/choism4/gouri/internal/port/windowvibrancy"
)

// ApplyEffectsMacOS mirrors vibrancy::macos::apply_effects (src/vibrancy/macos.rs:14-114).
// Always clears previous effects first because window-vibrancy inserts a new subview on each call.
func ApplyEffectsMacOS(
	vibSys windowvibrancy.MacOSVibrancySys,
	glassSys windowvibrancy.MacOSLiquidGlassSys,
	handle windowvibrancy.RawWindowHandle,
	effects WindowEffectsConfig,
) {
	ClearEffectsMacOS(vibSys, glassSys, handle)

	for _, e := range effects.Effects {
		if e != EffectLiquidGlassRegular && e != EffectLiquidGlassClear {
			continue
		}
		style := windowvibrancy.GlassRegular
		if e == EffectLiquidGlassClear {
			style = windowvibrancy.GlassClear
		}
		opts := windowvibrancy.LiquidGlassOptions{
			Style:       style,
			TintColor:   effects.Color,
			Radius:      effects.Radius,
			Interactive: effects.Interactive,
		}
		err := windowvibrancy.ApplyLiquidGlass(glassSys, handle, opts)
		if err == nil {
			return
		}
		var wvErr *windowvibrancy.Error
		if errors.As(err, &wvErr) && wvErr.Kind == windowvibrancy.ErrUnsupportedPlatformVersion {
			// macOS 15 and below: fall back to Visual Effect material, if any.
			break
		}
		slog.Error(fmt.Sprintf("tauri: failed to apply liquid glass effect: %v", err))
		return
	}

	var material windowvibrancy.NSVisualEffectMaterial
	found := false
	for _, e := range effects.Effects {
		if m, ok := mapMacOSMaterial(e); ok {
			material = m
			found = true
			break
		}
	}
	if !found {
		return
	}

	var state *windowvibrancy.NSVisualEffectState
	if effects.State != nil {
		var st windowvibrancy.NSVisualEffectState
		switch *effects.State {
		case EffectStateFollowsWindowActiveState:
			st = windowvibrancy.StateFollowsWindowActiveState
		case EffectStateActive:
			st = windowvibrancy.StateActive
		case EffectStateInactive:
			st = windowvibrancy.StateInactive
		default:
			st = windowvibrancy.StateFollowsWindowActiveState
		}
		state = &st
	}
	_ = windowvibrancy.ApplyVibrancy(vibSys, handle, material, state, effects.Radius)
}

func mapMacOSMaterial(e Effect) (windowvibrancy.NSVisualEffectMaterial, bool) {
	switch e {
	case EffectAppearanceBased:
		return windowvibrancy.MaterialAppearanceBased, true
	case EffectLight:
		return windowvibrancy.MaterialLight, true
	case EffectDark:
		return windowvibrancy.MaterialDark, true
	case EffectMediumLight:
		return windowvibrancy.MaterialMediumLight, true
	case EffectUltraDark:
		return windowvibrancy.MaterialUltraDark, true
	case EffectTitlebar:
		return windowvibrancy.MaterialTitlebar, true
	case EffectSelection:
		return windowvibrancy.MaterialSelection, true
	case EffectMenu:
		return windowvibrancy.MaterialMenu, true
	case EffectPopover:
		return windowvibrancy.MaterialPopover, true
	case EffectSidebar:
		return windowvibrancy.MaterialSidebar, true
	case EffectHeaderView:
		return windowvibrancy.MaterialHeaderView, true
	case EffectSheet:
		return windowvibrancy.MaterialSheet, true
	case EffectWindowBackground:
		return windowvibrancy.MaterialWindowBackground, true
	case EffectHudWindow:
		return windowvibrancy.MaterialHudWindow, true
	case EffectFullScreenUI:
		return windowvibrancy.MaterialFullScreenUI, true
	case EffectTooltip:
		return windowvibrancy.MaterialTooltip, true
	case EffectContentBackground:
		return windowvibrancy.MaterialContentBackground, true
	case EffectUnderWindowBackground:
		return windowvibrancy.MaterialUnderWindowBackground, true
	case EffectUnderPageBackground:
		return windowvibrancy.MaterialUnderPageBackground, true
	default:
		return 0, false
	}
}

// ClearEffectsMacOS mirrors vibrancy::macos::clear_effects.
func ClearEffectsMacOS(
	vibSys windowvibrancy.MacOSVibrancySys,
	glassSys windowvibrancy.MacOSLiquidGlassSys,
	handle windowvibrancy.RawWindowHandle,
) {
	_, _ = windowvibrancy.ClearVibrancy(vibSys, handle)
	_, _ = windowvibrancy.ClearLiquidGlass(glassSys, handle)
}
