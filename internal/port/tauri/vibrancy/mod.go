// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/vibrancy/mod.rs.

package vibrancy

import "github.com/choism4/gouri/internal/port/windowvibrancy"

// Effect mirrors tauri_utils::config::WindowEffect.
type Effect string

const (
	EffectAppearanceBased       Effect = "appearanceBased"
	EffectLight                 Effect = "light"
	EffectDark                  Effect = "dark"
	EffectMediumLight           Effect = "mediumLight"
	EffectUltraDark             Effect = "ultraDark"
	EffectTitlebar              Effect = "titlebar"
	EffectSelection             Effect = "selection"
	EffectMenu                  Effect = "menu"
	EffectPopover               Effect = "popover"
	EffectSidebar               Effect = "sidebar"
	EffectHeaderView            Effect = "headerView"
	EffectSheet                 Effect = "sheet"
	EffectWindowBackground      Effect = "windowBackground"
	EffectHudWindow             Effect = "hudWindow"
	EffectFullScreenUI          Effect = "fullScreenUI"
	EffectTooltip               Effect = "tooltip"
	EffectContentBackground     Effect = "contentBackground"
	EffectUnderWindowBackground Effect = "underWindowBackground"
	EffectUnderPageBackground   Effect = "underPageBackground"
	EffectLiquidGlassRegular    Effect = "liquidGlassRegular"
	EffectLiquidGlassClear      Effect = "liquidGlassClear"
	EffectMica                  Effect = "mica"
	EffectMicaDark              Effect = "micaDark"
	EffectMicaLight             Effect = "micaLight"
	EffectAcrylic               Effect = "acrylic"
	EffectBlur                  Effect = "blur"
	EffectTabbed                Effect = "tabbed"
	EffectTabbedDark            Effect = "tabbedDark"
	EffectTabbedLight           Effect = "tabbedLight"
)

// EffectState mirrors tauri_utils::config::WindowEffectState.
type EffectState string

const (
	EffectStateFollowsWindowActiveState EffectState = "followsWindowActiveState"
	EffectStateActive                   EffectState = "active"
	EffectStateInactive                 EffectState = "inactive"
)

// WindowEffectsConfig mirrors tauri_utils::config::WindowEffectsConfig.
type WindowEffectsConfig struct {
	Effects     []Effect
	State       *EffectState
	Radius      *float64
	Color       *windowvibrancy.Color
	Interactive *bool
}

// SetWindowEffectsMacOS mirrors vibrancy::set_window_effects on macOS.
func SetWindowEffectsMacOS(
	vibSys windowvibrancy.MacOSVibrancySys,
	glassSys windowvibrancy.MacOSLiquidGlassSys,
	handle windowvibrancy.RawWindowHandle,
	effects *WindowEffectsConfig,
) error {
	if effects != nil {
		ApplyEffectsMacOS(vibSys, glassSys, handle, *effects)
	} else {
		ClearEffectsMacOS(vibSys, glassSys, handle)
	}
	return nil
}

// SetWindowEffectsWindows mirrors vibrancy::set_window_effects on Windows.
func SetWindowEffectsWindows(
	sys windowvibrancy.WindowsVibrancySys,
	handle windowvibrancy.RawWindowHandle,
	effects *WindowEffectsConfig,
) error {
	if effects != nil {
		ApplyEffectsWindows(sys, handle, *effects)
	} else {
		ClearEffectsWindows(sys, handle)
	}
	return nil
}
