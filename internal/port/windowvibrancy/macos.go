// Copyright 2019-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from window-vibrancy 0.8.1, src/macos/mod.rs.

package windowvibrancy

// NSVisualEffectMaterial mirrors window_vibrancy::NSVisualEffectMaterial.
type NSVisualEffectMaterial uint64

const (
	MaterialAppearanceBased       NSVisualEffectMaterial = 0
	MaterialLight                 NSVisualEffectMaterial = 1
	MaterialDark                  NSVisualEffectMaterial = 2
	MaterialTitlebar              NSVisualEffectMaterial = 3
	MaterialSelection             NSVisualEffectMaterial = 4
	MaterialMenu                  NSVisualEffectMaterial = 5
	MaterialPopover               NSVisualEffectMaterial = 6
	MaterialSidebar               NSVisualEffectMaterial = 7
	MaterialMediumLight           NSVisualEffectMaterial = 8
	MaterialUltraDark             NSVisualEffectMaterial = 9
	MaterialHeaderView            NSVisualEffectMaterial = 10
	MaterialSheet                 NSVisualEffectMaterial = 11
	MaterialWindowBackground      NSVisualEffectMaterial = 12
	MaterialHudWindow             NSVisualEffectMaterial = 13
	MaterialFullScreenUI          NSVisualEffectMaterial = 15
	MaterialTooltip               NSVisualEffectMaterial = 17
	MaterialContentBackground     NSVisualEffectMaterial = 18
	MaterialUnderWindowBackground NSVisualEffectMaterial = 21
	MaterialUnderPageBackground   NSVisualEffectMaterial = 22
)

// NSVisualEffectState mirrors window_vibrancy::NSVisualEffectState.
type NSVisualEffectState uint64

const (
	StateFollowsWindowActiveState NSVisualEffectState = 0
	StateActive                   NSVisualEffectState = 1
	StateInactive                 NSVisualEffectState = 2
)

// NSGlassEffectViewStyle mirrors window_vibrancy::NSGlassEffectViewStyle.
type NSGlassEffectViewStyle uint64

const (
	GlassRegular            NSGlassEffectViewStyle = 0
	GlassClear              NSGlassEffectViewStyle = 1
	GlassDock               NSGlassEffectViewStyle = 2
	GlassAppIcons           NSGlassEffectViewStyle = 3
	GlassWidgets            NSGlassEffectViewStyle = 4
	GlassText               NSGlassEffectViewStyle = 5
	GlassAvPlayer           NSGlassEffectViewStyle = 6
	GlassFaceTime           NSGlassEffectViewStyle = 7
	GlassControlCenter      NSGlassEffectViewStyle = 8
	GlassNotificationCenter NSGlassEffectViewStyle = 9
	GlassMonogram           NSGlassEffectViewStyle = 10
	GlassBubbles            NSGlassEffectViewStyle = 11
	GlassIdentity           NSGlassEffectViewStyle = 12
	GlassFocusBorder        NSGlassEffectViewStyle = 13
	GlassFocusPlatter       NSGlassEffectViewStyle = 14
	GlassKeyboard           NSGlassEffectViewStyle = 15
	GlassSidebar            NSGlassEffectViewStyle = 16
	GlassAbuttedSidebar     NSGlassEffectViewStyle = 17
	GlassInspector          NSGlassEffectViewStyle = 18
	GlassControl            NSGlassEffectViewStyle = 19
	GlassLoupe              NSGlassEffectViewStyle = 20
	GlassSlider             NSGlassEffectViewStyle = 21
	GlassCamera             NSGlassEffectViewStyle = 22
	GlassCartouchePopover   NSGlassEffectViewStyle = 23
)
