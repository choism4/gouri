// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4 src/lib.rs (types referenced by
// src/config.rs and src/platform.rs).

package tauriutils

import (
	"errors"
	"strings"
)

// PackageInfo holds `tauri::App` package information.
type PackageInfo struct {
	Name        string
	Version     string
	Authors     string
	Description string
	CrateName   string
}

// Env holds environment variable information used by platform helpers.
type Env struct {
	AppImage string
	AppDir   string
	ArgsOS   []string
}

// Errors translated from tauri_utils::Error (variants used by platform.rs).
var (
	ErrArchitecture        = errors.New("Unable to determine target-architecture")
	ErrOs                  = errors.New("Unable to determine target-os")
	ErrEnvironment         = errors.New("Unable to determine target-environment")
	ErrUnsupportedPlatform = errors.New("Unsupported platform for reading resources")
)

// WindowEffect enumerates platform-specific window effects.
// Mirrors tauri_utils::WindowEffect with #[serde(rename_all = "camelCase")].
type WindowEffect string

const (
	// Deprecated: macOS 10.14-.
	WindowEffectAppearanceBased WindowEffect = "appearanceBased"
	// Deprecated: macOS 10.14-.
	WindowEffectLight WindowEffect = "light"
	// Deprecated: macOS 10.14-.
	WindowEffectDark WindowEffect = "dark"
	// Deprecated: macOS 10.14-.
	WindowEffectMediumLight WindowEffect = "mediumLight"
	// Deprecated: macOS 10.14-.
	WindowEffectUltraDark WindowEffect = "ultraDark"

	WindowEffectTitlebar              WindowEffect = "titlebar"
	WindowEffectSelection             WindowEffect = "selection"
	WindowEffectMenu                  WindowEffect = "menu"
	WindowEffectPopover               WindowEffect = "popover"
	WindowEffectSidebar               WindowEffect = "sidebar"
	WindowEffectHeaderView            WindowEffect = "headerView"
	WindowEffectSheet                 WindowEffect = "sheet"
	WindowEffectWindowBackground      WindowEffect = "windowBackground"
	WindowEffectHudWindow             WindowEffect = "hudWindow"
	WindowEffectFullScreenUI          WindowEffect = "fullScreenUI"
	WindowEffectTooltip               WindowEffect = "tooltip"
	WindowEffectContentBackground     WindowEffect = "contentBackground"
	WindowEffectUnderWindowBackground WindowEffect = "underWindowBackground"
	WindowEffectUnderPageBackground   WindowEffect = "underPageBackground"
	WindowEffectLiquidGlassRegular    WindowEffect = "liquidGlassRegular"
	WindowEffectLiquidGlassClear      WindowEffect = "liquidGlassClear"
	WindowEffectMica                  WindowEffect = "mica"
	WindowEffectMicaDark              WindowEffect = "micaDark"
	WindowEffectMicaLight             WindowEffect = "micaLight"
	WindowEffectTabbed                WindowEffect = "tabbed"
	WindowEffectTabbedDark            WindowEffect = "tabbedDark"
	WindowEffectTabbedLight           WindowEffect = "tabbedLight"
	WindowEffectBlur                  WindowEffect = "blur"
	WindowEffectAcrylic               WindowEffect = "acrylic"
)

var validWindowEffects = map[WindowEffect]bool{
	WindowEffectAppearanceBased:       true,
	WindowEffectLight:                 true,
	WindowEffectDark:                  true,
	WindowEffectMediumLight:           true,
	WindowEffectUltraDark:             true,
	WindowEffectTitlebar:              true,
	WindowEffectSelection:             true,
	WindowEffectMenu:                  true,
	WindowEffectPopover:               true,
	WindowEffectSidebar:               true,
	WindowEffectHeaderView:            true,
	WindowEffectSheet:                 true,
	WindowEffectWindowBackground:      true,
	WindowEffectHudWindow:             true,
	WindowEffectFullScreenUI:          true,
	WindowEffectTooltip:               true,
	WindowEffectContentBackground:     true,
	WindowEffectUnderWindowBackground: true,
	WindowEffectUnderPageBackground:   true,
	WindowEffectLiquidGlassRegular:    true,
	WindowEffectLiquidGlassClear:      true,
	WindowEffectMica:                  true,
	WindowEffectMicaDark:              true,
	WindowEffectMicaLight:             true,
	WindowEffectTabbed:                true,
	WindowEffectTabbedDark:            true,
	WindowEffectTabbedLight:           true,
	WindowEffectBlur:                  true,
	WindowEffectAcrylic:               true,
}

var windowEffectVariants = "`appearanceBased`, `light`, `dark`, `mediumLight`, `ultraDark`, `titlebar`, `selection`, `menu`, `popover`, `sidebar`, `headerView`, `sheet`, `windowBackground`, `hudWindow`, `fullScreenUI`, `tooltip`, `contentBackground`, `underWindowBackground`, `underPageBackground`, `liquidGlassRegular`, `liquidGlassClear`, `mica`, `micaDark`, `micaLight`, `tabbed`, `tabbedDark`, `tabbedLight`, `blur`, `acrylic`"

// WindowEffectState represents macOS NSVisualEffectView::State.
// Mirrors tauri_utils::WindowEffectState with #[serde(rename_all = "camelCase")].
type WindowEffectState string

const (
	WindowEffectStateFollowsWindowActiveState WindowEffectState = "followsWindowActiveState"
	WindowEffectStateActive                   WindowEffectState = "active"
	WindowEffectStateInactive                 WindowEffectState = "inactive"
)

var validWindowEffectStates = map[WindowEffectState]bool{
	WindowEffectStateFollowsWindowActiveState: true,
	WindowEffectStateActive:                   true,
	WindowEffectStateInactive:                 true,
}

const windowEffectStateVariants = "`followsWindowActiveState`, `active`, `inactive`"

// TitleBarStyle defines how the window title bar is displayed on macOS.
// Mirrors tauri_utils::TitleBarStyle.
type TitleBarStyle string

const (
	TitleBarStyleVisible     TitleBarStyle = "Visible"
	TitleBarStyleTransparent TitleBarStyle = "Transparent"
	TitleBarStyleOverlay     TitleBarStyle = "Overlay"
)

// DefaultTitleBarStyle returns TitleBarStyle::Visible.
func DefaultTitleBarStyle() TitleBarStyle { return TitleBarStyleVisible }

// ParseTitleBarStyle mirrors TitleBarStyle's custom Deserialize impl:
// lowercases input; "transparent" -> Transparent, "overlay" -> Overlay, anything else -> Visible.
func ParseTitleBarStyle(s string) TitleBarStyle {
	switch strings.ToLower(s) {
	case "transparent":
		return TitleBarStyleTransparent
	case "overlay":
		return TitleBarStyleOverlay
	default:
		return TitleBarStyleVisible
	}
}

// String implements fmt.Stringer matching Display for TitleBarStyle.
func (t TitleBarStyle) String() string {
	switch t {
	case TitleBarStyleTransparent:
		return "Transparent"
	case TitleBarStyleOverlay:
		return "Overlay"
	default:
		return "Visible"
	}
}

// Theme represents the system theme.
// Mirrors tauri_utils::Theme.
type Theme string

const (
	ThemeLight Theme = "light"
	ThemeDark  Theme = "dark"
)

// ParseTheme mirrors Theme's custom Deserialize impl:
// lowercases input; "dark" -> Dark, anything else -> Light.
func ParseTheme(s string) Theme {
	if strings.ToLower(s) == "dark" {
		return ThemeDark
	}
	return ThemeLight
}

// String implements fmt.Stringer matching Display for Theme.
func (t Theme) String() string {
	if t == ThemeDark {
		return "dark"
	}
	return "light"
}
