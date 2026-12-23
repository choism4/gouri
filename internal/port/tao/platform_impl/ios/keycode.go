// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/ios/keycode.rs.

package ios

import "github.com/choism4/gouri/internal/port/tao"

// ScancodeBackend implements tao.KeyCodeScancodeBackend for iOS.
type ScancodeBackend struct{}

// KeyCodeToScancode implements tao.KeyCodeScancodeBackend.
func (ScancodeBackend) KeyCodeToScancode(code tao.KeyCode) (uint32, bool) {
	return KeyCodeToScancode(code)
}

// KeyCodeFromScancode implements tao.KeyCodeScancodeBackend.
func (ScancodeBackend) KeyCodeFromScancode(scancode uint32) tao.KeyCode {
	return KeyCodeFromScancode(scancode)
}

// KeyCodeToScancode translates keycode_to_scancode.
func KeyCodeToScancode(code tao.KeyCode) (uint32, bool) {
	return 0, false
}

// KeyCodeFromScancode translates keycode_from_scancode.
func KeyCodeFromScancode(scancode uint32) tao.KeyCode {
	return tao.NewKeyCodeUnidentified(tao.NativeKeyCodeUnidentified{})
}
