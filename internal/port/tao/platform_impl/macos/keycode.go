// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/keycode.rs.

package macos

import "github.com/choism4/gouri/internal/port/tao"

// ScancodeBackend implements tao.KeyCodeScancodeBackend for macOS.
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
	switch code.Kind() {
	case tao.KeyCodeKindKeyA:
		return 0x00, true
	case tao.KeyCodeKindKeyS:
		return 0x01, true
	case tao.KeyCodeKindKeyD:
		return 0x02, true
	case tao.KeyCodeKindKeyF:
		return 0x03, true
	case tao.KeyCodeKindKeyH:
		return 0x04, true
	case tao.KeyCodeKindKeyG:
		return 0x05, true
	case tao.KeyCodeKindKeyZ:
		return 0x06, true
	case tao.KeyCodeKindKeyX:
		return 0x07, true
	case tao.KeyCodeKindKeyC:
		return 0x08, true
	case tao.KeyCodeKindKeyV:
		return 0x09, true
	case tao.KeyCodeKindKeyB:
		return 0x0b, true
	case tao.KeyCodeKindKeyQ:
		return 0x0c, true
	case tao.KeyCodeKindKeyW:
		return 0x0d, true
	case tao.KeyCodeKindKeyE:
		return 0x0e, true
	case tao.KeyCodeKindKeyR:
		return 0x0f, true
	case tao.KeyCodeKindKeyY:
		return 0x10, true
	case tao.KeyCodeKindKeyT:
		return 0x11, true
	case tao.KeyCodeKindDigit1:
		return 0x12, true
	case tao.KeyCodeKindDigit2:
		return 0x13, true
	case tao.KeyCodeKindDigit3:
		return 0x14, true
	case tao.KeyCodeKindDigit4:
		return 0x15, true
	case tao.KeyCodeKindDigit6:
		return 0x16, true
	case tao.KeyCodeKindDigit5:
		return 0x17, true
	case tao.KeyCodeKindEqual:
		return 0x18, true
	case tao.KeyCodeKindDigit9:
		return 0x19, true
	case tao.KeyCodeKindDigit7:
		return 0x1a, true
	case tao.KeyCodeKindMinus:
		return 0x1b, true
	case tao.KeyCodeKindDigit8:
		return 0x1c, true
	case tao.KeyCodeKindDigit0:
		return 0x1d, true
	case tao.KeyCodeKindBracketRight:
		return 0x1e, true
	case tao.KeyCodeKindKeyO:
		return 0x1f, true
	case tao.KeyCodeKindKeyU:
		return 0x20, true
	case tao.KeyCodeKindBracketLeft:
		return 0x21, true
	case tao.KeyCodeKindKeyI:
		return 0x22, true
	case tao.KeyCodeKindKeyP:
		return 0x23, true
	case tao.KeyCodeKindEnter:
		return 0x24, true
	case tao.KeyCodeKindKeyL:
		return 0x25, true
	case tao.KeyCodeKindKeyJ:
		return 0x26, true
	case tao.KeyCodeKindQuote:
		return 0x27, true
	case tao.KeyCodeKindKeyK:
		return 0x28, true
	case tao.KeyCodeKindSemicolon:
		return 0x29, true
	case tao.KeyCodeKindBackslash:
		return 0x2a, true
	case tao.KeyCodeKindComma:
		return 0x2b, true
	case tao.KeyCodeKindSlash:
		return 0x2c, true
	case tao.KeyCodeKindKeyN:
		return 0x2d, true
	case tao.KeyCodeKindKeyM:
		return 0x2e, true
	case tao.KeyCodeKindPeriod:
		return 0x2f, true
	case tao.KeyCodeKindTab:
		return 0x30, true
	case tao.KeyCodeKindSpace:
		return 0x31, true
	case tao.KeyCodeKindBackquote:
		return 0x32, true
	case tao.KeyCodeKindBackspace:
		return 0x33, true
	case tao.KeyCodeKindEscape:
		return 0x35, true
	case tao.KeyCodeKindSuperRight:
		return 0x36, true
	case tao.KeyCodeKindSuperLeft:
		return 0x37, true
	case tao.KeyCodeKindShiftLeft:
		return 0x38, true
	case tao.KeyCodeKindAltLeft:
		return 0x3a, true
	case tao.KeyCodeKindControlLeft:
		return 0x3b, true
	case tao.KeyCodeKindShiftRight:
		return 0x3c, true
	case tao.KeyCodeKindAltRight:
		return 0x3d, true
	case tao.KeyCodeKindControlRight:
		return 0x3e, true
	case tao.KeyCodeKindF17:
		return 0x40, true
	case tao.KeyCodeKindNumpadDecimal:
		return 0x41, true
	case tao.KeyCodeKindNumpadMultiply:
		return 0x43, true
	case tao.KeyCodeKindNumpadAdd:
		return 0x45, true
	case tao.KeyCodeKindNumLock:
		return 0x47, true
	case tao.KeyCodeKindAudioVolumeUp:
		return 0x49, true
	case tao.KeyCodeKindAudioVolumeDown:
		return 0x4a, true
	case tao.KeyCodeKindNumpadDivide:
		return 0x4b, true
	case tao.KeyCodeKindNumpadEnter:
		return 0x4c, true
	case tao.KeyCodeKindNumpadSubtract:
		return 0x4e, true
	case tao.KeyCodeKindF18:
		return 0x4f, true
	case tao.KeyCodeKindF19:
		return 0x50, true
	case tao.KeyCodeKindNumpadEqual:
		return 0x51, true
	case tao.KeyCodeKindNumpad0:
		return 0x52, true
	case tao.KeyCodeKindNumpad1:
		return 0x53, true
	case tao.KeyCodeKindNumpad2:
		return 0x54, true
	case tao.KeyCodeKindNumpad3:
		return 0x55, true
	case tao.KeyCodeKindNumpad4:
		return 0x56, true
	case tao.KeyCodeKindNumpad5:
		return 0x57, true
	case tao.KeyCodeKindNumpad6:
		return 0x58, true
	case tao.KeyCodeKindNumpad7:
		return 0x59, true
	case tao.KeyCodeKindF20:
		return 0x5a, true
	case tao.KeyCodeKindNumpad8:
		return 0x5b, true
	case tao.KeyCodeKindNumpad9:
		return 0x5c, true
	case tao.KeyCodeKindIntlYen:
		return 0x5d, true
	case tao.KeyCodeKindF5:
		return 0x60, true
	case tao.KeyCodeKindF6:
		return 0x61, true
	case tao.KeyCodeKindF7:
		return 0x62, true
	case tao.KeyCodeKindF3:
		return 0x63, true
	case tao.KeyCodeKindF8:
		return 0x64, true
	case tao.KeyCodeKindF9:
		return 0x65, true
	case tao.KeyCodeKindF11:
		return 0x67, true
	case tao.KeyCodeKindF13:
		return 0x69, true
	case tao.KeyCodeKindF16:
		return 0x6a, true
	case tao.KeyCodeKindF14:
		return 0x6b, true
	case tao.KeyCodeKindF10:
		return 0x6d, true
	case tao.KeyCodeKindF12:
		return 0x6f, true
	case tao.KeyCodeKindF15:
		return 0x71, true
	case tao.KeyCodeKindInsert:
		return 0x72, true
	case tao.KeyCodeKindHome:
		return 0x73, true
	case tao.KeyCodeKindPageUp:
		return 0x74, true
	case tao.KeyCodeKindDelete:
		return 0x75, true
	case tao.KeyCodeKindF4:
		return 0x76, true
	case tao.KeyCodeKindEnd:
		return 0x77, true
	case tao.KeyCodeKindF2:
		return 0x78, true
	case tao.KeyCodeKindPageDown:
		return 0x79, true
	case tao.KeyCodeKindF1:
		return 0x7a, true
	case tao.KeyCodeKindArrowLeft:
		return 0x7b, true
	case tao.KeyCodeKindArrowRight:
		return 0x7c, true
	case tao.KeyCodeKindArrowDown:
		return 0x7d, true
	case tao.KeyCodeKindArrowUp:
		return 0x7e, true
	default:
		return 0, false
	}
}

// KeyCodeFromScancode translates keycode_from_scancode.
func KeyCodeFromScancode(scancode uint32) tao.KeyCode {
	switch scancode {
	case 0x00:
		return tao.NewKeyCode(tao.KeyCodeKindKeyA)
	case 0x01:
		return tao.NewKeyCode(tao.KeyCodeKindKeyS)
	case 0x02:
		return tao.NewKeyCode(tao.KeyCodeKindKeyD)
	case 0x03:
		return tao.NewKeyCode(tao.KeyCodeKindKeyF)
	case 0x04:
		return tao.NewKeyCode(tao.KeyCodeKindKeyH)
	case 0x05:
		return tao.NewKeyCode(tao.KeyCodeKindKeyG)
	case 0x06:
		return tao.NewKeyCode(tao.KeyCodeKindKeyZ)
	case 0x07:
		return tao.NewKeyCode(tao.KeyCodeKindKeyX)
	case 0x08:
		return tao.NewKeyCode(tao.KeyCodeKindKeyC)
	case 0x09:
		return tao.NewKeyCode(tao.KeyCodeKindKeyV)
	case 0x0b:
		return tao.NewKeyCode(tao.KeyCodeKindKeyB)
	case 0x0c:
		return tao.NewKeyCode(tao.KeyCodeKindKeyQ)
	case 0x0d:
		return tao.NewKeyCode(tao.KeyCodeKindKeyW)
	case 0x0e:
		return tao.NewKeyCode(tao.KeyCodeKindKeyE)
	case 0x0f:
		return tao.NewKeyCode(tao.KeyCodeKindKeyR)
	case 0x10:
		return tao.NewKeyCode(tao.KeyCodeKindKeyY)
	case 0x11:
		return tao.NewKeyCode(tao.KeyCodeKindKeyT)
	case 0x12:
		return tao.NewKeyCode(tao.KeyCodeKindDigit1)
	case 0x13:
		return tao.NewKeyCode(tao.KeyCodeKindDigit2)
	case 0x14:
		return tao.NewKeyCode(tao.KeyCodeKindDigit3)
	case 0x15:
		return tao.NewKeyCode(tao.KeyCodeKindDigit4)
	case 0x16:
		return tao.NewKeyCode(tao.KeyCodeKindDigit6)
	case 0x17:
		return tao.NewKeyCode(tao.KeyCodeKindDigit5)
	case 0x18:
		return tao.NewKeyCode(tao.KeyCodeKindEqual)
	case 0x19:
		return tao.NewKeyCode(tao.KeyCodeKindDigit9)
	case 0x1a:
		return tao.NewKeyCode(tao.KeyCodeKindDigit7)
	case 0x1b:
		return tao.NewKeyCode(tao.KeyCodeKindMinus)
	case 0x1c:
		return tao.NewKeyCode(tao.KeyCodeKindDigit8)
	case 0x1d:
		return tao.NewKeyCode(tao.KeyCodeKindDigit0)
	case 0x1e:
		return tao.NewKeyCode(tao.KeyCodeKindBracketRight)
	case 0x1f:
		return tao.NewKeyCode(tao.KeyCodeKindKeyO)
	case 0x20:
		return tao.NewKeyCode(tao.KeyCodeKindKeyU)
	case 0x21:
		return tao.NewKeyCode(tao.KeyCodeKindBracketLeft)
	case 0x22:
		return tao.NewKeyCode(tao.KeyCodeKindKeyI)
	case 0x23:
		return tao.NewKeyCode(tao.KeyCodeKindKeyP)
	case 0x24:
		return tao.NewKeyCode(tao.KeyCodeKindEnter)
	case 0x25:
		return tao.NewKeyCode(tao.KeyCodeKindKeyL)
	case 0x26:
		return tao.NewKeyCode(tao.KeyCodeKindKeyJ)
	case 0x27:
		return tao.NewKeyCode(tao.KeyCodeKindQuote)
	case 0x28:
		return tao.NewKeyCode(tao.KeyCodeKindKeyK)
	case 0x29:
		return tao.NewKeyCode(tao.KeyCodeKindSemicolon)
	case 0x2a:
		return tao.NewKeyCode(tao.KeyCodeKindBackslash)
	case 0x2b:
		return tao.NewKeyCode(tao.KeyCodeKindComma)
	case 0x2c:
		return tao.NewKeyCode(tao.KeyCodeKindSlash)
	case 0x2d:
		return tao.NewKeyCode(tao.KeyCodeKindKeyN)
	case 0x2e:
		return tao.NewKeyCode(tao.KeyCodeKindKeyM)
	case 0x2f:
		return tao.NewKeyCode(tao.KeyCodeKindPeriod)
	case 0x30:
		return tao.NewKeyCode(tao.KeyCodeKindTab)
	case 0x31:
		return tao.NewKeyCode(tao.KeyCodeKindSpace)
	case 0x32:
		return tao.NewKeyCode(tao.KeyCodeKindBackquote)
	case 0x33:
		return tao.NewKeyCode(tao.KeyCodeKindBackspace)
	case 0x35:
		return tao.NewKeyCode(tao.KeyCodeKindEscape)
	case 0x36:
		return tao.NewKeyCode(tao.KeyCodeKindSuperRight)
	case 0x37:
		return tao.NewKeyCode(tao.KeyCodeKindSuperLeft)
	case 0x38:
		return tao.NewKeyCode(tao.KeyCodeKindShiftLeft)
	case 0x39:
		return tao.NewKeyCode(tao.KeyCodeKindCapsLock)
	case 0x3a:
		return tao.NewKeyCode(tao.KeyCodeKindAltLeft)
	case 0x3b:
		return tao.NewKeyCode(tao.KeyCodeKindControlLeft)
	case 0x3c:
		return tao.NewKeyCode(tao.KeyCodeKindShiftRight)
	case 0x3d:
		return tao.NewKeyCode(tao.KeyCodeKindAltRight)
	case 0x3e:
		return tao.NewKeyCode(tao.KeyCodeKindControlRight)
	case 0x3f:
		return tao.NewKeyCode(tao.KeyCodeKindFn)
	case 0x40:
		return tao.NewKeyCode(tao.KeyCodeKindF17)
	case 0x41:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadDecimal)
	case 0x43:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadMultiply)
	case 0x45:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadAdd)
	case 0x47:
		return tao.NewKeyCode(tao.KeyCodeKindNumLock)
	// Upstream quirk (keycode.rs:191): kVK_VolumeUp (0x48) is commented out and 0x49 maps to AudioVolumeDown.
	case 0x49:
		return tao.NewKeyCode(tao.KeyCodeKindAudioVolumeDown)
	case 0x4b:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadDivide)
	case 0x4c:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadEnter)
	case 0x4e:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadSubtract)
	case 0x4f:
		return tao.NewKeyCode(tao.KeyCodeKindF18)
	case 0x50:
		return tao.NewKeyCode(tao.KeyCodeKindF19)
	case 0x51:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadEqual)
	case 0x52:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad0)
	case 0x53:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad1)
	case 0x54:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad2)
	case 0x55:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad3)
	case 0x56:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad4)
	case 0x57:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad5)
	case 0x58:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad6)
	case 0x59:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad7)
	case 0x5a:
		return tao.NewKeyCode(tao.KeyCodeKindF20)
	case 0x5b:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad8)
	case 0x5c:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad9)
	case 0x5d:
		return tao.NewKeyCode(tao.KeyCodeKindIntlYen)
	case 0x60:
		return tao.NewKeyCode(tao.KeyCodeKindF5)
	case 0x61:
		return tao.NewKeyCode(tao.KeyCodeKindF6)
	case 0x62:
		return tao.NewKeyCode(tao.KeyCodeKindF7)
	case 0x63:
		return tao.NewKeyCode(tao.KeyCodeKindF3)
	case 0x64:
		return tao.NewKeyCode(tao.KeyCodeKindF8)
	case 0x65:
		return tao.NewKeyCode(tao.KeyCodeKindF9)
	case 0x67:
		return tao.NewKeyCode(tao.KeyCodeKindF11)
	case 0x69:
		return tao.NewKeyCode(tao.KeyCodeKindF13)
	case 0x6a:
		return tao.NewKeyCode(tao.KeyCodeKindF16)
	case 0x6b:
		return tao.NewKeyCode(tao.KeyCodeKindF14)
	case 0x6d:
		return tao.NewKeyCode(tao.KeyCodeKindF10)
	case 0x6f:
		return tao.NewKeyCode(tao.KeyCodeKindF12)
	case 0x71:
		return tao.NewKeyCode(tao.KeyCodeKindF15)
	case 0x72:
		return tao.NewKeyCode(tao.KeyCodeKindInsert)
	case 0x73:
		return tao.NewKeyCode(tao.KeyCodeKindHome)
	case 0x74:
		return tao.NewKeyCode(tao.KeyCodeKindPageUp)
	case 0x75:
		return tao.NewKeyCode(tao.KeyCodeKindDelete)
	case 0x76:
		return tao.NewKeyCode(tao.KeyCodeKindF4)
	case 0x77:
		return tao.NewKeyCode(tao.KeyCodeKindEnd)
	case 0x78:
		return tao.NewKeyCode(tao.KeyCodeKindF2)
	case 0x79:
		return tao.NewKeyCode(tao.KeyCodeKindPageDown)
	case 0x7a:
		return tao.NewKeyCode(tao.KeyCodeKindF1)
	case 0x7b:
		return tao.NewKeyCode(tao.KeyCodeKindArrowLeft)
	case 0x7c:
		return tao.NewKeyCode(tao.KeyCodeKindArrowRight)
	case 0x7d:
		return tao.NewKeyCode(tao.KeyCodeKindArrowDown)
	case 0x7e:
		return tao.NewKeyCode(tao.KeyCodeKindArrowUp)
	// 0xA is the caret (^) on macOS's German QWERTZ layout, at the same physical
	// position as backquote (`) on Windows' US layout.
	case 0x0a:
		return tao.NewKeyCode(tao.KeyCodeKindBackquote)
	default:
		return tao.NewKeyCodeUnidentified(tao.NativeKeyCodeMacOS{Code: uint16(scancode)})
	}
}
