// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/dark_mode.rs.
//
// Left out: the SetPropW branch of refresh_titlebar_theme_color for builds before 17763.
// try_window_theme, the only caller, does nothing on those. It would also leave Windows
// with the address of a local variable.
//
// Departure from upstream: tryWindowTheme stops when a handler has closed the window,
// see lifetime.

package windows

import "github.com/choism4/gouri/internal/port/tao"

// darkModeSupported is DARK_MODE_SUPPORTED. We won't try to do anything for windows
// versions < 17763 (Windows 10 October 2018 update). Upstream also compares the version
// with 10.0, which every build from 17763 on has.
func darkModeSupported() bool { return winBuildVersion() >= 17763 }

// Values of upstream's PreferredAppMode.
const (
	preferredAppModeDefault   int32 = 0
	preferredAppModeAllowDark int32 = 1
)

// AllowDarkModeForApp is allow_dark_mode_for_app.
func AllowDarkModeForApp(isDarkMode bool) {
	if !darkModeSupported() {
		return
	}
	if winBuildVersion() < 18362 {
		sys.UxthemeAllowDarkModeForApp(isDarkMode)
	} else {
		mode := preferredAppModeDefault
		if isDarkMode {
			mode = preferredAppModeAllowDark
		}
		sys.UxthemeSetPreferredAppMode(mode)
	}
	sys.UxthemeRefreshImmersiveColorPolicyState()
}

// TryWindowTheme is try_window_theme. It attempts to set a theme on a window, if
// necessary, and returns the theme that was picked.
func TryWindowTheme(hwnd HWND, preferredTheme *tao.Theme, redrawTitleBar bool) tao.Theme {
	return tryWindowTheme(hwnd, preferredTheme, redrawTitleBar, func() bool { return true })
}

func tryWindowTheme(hwnd HWND, preferredTheme *tao.Theme, redrawTitleBar bool, open func() bool) tao.Theme {
	if !darkModeSupported() {
		return tao.ThemeLight
	}

	var isDarkMode bool
	if preferredTheme != nil {
		isDarkMode = *preferredTheme == tao.ThemeDark
	} else {
		isDarkMode = shouldUseDarkMode()
	}

	theme := tao.ThemeLight
	if isDarkMode {
		theme = tao.ThemeDark
	}

	refreshTitlebarThemeColor(hwnd, isDarkMode, redrawTitleBar, open)

	return theme
}

// AllowDarkModeForWindow is allow_dark_mode_for_window.
func AllowDarkModeForWindow(hwnd HWND, isDarkMode bool) {
	if darkModeSupported() {
		sys.UxthemeAllowDarkModeForWindow(hwnd, isDarkMode)
	}
}

func refreshTitlebarThemeColor(hwnd HWND, isDarkMode, redrawTitleBar bool, open func() bool) {
	// https://github.com/MicrosoftDocs/sdk-api/pull/966/files
	var dwmwaUseImmersiveDarkMode uint32 = 19
	if winBuildVersion() > 18985 {
		dwmwaUseImmersiveDarkMode = 20
	}
	sys.DwmSetWindowAttributeBool(hwnd, dwmwaUseImmersiveDarkMode, isDarkMode)
	if !redrawTitleBar || !open() {
		return
	}
	// Draw the title bar in the other state, then in the one it has.
	active := boolArg(sys.GetActiveWindow() == hwnd)
	sys.DefWindowProc(hwnd, WM_NCACTIVATE, 1-active, 0)
	if !open() {
		return
	}
	sys.DefWindowProc(hwnd, WM_NCACTIVATE, active, 0)
}

func shouldUseDarkMode() bool { return shouldAppsUseDarkMode() && !isHighContrast() }

func shouldAppsUseDarkMode() bool {
	if appsUseLightTheme, ok := readAppsUseLightTheme(); ok {
		return !appsUseLightTheme
	}
	// This undocumented method ShouldAppsUseDarkMode may return incorrect values on
	// Windows 11. See https://github.com/tauri-apps/tao/pull/1165
	return sys.UxthemeShouldAppsUseDarkMode()
}

func readAppsUseLightTheme() (light, ok bool) {
	data, ok := sys.RegGetCurrentUserDWORD(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "AppsUseLightTheme")
	return data != 0, ok
}

func isHighContrast() bool {
	const HCF_HIGHCONTRASTON = 1
	flags, ok := sys.GetHighContrastFlags()
	return ok && flags&HCF_HIGHCONTRASTON != 0
}
