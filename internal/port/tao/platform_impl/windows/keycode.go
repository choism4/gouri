// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/keycode.rs.

package windows

import "github.com/choism4/gouri/internal/port/tao"

// ScancodeBackend implements tao.KeyCodeScancodeBackend for Windows.
type ScancodeBackend struct{}

// KeyCodeToScancode implements tao.KeyCodeScancodeBackend.
func (ScancodeBackend) KeyCodeToScancode(code tao.KeyCode) (uint32, bool) {
	return KeyCodeToScancode(code)
}

// KeyCodeFromScancode implements tao.KeyCodeScancodeBackend.
func (ScancodeBackend) KeyCodeFromScancode(scancode uint32) tao.KeyCode {
	return KeyCodeFromScancode(scancode)
}

// primaryLangID is util::PRIMARYLANGID(hkl).
func primaryLangID(hkl HKL) uint32 {
	return uint32(hkl) & 0x3FF
}

// KeyCodeToScancode translates keycode_to_scancode.
func KeyCodeToScancode(code tao.KeyCode) (uint32, bool) {
	hkl := kbdSys.GetKeyboardLayout(0)
	isKorean := primaryLangID(hkl) == LANG_KOREAN

	switch code.Kind() {
	case tao.KeyCodeKindBackquote:
		return 0x0029, true
	case tao.KeyCodeKindBackslash:
		return 0x002B, true
	case tao.KeyCodeKindBackspace:
		return 0x000E, true
	case tao.KeyCodeKindBracketLeft:
		return 0x001A, true
	case tao.KeyCodeKindBracketRight:
		return 0x001B, true
	case tao.KeyCodeKindComma:
		return 0x0033, true
	case tao.KeyCodeKindDigit0:
		return 0x000B, true
	case tao.KeyCodeKindDigit1:
		return 0x0002, true
	case tao.KeyCodeKindDigit2:
		return 0x0003, true
	case tao.KeyCodeKindDigit3:
		return 0x0004, true
	case tao.KeyCodeKindDigit4:
		return 0x0005, true
	case tao.KeyCodeKindDigit5:
		return 0x0006, true
	case tao.KeyCodeKindDigit6:
		return 0x0007, true
	case tao.KeyCodeKindDigit7:
		return 0x0008, true
	case tao.KeyCodeKindDigit8:
		return 0x0009, true
	case tao.KeyCodeKindDigit9:
		return 0x000A, true
	case tao.KeyCodeKindEqual:
		return 0x000D, true
	case tao.KeyCodeKindIntlBackslash:
		return 0x0056, true
	case tao.KeyCodeKindIntlRo:
		return 0x0073, true
	case tao.KeyCodeKindIntlYen:
		return 0x007D, true
	case tao.KeyCodeKindKeyA:
		return 0x001E, true
	case tao.KeyCodeKindKeyB:
		return 0x0030, true
	case tao.KeyCodeKindKeyC:
		return 0x002E, true
	case tao.KeyCodeKindKeyD:
		return 0x0020, true
	case tao.KeyCodeKindKeyE:
		return 0x0012, true
	case tao.KeyCodeKindKeyF:
		return 0x0021, true
	case tao.KeyCodeKindKeyG:
		return 0x0022, true
	case tao.KeyCodeKindKeyH:
		return 0x0023, true
	case tao.KeyCodeKindKeyI:
		return 0x0017, true
	case tao.KeyCodeKindKeyJ:
		return 0x0024, true
	case tao.KeyCodeKindKeyK:
		return 0x0025, true
	case tao.KeyCodeKindKeyL:
		return 0x0026, true
	case tao.KeyCodeKindKeyM:
		return 0x0032, true
	case tao.KeyCodeKindKeyN:
		return 0x0031, true
	case tao.KeyCodeKindKeyO:
		return 0x0018, true
	case tao.KeyCodeKindKeyP:
		return 0x0019, true
	case tao.KeyCodeKindKeyQ:
		return 0x0010, true
	case tao.KeyCodeKindKeyR:
		return 0x0013, true
	case tao.KeyCodeKindKeyS:
		return 0x001F, true
	case tao.KeyCodeKindKeyT:
		return 0x0014, true
	case tao.KeyCodeKindKeyU:
		return 0x0016, true
	case tao.KeyCodeKindKeyV:
		return 0x002F, true
	case tao.KeyCodeKindKeyW:
		return 0x0011, true
	case tao.KeyCodeKindKeyX:
		return 0x002D, true
	case tao.KeyCodeKindKeyY:
		return 0x0015, true
	case tao.KeyCodeKindKeyZ:
		return 0x002C, true
	case tao.KeyCodeKindMinus:
		return 0x000C, true
	case tao.KeyCodeKindPeriod:
		return 0x0034, true
	case tao.KeyCodeKindQuote:
		return 0x0028, true
	case tao.KeyCodeKindSemicolon:
		return 0x0027, true
	case tao.KeyCodeKindSlash:
		return 0x0035, true
	case tao.KeyCodeKindAltLeft:
		return 0x0038, true
	case tao.KeyCodeKindAltRight:
		return 0xE038, true
	case tao.KeyCodeKindCapsLock:
		return 0x003A, true
	case tao.KeyCodeKindContextMenu:
		return 0xE05D, true
	case tao.KeyCodeKindControlLeft:
		return 0x001D, true
	case tao.KeyCodeKindControlRight:
		return 0xE01D, true
	case tao.KeyCodeKindEnter:
		return 0x001C, true
	case tao.KeyCodeKindSuperLeft:
		return 0xE05B, true
	case tao.KeyCodeKindSuperRight:
		return 0xE05C, true
	case tao.KeyCodeKindShiftLeft:
		return 0x002A, true
	case tao.KeyCodeKindShiftRight:
		return 0x0036, true
	case tao.KeyCodeKindSpace:
		return 0x0039, true
	case tao.KeyCodeKindTab:
		return 0x000F, true
	case tao.KeyCodeKindConvert:
		return 0x0079, true
	case tao.KeyCodeKindLang1:
		if isKorean {
			return 0xE0F2, true
		}
		return 0x0072, true
	case tao.KeyCodeKindLang2:
		if isKorean {
			return 0xE0F1, true
		}
		return 0x0071, true
	case tao.KeyCodeKindKanaMode:
		return 0x0070, true
	case tao.KeyCodeKindNonConvert:
		return 0x007B, true
	case tao.KeyCodeKindDelete:
		return 0xE053, true
	case tao.KeyCodeKindEnd:
		return 0xE04F, true
	case tao.KeyCodeKindHome:
		return 0xE047, true
	case tao.KeyCodeKindInsert:
		return 0xE052, true
	case tao.KeyCodeKindPageDown:
		return 0xE051, true
	case tao.KeyCodeKindPageUp:
		return 0xE049, true
	case tao.KeyCodeKindArrowDown:
		return 0xE050, true
	case tao.KeyCodeKindArrowLeft:
		return 0xE04B, true
	case tao.KeyCodeKindArrowRight:
		return 0xE04D, true
	case tao.KeyCodeKindArrowUp:
		return 0xE048, true
	case tao.KeyCodeKindNumLock:
		return 0xE045, true
	case tao.KeyCodeKindNumpad0:
		return 0x0052, true
	case tao.KeyCodeKindNumpad1:
		return 0x004F, true
	case tao.KeyCodeKindNumpad2:
		return 0x0050, true
	case tao.KeyCodeKindNumpad3:
		return 0x0051, true
	case tao.KeyCodeKindNumpad4:
		return 0x004B, true
	case tao.KeyCodeKindNumpad5:
		return 0x004C, true
	case tao.KeyCodeKindNumpad6:
		return 0x004D, true
	case tao.KeyCodeKindNumpad7:
		return 0x0047, true
	case tao.KeyCodeKindNumpad8:
		return 0x0048, true
	case tao.KeyCodeKindNumpad9:
		return 0x0049, true
	case tao.KeyCodeKindNumpadAdd:
		return 0x004E, true
	case tao.KeyCodeKindNumpadComma:
		return 0x007E, true
	case tao.KeyCodeKindNumpadDecimal:
		return 0x0053, true
	case tao.KeyCodeKindNumpadDivide:
		return 0xE035, true
	case tao.KeyCodeKindNumpadEnter:
		return 0xE01C, true
	case tao.KeyCodeKindNumpadEqual:
		return 0x0059, true
	case tao.KeyCodeKindNumpadMultiply:
		return 0x0037, true
	case tao.KeyCodeKindNumpadSubtract:
		return 0x004A, true
	case tao.KeyCodeKindEscape:
		return 0x0001, true
	case tao.KeyCodeKindF1:
		return 0x003B, true
	case tao.KeyCodeKindF2:
		return 0x003C, true
	case tao.KeyCodeKindF3:
		return 0x003D, true
	case tao.KeyCodeKindF4:
		return 0x003E, true
	case tao.KeyCodeKindF5:
		return 0x003F, true
	case tao.KeyCodeKindF6:
		return 0x0040, true
	case tao.KeyCodeKindF7:
		return 0x0041, true
	case tao.KeyCodeKindF8:
		return 0x0042, true
	case tao.KeyCodeKindF9:
		return 0x0043, true
	case tao.KeyCodeKindF10:
		return 0x0044, true
	case tao.KeyCodeKindF11:
		return 0x0057, true
	case tao.KeyCodeKindF12:
		return 0x0058, true
	case tao.KeyCodeKindF13:
		return 0x0064, true
	case tao.KeyCodeKindF14:
		return 0x0065, true
	case tao.KeyCodeKindF15:
		return 0x0066, true
	case tao.KeyCodeKindF16:
		return 0x0067, true
	case tao.KeyCodeKindF17:
		return 0x0068, true
	case tao.KeyCodeKindF18:
		return 0x0069, true
	case tao.KeyCodeKindF19:
		return 0x006A, true
	case tao.KeyCodeKindF20:
		return 0x006B, true
	case tao.KeyCodeKindF21:
		return 0x006C, true
	case tao.KeyCodeKindF22:
		return 0x006D, true
	case tao.KeyCodeKindF23:
		return 0x006E, true
	case tao.KeyCodeKindF24:
		return 0x0076, true
	case tao.KeyCodeKindPrintScreen:
		return 0xE037, true
	case tao.KeyCodeKindScrollLock:
		return 0x0046, true
	case tao.KeyCodeKindPause:
		return 0x0045, true
	case tao.KeyCodeKindBrowserBack:
		return 0xE06A, true
	case tao.KeyCodeKindBrowserFavorites:
		return 0xE066, true
	case tao.KeyCodeKindBrowserForward:
		return 0xE069, true
	case tao.KeyCodeKindBrowserHome:
		return 0xE032, true
	case tao.KeyCodeKindBrowserRefresh:
		return 0xE067, true
	case tao.KeyCodeKindBrowserSearch:
		return 0xE065, true
	case tao.KeyCodeKindBrowserStop:
		return 0xE068, true
	case tao.KeyCodeKindLaunchApp1:
		return 0xE06B, true
	case tao.KeyCodeKindLaunchApp2:
		return 0xE021, true
	case tao.KeyCodeKindLaunchMail:
		return 0xE06C, true
	case tao.KeyCodeKindMediaPlayPause:
		return 0xE022, true
	case tao.KeyCodeKindMediaSelect:
		return 0xE06D, true
	case tao.KeyCodeKindMediaStop:
		return 0xE024, true
	case tao.KeyCodeKindMediaTrackNext:
		return 0xE019, true
	case tao.KeyCodeKindMediaTrackPrevious:
		return 0xE010, true
	case tao.KeyCodeKindPower:
		return 0xE05E, true
	case tao.KeyCodeKindAudioVolumeDown:
		return 0xE02E, true
	case tao.KeyCodeKindAudioVolumeMute:
		return 0xE020, true
	case tao.KeyCodeKindAudioVolumeUp:
		return 0xE030, true
	case tao.KeyCodeKindUnidentified:
		if win, ok := code.Native().(tao.NativeKeyCodeWindows); ok {
			return uint32(win.Code), true
		}
		return 0, false
	default:
		return 0, false
	}
}

// KeyCodeFromScancode translates keycode_from_scancode.
func KeyCodeFromScancode(scancode uint32) tao.KeyCode {
	switch scancode {
	case 0x0029:
		return tao.NewKeyCode(tao.KeyCodeKindBackquote)
	case 0x002B:
		return tao.NewKeyCode(tao.KeyCodeKindBackslash)
	case 0x000E:
		return tao.NewKeyCode(tao.KeyCodeKindBackspace)
	case 0x001A:
		return tao.NewKeyCode(tao.KeyCodeKindBracketLeft)
	case 0x001B:
		return tao.NewKeyCode(tao.KeyCodeKindBracketRight)
	case 0x0033:
		return tao.NewKeyCode(tao.KeyCodeKindComma)
	case 0x000B:
		return tao.NewKeyCode(tao.KeyCodeKindDigit0)
	case 0x0002:
		return tao.NewKeyCode(tao.KeyCodeKindDigit1)
	case 0x0003:
		return tao.NewKeyCode(tao.KeyCodeKindDigit2)
	case 0x0004:
		return tao.NewKeyCode(tao.KeyCodeKindDigit3)
	case 0x0005:
		return tao.NewKeyCode(tao.KeyCodeKindDigit4)
	case 0x0006:
		return tao.NewKeyCode(tao.KeyCodeKindDigit5)
	case 0x0007:
		return tao.NewKeyCode(tao.KeyCodeKindDigit6)
	case 0x0008:
		return tao.NewKeyCode(tao.KeyCodeKindDigit7)
	case 0x0009:
		return tao.NewKeyCode(tao.KeyCodeKindDigit8)
	case 0x000A:
		return tao.NewKeyCode(tao.KeyCodeKindDigit9)
	case 0x000D:
		return tao.NewKeyCode(tao.KeyCodeKindEqual)
	case 0x0056:
		return tao.NewKeyCode(tao.KeyCodeKindIntlBackslash)
	case 0x0073:
		return tao.NewKeyCode(tao.KeyCodeKindIntlRo)
	case 0x007D:
		return tao.NewKeyCode(tao.KeyCodeKindIntlYen)
	case 0x001E:
		return tao.NewKeyCode(tao.KeyCodeKindKeyA)
	case 0x0030:
		return tao.NewKeyCode(tao.KeyCodeKindKeyB)
	case 0x002E:
		return tao.NewKeyCode(tao.KeyCodeKindKeyC)
	case 0x0020:
		return tao.NewKeyCode(tao.KeyCodeKindKeyD)
	case 0x0012:
		return tao.NewKeyCode(tao.KeyCodeKindKeyE)
	case 0x0021:
		return tao.NewKeyCode(tao.KeyCodeKindKeyF)
	case 0x0022:
		return tao.NewKeyCode(tao.KeyCodeKindKeyG)
	case 0x0023:
		return tao.NewKeyCode(tao.KeyCodeKindKeyH)
	case 0x0017:
		return tao.NewKeyCode(tao.KeyCodeKindKeyI)
	case 0x0024:
		return tao.NewKeyCode(tao.KeyCodeKindKeyJ)
	case 0x0025:
		return tao.NewKeyCode(tao.KeyCodeKindKeyK)
	case 0x0026:
		return tao.NewKeyCode(tao.KeyCodeKindKeyL)
	case 0x0032:
		return tao.NewKeyCode(tao.KeyCodeKindKeyM)
	case 0x0031:
		return tao.NewKeyCode(tao.KeyCodeKindKeyN)
	case 0x0018:
		return tao.NewKeyCode(tao.KeyCodeKindKeyO)
	case 0x0019:
		return tao.NewKeyCode(tao.KeyCodeKindKeyP)
	case 0x0010:
		return tao.NewKeyCode(tao.KeyCodeKindKeyQ)
	case 0x0013:
		return tao.NewKeyCode(tao.KeyCodeKindKeyR)
	case 0x001F:
		return tao.NewKeyCode(tao.KeyCodeKindKeyS)
	case 0x0014:
		return tao.NewKeyCode(tao.KeyCodeKindKeyT)
	case 0x0016:
		return tao.NewKeyCode(tao.KeyCodeKindKeyU)
	case 0x002F:
		return tao.NewKeyCode(tao.KeyCodeKindKeyV)
	case 0x0011:
		return tao.NewKeyCode(tao.KeyCodeKindKeyW)
	case 0x002D:
		return tao.NewKeyCode(tao.KeyCodeKindKeyX)
	case 0x0015:
		return tao.NewKeyCode(tao.KeyCodeKindKeyY)
	case 0x002C:
		return tao.NewKeyCode(tao.KeyCodeKindKeyZ)
	case 0x000C:
		return tao.NewKeyCode(tao.KeyCodeKindMinus)
	case 0x0034:
		return tao.NewKeyCode(tao.KeyCodeKindPeriod)
	case 0x0028:
		return tao.NewKeyCode(tao.KeyCodeKindQuote)
	case 0x0027:
		return tao.NewKeyCode(tao.KeyCodeKindSemicolon)
	case 0x0035:
		return tao.NewKeyCode(tao.KeyCodeKindSlash)
	case 0x0038:
		return tao.NewKeyCode(tao.KeyCodeKindAltLeft)
	case 0xE038:
		return tao.NewKeyCode(tao.KeyCodeKindAltRight)
	case 0x003A:
		return tao.NewKeyCode(tao.KeyCodeKindCapsLock)
	case 0xE05D:
		return tao.NewKeyCode(tao.KeyCodeKindContextMenu)
	case 0x001D:
		return tao.NewKeyCode(tao.KeyCodeKindControlLeft)
	case 0xE01D:
		return tao.NewKeyCode(tao.KeyCodeKindControlRight)
	case 0x001C:
		return tao.NewKeyCode(tao.KeyCodeKindEnter)
	case 0xE05B:
		return tao.NewKeyCode(tao.KeyCodeKindSuperLeft)
	case 0xE05C:
		return tao.NewKeyCode(tao.KeyCodeKindSuperRight)
	case 0x002A:
		return tao.NewKeyCode(tao.KeyCodeKindShiftLeft)
	case 0x0036:
		return tao.NewKeyCode(tao.KeyCodeKindShiftRight)
	case 0x0039:
		return tao.NewKeyCode(tao.KeyCodeKindSpace)
	case 0x000F:
		return tao.NewKeyCode(tao.KeyCodeKindTab)
	case 0x0079:
		return tao.NewKeyCode(tao.KeyCodeKindConvert)
	case 0x0072:
		return tao.NewKeyCode(tao.KeyCodeKindLang1) // non-Korean
	case 0xE0F2:
		return tao.NewKeyCode(tao.KeyCodeKindLang1) // Korean
	case 0x0071:
		return tao.NewKeyCode(tao.KeyCodeKindLang2) // non-Korean
	case 0xE0F1:
		return tao.NewKeyCode(tao.KeyCodeKindLang2) // Korean
	case 0x0070:
		return tao.NewKeyCode(tao.KeyCodeKindKanaMode)
	case 0x007B:
		return tao.NewKeyCode(tao.KeyCodeKindNonConvert)
	case 0xE053:
		return tao.NewKeyCode(tao.KeyCodeKindDelete)
	case 0xE04F:
		return tao.NewKeyCode(tao.KeyCodeKindEnd)
	case 0xE047:
		return tao.NewKeyCode(tao.KeyCodeKindHome)
	case 0xE052:
		return tao.NewKeyCode(tao.KeyCodeKindInsert)
	case 0xE051:
		return tao.NewKeyCode(tao.KeyCodeKindPageDown)
	case 0xE049:
		return tao.NewKeyCode(tao.KeyCodeKindPageUp)
	case 0xE050:
		return tao.NewKeyCode(tao.KeyCodeKindArrowDown)
	case 0xE04B:
		return tao.NewKeyCode(tao.KeyCodeKindArrowLeft)
	case 0xE04D:
		return tao.NewKeyCode(tao.KeyCodeKindArrowRight)
	case 0xE048:
		return tao.NewKeyCode(tao.KeyCodeKindArrowUp)
	case 0xE045:
		return tao.NewKeyCode(tao.KeyCodeKindNumLock)
	case 0x0052:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad0)
	case 0x004F:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad1)
	case 0x0050:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad2)
	case 0x0051:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad3)
	case 0x004B:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad4)
	case 0x004C:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad5)
	case 0x004D:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad6)
	case 0x0047:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad7)
	case 0x0048:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad8)
	case 0x0049:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad9)
	case 0x004E:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadAdd)
	case 0x007E:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadComma)
	case 0x0053:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadDecimal)
	case 0xE035:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadDivide)
	case 0xE01C:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadEnter)
	case 0x0059:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadEqual)
	case 0x0037:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadMultiply)
	case 0x004A:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadSubtract)
	case 0x0001:
		return tao.NewKeyCode(tao.KeyCodeKindEscape)
	case 0x003B:
		return tao.NewKeyCode(tao.KeyCodeKindF1)
	case 0x003C:
		return tao.NewKeyCode(tao.KeyCodeKindF2)
	case 0x003D:
		return tao.NewKeyCode(tao.KeyCodeKindF3)
	case 0x003E:
		return tao.NewKeyCode(tao.KeyCodeKindF4)
	case 0x003F:
		return tao.NewKeyCode(tao.KeyCodeKindF5)
	case 0x0040:
		return tao.NewKeyCode(tao.KeyCodeKindF6)
	case 0x0041:
		return tao.NewKeyCode(tao.KeyCodeKindF7)
	case 0x0042:
		return tao.NewKeyCode(tao.KeyCodeKindF8)
	case 0x0043:
		return tao.NewKeyCode(tao.KeyCodeKindF9)
	case 0x0044:
		return tao.NewKeyCode(tao.KeyCodeKindF10)
	case 0x0057:
		return tao.NewKeyCode(tao.KeyCodeKindF11)
	case 0x0058:
		return tao.NewKeyCode(tao.KeyCodeKindF12)
	case 0x0064:
		return tao.NewKeyCode(tao.KeyCodeKindF13)
	case 0x0065:
		return tao.NewKeyCode(tao.KeyCodeKindF14)
	case 0x0066:
		return tao.NewKeyCode(tao.KeyCodeKindF15)
	case 0x0067:
		return tao.NewKeyCode(tao.KeyCodeKindF16)
	case 0x0068:
		return tao.NewKeyCode(tao.KeyCodeKindF17)
	case 0x0069:
		return tao.NewKeyCode(tao.KeyCodeKindF18)
	case 0x006A:
		return tao.NewKeyCode(tao.KeyCodeKindF19)
	case 0x006B:
		return tao.NewKeyCode(tao.KeyCodeKindF20)
	case 0x006C:
		return tao.NewKeyCode(tao.KeyCodeKindF21)
	case 0x006D:
		return tao.NewKeyCode(tao.KeyCodeKindF22)
	case 0x006E:
		return tao.NewKeyCode(tao.KeyCodeKindF23)
	case 0x0076:
		return tao.NewKeyCode(tao.KeyCodeKindF24)
	case 0xE037:
		return tao.NewKeyCode(tao.KeyCodeKindPrintScreen)
	case 0x0054:
		return tao.NewKeyCode(tao.KeyCodeKindPrintScreen) // Alt + PrintScreen
	case 0x0046:
		return tao.NewKeyCode(tao.KeyCodeKindScrollLock)
	case 0x0045:
		return tao.NewKeyCode(tao.KeyCodeKindPause)
	case 0xE046:
		return tao.NewKeyCode(tao.KeyCodeKindPause) // Ctrl + Pause
	case 0xE06A:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserBack)
	case 0xE066:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserFavorites)
	case 0xE069:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserForward)
	case 0xE032:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserHome)
	case 0xE067:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserRefresh)
	case 0xE065:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserSearch)
	case 0xE068:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserStop)
	case 0xE06B:
		return tao.NewKeyCode(tao.KeyCodeKindLaunchApp1)
	case 0xE021:
		return tao.NewKeyCode(tao.KeyCodeKindLaunchApp2)
	case 0xE06C:
		return tao.NewKeyCode(tao.KeyCodeKindLaunchMail)
	case 0xE022:
		return tao.NewKeyCode(tao.KeyCodeKindMediaPlayPause)
	case 0xE06D:
		return tao.NewKeyCode(tao.KeyCodeKindMediaSelect)
	case 0xE024:
		return tao.NewKeyCode(tao.KeyCodeKindMediaStop)
	case 0xE019:
		return tao.NewKeyCode(tao.KeyCodeKindMediaTrackNext)
	case 0xE010:
		return tao.NewKeyCode(tao.KeyCodeKindMediaTrackPrevious)
	case 0xE05E:
		return tao.NewKeyCode(tao.KeyCodeKindPower)
	case 0xE02E:
		return tao.NewKeyCode(tao.KeyCodeKindAudioVolumeDown)
	case 0xE020:
		return tao.NewKeyCode(tao.KeyCodeKindAudioVolumeMute)
	case 0xE030:
		return tao.NewKeyCode(tao.KeyCodeKindAudioVolumeUp)
	default:
		return tao.NewKeyCodeUnidentified(tao.NativeKeyCodeWindows{Code: uint16(scancode)})
	}
}
