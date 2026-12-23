// Copyright 2019-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from window-vibrancy 0.8.1, src/windows.rs.
//
// Ownership contract:
//   - HWND is borrowed from the caller; never released.
//   - Module handle loaded by LoadLibraryA("user32.dll\0") matches upstream
//     (not freed).

package windowvibrancy

const (
	DwmBBEnable             uint32 = 1
	DwmWAUseImmersiveDark   uint32 = 20
	DwmWASystemBackdropType uint32 = 38
	DwmWAMicaEffect         uint32 = 1029
	DwmSBTNone              uint32 = 1
	DwmSBTMainWindow        uint32 = 2
	DwmSBTTransientWindow   uint32 = 3
	DwmSBTTabbedWindow      uint32 = 4
	WindowCompositionAttrib uint32 = 0x13

	AccentDisabled          uint32 = 0
	AccentEnableBlurBehind  uint32 = 3
	AccentEnableAcrylicBlur uint32 = 4

	MinBuildSWCA             uint32 = 17763
	MinBuildUndocumentedMica uint32 = 22000
	MinBuildBackdropType     uint32 = 22523
)

// WindowsVersion mirrors windows_version::OsVersion.
type WindowsVersion struct {
	Major, Minor, Build uint32
}

// AccentPolicy mirrors ACCENT_POLICY.
type AccentPolicy struct {
	AccentState   uint32
	AccentFlags   uint32
	GradientColor uint32
	AnimationID   uint32
}

// WindowsVibrancySys abstracts Win32 calls and OS version queries for testing.
type WindowsVibrancySys interface {
	OSVersion() WindowsVersion
	DwmEnableBlurBehindWindow(hwnd uintptr, enable bool)
	DwmSetWindowAttributeU32(hwnd uintptr, attr uint32, value uint32) uint32 // returns HRESULT (0 == S_OK)
	SetWindowCompositionAttribute(hwnd uintptr, attrib uint32, policy AccentPolicy)
}

func isWin7(sys WindowsVibrancySys) bool {
	v := sys.OSVersion()
	return v.Major == 6 && v.Minor == 1
}

func isAtLeastBuild(sys WindowsVibrancySys, build uint32) bool {
	return sys.OSVersion().Build >= build
}

func isSWCASupported(sys WindowsVibrancySys) bool {
	return isAtLeastBuild(sys, MinBuildSWCA)
}

func isUndocumentedMicaSupported(sys WindowsVibrancySys) bool {
	return isAtLeastBuild(sys, MinBuildUndocumentedMica)
}

func isBackdropTypeSupported(sys WindowsVibrancySys) bool {
	return isAtLeastBuild(sys, MinBuildBackdropType)
}

func dwmSetAttr(sys WindowsVibrancySys, hwnd uintptr, attr uint32, value uint32) error {
	hr := sys.DwmSetWindowAttributeU32(hwnd, attr, value)
	if hr == 0 {
		return nil
	}
	return &Error{
		Kind:   ErrWin32Error,
		API:    "DwmSetWindowAttribute",
		Result: hr,
	}
}

func buildAccentPolicy(accentState uint32, color *Color) AccentPolicy {
	var c Color
	if color != nil {
		c = *color
	}
	isAcrylic := accentState == AccentEnableAcrylicBlur
	if isAcrylic && c.A == 0 {
		// Upstream quirk: acrylic does not like 0 alpha.
		c.A = 1
	}
	flags := uint32(2)
	if isAcrylic {
		flags = 0
	}
	return AccentPolicy{
		AccentState:   accentState,
		AccentFlags:   flags,
		GradientColor: uint32(c.R) | (uint32(c.G) << 8) | (uint32(c.B) << 16) | (uint32(c.A) << 24),
		AnimationID:   0,
	}
}

// ApplyBlurWindows mirrors windows::apply_blur.
func ApplyBlurWindows(sys WindowsVibrancySys, hwnd uintptr, color *Color) error {
	if isWin7(sys) {
		sys.DwmEnableBlurBehindWindow(hwnd, true)
	} else if isSWCASupported(sys) {
		sys.SetWindowCompositionAttribute(hwnd, WindowCompositionAttrib, buildAccentPolicy(AccentEnableBlurBehind, color))
	} else {
		return &Error{
			Kind:    ErrUnsupportedPlatformVersion,
			Message: `"apply_blur()" is only available on Windows 7, Windows 10 v1809 or newer and Windows 11.`,
		}
	}
	return nil
}

// ClearBlurWindows mirrors windows::clear_blur.
func ClearBlurWindows(sys WindowsVibrancySys, hwnd uintptr) error {
	if isWin7(sys) {
		sys.DwmEnableBlurBehindWindow(hwnd, false)
	} else if isSWCASupported(sys) {
		sys.SetWindowCompositionAttribute(hwnd, WindowCompositionAttrib, buildAccentPolicy(AccentDisabled, nil))
	} else {
		return &Error{
			Kind:    ErrUnsupportedPlatformVersion,
			Message: `"clear_blur()" is only available on Windows 7, Windows 10 v1809 or newer and Windows 11.`,
		}
	}
	return nil
}

// ApplyAcrylicWindows mirrors windows::apply_acrylic.
func ApplyAcrylicWindows(sys WindowsVibrancySys, hwnd uintptr, color *Color) error {
	if isBackdropTypeSupported(sys) {
		return dwmSetAttr(sys, hwnd, DwmWASystemBackdropType, DwmSBTTransientWindow)
	} else if isSWCASupported(sys) {
		sys.SetWindowCompositionAttribute(hwnd, WindowCompositionAttrib, buildAccentPolicy(AccentEnableAcrylicBlur, color))
		return nil
	}
	return &Error{
		Kind:    ErrUnsupportedPlatformVersion,
		Message: `"apply_acrylic()" is only available on Windows 10 v1809 or newer and Windows 11.`,
	}
}

// ClearAcrylicWindows mirrors windows::clear_acrylic.
func ClearAcrylicWindows(sys WindowsVibrancySys, hwnd uintptr) error {
	if isBackdropTypeSupported(sys) {
		return dwmSetAttr(sys, hwnd, DwmWASystemBackdropType, DwmSBTNone)
	} else if isSWCASupported(sys) {
		sys.SetWindowCompositionAttribute(hwnd, WindowCompositionAttrib, buildAccentPolicy(AccentDisabled, nil))
		return nil
	}
	return &Error{
		Kind:    ErrUnsupportedPlatformVersion,
		Message: `"clear_acrylic()" is only available on Windows 10 v1809 or newer and Windows 11.`,
	}
}

// ApplyMicaWindows mirrors windows::apply_mica.
func ApplyMicaWindows(sys WindowsVibrancySys, hwnd uintptr, dark *bool) error {
	if dark != nil {
		var val uint32
		if *dark {
			val = 1
		}
		if err := dwmSetAttr(sys, hwnd, DwmWAUseImmersiveDark, val); err != nil {
			return err
		}
	}
	if isBackdropTypeSupported(sys) {
		return dwmSetAttr(sys, hwnd, DwmWASystemBackdropType, DwmSBTMainWindow)
	} else if isUndocumentedMicaSupported(sys) {
		return dwmSetAttr(sys, hwnd, DwmWAMicaEffect, 1)
	}
	return &Error{
		Kind:    ErrUnsupportedPlatformVersion,
		Message: `"apply_mica()" is only available on Windows 11.`,
	}
}

// ClearMicaWindows mirrors windows::clear_mica.
func ClearMicaWindows(sys WindowsVibrancySys, hwnd uintptr) error {
	if isBackdropTypeSupported(sys) {
		return dwmSetAttr(sys, hwnd, DwmWASystemBackdropType, DwmSBTNone)
	} else if isUndocumentedMicaSupported(sys) {
		return dwmSetAttr(sys, hwnd, DwmWAMicaEffect, 0)
	}
	return &Error{
		Kind:    ErrUnsupportedPlatformVersion,
		Message: `"clear_mica()" is only available on Windows 11.`,
	}
}

// ApplyTabbedWindows mirrors windows::apply_tabbed.
func ApplyTabbedWindows(sys WindowsVibrancySys, hwnd uintptr, dark *bool) error {
	if dark != nil {
		var val uint32
		if *dark {
			val = 1
		}
		if err := dwmSetAttr(sys, hwnd, DwmWAUseImmersiveDark, val); err != nil {
			return err
		}
	}
	if isBackdropTypeSupported(sys) {
		return dwmSetAttr(sys, hwnd, DwmWASystemBackdropType, DwmSBTTabbedWindow)
	}
	return &Error{
		Kind:    ErrUnsupportedPlatformVersion,
		Message: `"apply_tabbed()" is only available on Windows 11.`,
	}
}

// ClearTabbedWindows mirrors windows::clear_tabbed.
func ClearTabbedWindows(sys WindowsVibrancySys, hwnd uintptr) error {
	if isBackdropTypeSupported(sys) {
		return dwmSetAttr(sys, hwnd, DwmWASystemBackdropType, DwmSBTNone)
	}
	return &Error{
		Kind:    ErrUnsupportedPlatformVersion,
		Message: `"clear_tabbed()" is only available on Windows 11.`,
	}
}
