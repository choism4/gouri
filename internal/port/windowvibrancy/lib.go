// Copyright 2019-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from window-vibrancy 0.8.1, src/lib.rs.

package windowvibrancy

import "fmt"

// Color mirrors window_vibrancy::Color ((u8, u8, u8, u8)).
type Color struct {
	R, G, B, A uint8
}

// ErrorKind identifies the window_vibrancy::Error variant.
type ErrorKind uint8

const (
	ErrUnsupportedPlatform ErrorKind = iota + 1
	ErrUnsupportedPlatformVersion
	ErrNotMainThread
	ErrNoWindowHandle
	ErrWin32Error
)

// Error mirrors window_vibrancy::Error with exact Display messages.
type Error struct {
	Kind    ErrorKind
	Message string
	API     string
	Result  uint32 // HRESULT (formatted lowercase hex matching 0x{:x})
	Cause   error
}

func (e *Error) Unwrap() error { return e.Cause }

func (e *Error) Error() string {
	switch e.Kind {
	case ErrUnsupportedPlatform, ErrUnsupportedPlatformVersion, ErrNotMainThread:
		return e.Message
	case ErrNoWindowHandle:
		if e.Cause != nil {
			return e.Cause.Error()
		}
		return e.Message
	case ErrWin32Error:
		return fmt.Sprintf("Win32 API %s() returned the error result 0x%x.", e.API, e.Result)
	default:
		return e.Message
	}
}

// RawHandleKind identifies the raw_window_handle variant passed to top-level helpers.
type RawHandleKind uint8

const (
	HandleOther RawHandleKind = iota
	HandleWin32
	HandleAppKit
)

// RawWindowHandle is the minimal handle abstraction mirroring raw_window_handle::RawWindowHandle.
type RawWindowHandle struct {
	Kind   RawHandleKind
	HWND   uintptr
	NSView uintptr
}

func unsupportedPlatform(msg string) error {
	return &Error{Kind: ErrUnsupportedPlatform, Message: msg}
}

// ApplyBlur mirrors window_vibrancy::apply_blur.
func ApplyBlur(sys WindowsVibrancySys, h RawWindowHandle, color *Color) error {
	if h.Kind != HandleWin32 {
		return unsupportedPlatform(`"apply_blur()" is only supported on Windows.`)
	}
	return ApplyBlurWindows(sys, h.HWND, color)
}

// ClearBlur mirrors window_vibrancy::clear_blur.
func ClearBlur(sys WindowsVibrancySys, h RawWindowHandle) error {
	if h.Kind != HandleWin32 {
		return unsupportedPlatform(`"clear_blur()" is only supported on Windows.`)
	}
	return ClearBlurWindows(sys, h.HWND)
}

// ApplyAcrylic mirrors window_vibrancy::apply_acrylic.
func ApplyAcrylic(sys WindowsVibrancySys, h RawWindowHandle, color *Color) error {
	if h.Kind != HandleWin32 {
		return unsupportedPlatform(`"apply_acrylic()" is only supported on Windows.`)
	}
	return ApplyAcrylicWindows(sys, h.HWND, color)
}

// ClearAcrylic mirrors window_vibrancy::clear_acrylic.
func ClearAcrylic(sys WindowsVibrancySys, h RawWindowHandle) error {
	if h.Kind != HandleWin32 {
		return unsupportedPlatform(`"clear_acrylic()" is only supported on Windows.`)
	}
	return ClearAcrylicWindows(sys, h.HWND)
}

// ApplyMica mirrors window_vibrancy::apply_mica.
func ApplyMica(sys WindowsVibrancySys, h RawWindowHandle, dark *bool) error {
	if h.Kind != HandleWin32 {
		return unsupportedPlatform(`"apply_mica()" is only supported on Windows.`)
	}
	return ApplyMicaWindows(sys, h.HWND, dark)
}

// ClearMica mirrors window_vibrancy::clear_mica.
func ClearMica(sys WindowsVibrancySys, h RawWindowHandle) error {
	if h.Kind != HandleWin32 {
		return unsupportedPlatform(`"clear_mica()" is only supported on Windows.`)
	}
	return ClearMicaWindows(sys, h.HWND)
}

// ApplyTabbed mirrors window_vibrancy::apply_tabbed.
func ApplyTabbed(sys WindowsVibrancySys, h RawWindowHandle, dark *bool) error {
	if h.Kind != HandleWin32 {
		return unsupportedPlatform(`"apply_tabbed()" is only supported on Windows.`)
	}
	return ApplyTabbedWindows(sys, h.HWND, dark)
}

// ClearTabbed mirrors window_vibrancy::clear_tabbed.
func ClearTabbed(sys WindowsVibrancySys, h RawWindowHandle) error {
	if h.Kind != HandleWin32 {
		return unsupportedPlatform(`"clear_tabbed()" is only supported on Windows.`)
	}
	return ClearTabbedWindows(sys, h.HWND)
}

// ApplyVibrancy mirrors window_vibrancy::apply_vibrancy.
func ApplyVibrancy(sys MacOSVibrancySys, h RawWindowHandle, effect NSVisualEffectMaterial, state *NSVisualEffectState, radius *float64) error {
	if h.Kind != HandleAppKit {
		return unsupportedPlatform(`"apply_vibrancy()" is only supported on macOS.`)
	}
	return ApplyVibrancyMacOS(sys, h.NSView, effect, state, radius)
}

// ClearVibrancy mirrors window_vibrancy::clear_vibrancy.
func ClearVibrancy(sys MacOSVibrancySys, h RawWindowHandle) (bool, error) {
	if h.Kind != HandleAppKit {
		return false, unsupportedPlatform(`"clear_vibrancy()" is only supported on macOS.`)
	}
	return ClearVibrancyMacOS(sys, h.NSView)
}

// ApplyLiquidGlass mirrors window_vibrancy::apply_liquid_glass.
func ApplyLiquidGlass(sys MacOSLiquidGlassSys, h RawWindowHandle, opts LiquidGlassOptions) error {
	if h.Kind != HandleAppKit {
		return unsupportedPlatform(`"apply_liquid_glass()" is only supported on macOS.`)
	}
	return ApplyLiquidGlassMacOS(sys, h.NSView, opts)
}

// ClearLiquidGlass mirrors window_vibrancy::clear_liquid_glass.
func ClearLiquidGlass(sys MacOSLiquidGlassSys, h RawWindowHandle) (bool, error) {
	if h.Kind != HandleAppKit {
		return false, unsupportedPlatform(`"clear_liquid_glass()" is only supported on macOS.`)
	}
	return ClearLiquidGlassMacOS(sys, h.NSView)
}
