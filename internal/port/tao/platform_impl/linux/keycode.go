// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/keycode.rs.

package linux

import "github.com/choism4/gouri/internal/port/tao"

// ScancodeBackend implements tao.KeyCodeScancodeBackend for Linux (GTK/GDK).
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
	case tao.KeyCodeKindBackquote:
		return 0x0031, true
	case tao.KeyCodeKindBackslash:
		return 0x0033, true
	case tao.KeyCodeKindBackspace:
		return 0x0016, true
	case tao.KeyCodeKindBracketLeft:
		return 0x0022, true
	case tao.KeyCodeKindBracketRight:
		return 0x0023, true
	case tao.KeyCodeKindComma:
		return 0x003B, true
	case tao.KeyCodeKindDigit0:
		return 0x0013, true
	case tao.KeyCodeKindDigit1:
		return 0x000A, true
	case tao.KeyCodeKindDigit2:
		return 0x000B, true
	case tao.KeyCodeKindDigit3:
		return 0x000C, true
	case tao.KeyCodeKindDigit4:
		return 0x000D, true
	case tao.KeyCodeKindDigit5:
		return 0x000E, true
	case tao.KeyCodeKindDigit6:
		return 0x000F, true
	case tao.KeyCodeKindDigit7:
		return 0x0010, true
	case tao.KeyCodeKindDigit8:
		return 0x0011, true
	case tao.KeyCodeKindDigit9:
		return 0x0012, true
	case tao.KeyCodeKindEqual:
		return 0x0015, true
	case tao.KeyCodeKindIntlBackslash:
		return 0x005E, true
	case tao.KeyCodeKindIntlRo:
		return 0x0061, true
	case tao.KeyCodeKindIntlYen:
		return 0x0084, true
	case tao.KeyCodeKindKeyA:
		return 0x0026, true
	case tao.KeyCodeKindKeyB:
		return 0x0038, true
	case tao.KeyCodeKindKeyC:
		return 0x0036, true
	case tao.KeyCodeKindKeyD:
		return 0x0028, true
	case tao.KeyCodeKindKeyE:
		return 0x001A, true
	case tao.KeyCodeKindKeyF:
		return 0x0029, true
	case tao.KeyCodeKindKeyG:
		return 0x002A, true
	case tao.KeyCodeKindKeyH:
		return 0x002B, true
	case tao.KeyCodeKindKeyI:
		return 0x001F, true
	case tao.KeyCodeKindKeyJ:
		return 0x002C, true
	case tao.KeyCodeKindKeyK:
		return 0x002D, true
	case tao.KeyCodeKindKeyL:
		return 0x002E, true
	case tao.KeyCodeKindKeyM:
		return 0x003A, true
	case tao.KeyCodeKindKeyN:
		return 0x0039, true
	case tao.KeyCodeKindKeyO:
		return 0x0020, true
	case tao.KeyCodeKindKeyP:
		return 0x0021, true
	case tao.KeyCodeKindKeyQ:
		return 0x0018, true
	case tao.KeyCodeKindKeyR:
		return 0x001B, true
	case tao.KeyCodeKindKeyS:
		return 0x0027, true
	case tao.KeyCodeKindKeyT:
		return 0x001C, true
	case tao.KeyCodeKindKeyU:
		return 0x001E, true
	case tao.KeyCodeKindKeyV:
		return 0x0037, true
	case tao.KeyCodeKindKeyW:
		return 0x0019, true
	case tao.KeyCodeKindKeyX:
		return 0x0035, true
	case tao.KeyCodeKindKeyY:
		return 0x001D, true
	case tao.KeyCodeKindKeyZ:
		return 0x0034, true
	case tao.KeyCodeKindMinus:
		return 0x0014, true
	case tao.KeyCodeKindPeriod:
		return 0x003C, true
	case tao.KeyCodeKindQuote:
		return 0x0030, true
	case tao.KeyCodeKindSemicolon:
		return 0x002F, true
	case tao.KeyCodeKindSlash:
		return 0x003D, true
	case tao.KeyCodeKindAltLeft:
		return 0x0040, true
	case tao.KeyCodeKindAltRight:
		return 0x006C, true
	case tao.KeyCodeKindCapsLock:
		return 0x0042, true
	case tao.KeyCodeKindContextMenu:
		return 0x0087, true
	case tao.KeyCodeKindControlLeft:
		return 0x0025, true
	case tao.KeyCodeKindControlRight:
		return 0x0069, true
	case tao.KeyCodeKindEnter:
		return 0x0024, true
	case tao.KeyCodeKindSuperLeft:
		return 0x0085, true
	case tao.KeyCodeKindSuperRight:
		return 0x0086, true
	case tao.KeyCodeKindShiftLeft:
		return 0x0032, true
	case tao.KeyCodeKindShiftRight:
		return 0x003E, true
	case tao.KeyCodeKindSpace:
		return 0x0041, true
	case tao.KeyCodeKindTab:
		return 0x0017, true
	case tao.KeyCodeKindConvert:
		return 0x0064, true
	case tao.KeyCodeKindLang1:
		return 0x0082, true
	case tao.KeyCodeKindLang2:
		return 0x0083, true
	case tao.KeyCodeKindKanaMode:
		return 0x0065, true
	case tao.KeyCodeKindNonConvert:
		return 0x0066, true
	case tao.KeyCodeKindDelete:
		return 0x0077, true
	case tao.KeyCodeKindEnd:
		return 0x0073, true
	case tao.KeyCodeKindHome:
		return 0x006E, true
	case tao.KeyCodeKindInsert:
		return 0x0076, true
	case tao.KeyCodeKindPageDown:
		return 0x0075, true
	case tao.KeyCodeKindPageUp:
		return 0x0070, true
	case tao.KeyCodeKindArrowDown:
		return 0x0074, true
	case tao.KeyCodeKindArrowLeft:
		return 0x0071, true
	case tao.KeyCodeKindArrowRight:
		return 0x0072, true
	case tao.KeyCodeKindArrowUp:
		return 0x006F, true
	case tao.KeyCodeKindNumLock:
		return 0x004D, true
	case tao.KeyCodeKindNumpad0:
		return 0x005A, true
	case tao.KeyCodeKindNumpad1:
		return 0x0057, true
	case tao.KeyCodeKindNumpad2:
		return 0x0058, true
	case tao.KeyCodeKindNumpad3:
		return 0x0059, true
	case tao.KeyCodeKindNumpad4:
		return 0x0053, true
	case tao.KeyCodeKindNumpad5:
		return 0x0054, true
	case tao.KeyCodeKindNumpad6:
		return 0x0055, true
	case tao.KeyCodeKindNumpad7:
		return 0x004F, true
	case tao.KeyCodeKindNumpad8:
		return 0x0050, true
	case tao.KeyCodeKindNumpad9:
		return 0x0051, true
	case tao.KeyCodeKindNumpadAdd:
		return 0x0056, true
	case tao.KeyCodeKindNumpadComma:
		return 0x0081, true
	case tao.KeyCodeKindNumpadDecimal:
		return 0x005B, true
	case tao.KeyCodeKindNumpadDivide:
		return 0x006A, true
	case tao.KeyCodeKindNumpadEnter:
		return 0x0068, true
	case tao.KeyCodeKindNumpadEqual:
		return 0x007D, true
	case tao.KeyCodeKindNumpadMultiply:
		return 0x003F, true
	case tao.KeyCodeKindNumpadSubtract:
		return 0x0052, true
	case tao.KeyCodeKindEscape:
		return 0x0009, true
	case tao.KeyCodeKindF1:
		return 0x0043, true
	case tao.KeyCodeKindF2:
		return 0x0044, true
	case tao.KeyCodeKindF3:
		return 0x0045, true
	case tao.KeyCodeKindF4:
		return 0x0046, true
	case tao.KeyCodeKindF5:
		return 0x0047, true
	case tao.KeyCodeKindF6:
		return 0x0048, true
	case tao.KeyCodeKindF7:
		return 0x0049, true
	case tao.KeyCodeKindF8:
		return 0x004A, true
	case tao.KeyCodeKindF9:
		return 0x004B, true
	case tao.KeyCodeKindF10:
		return 0x004C, true
	case tao.KeyCodeKindF11:
		return 0x005F, true
	case tao.KeyCodeKindF12:
		return 0x0060, true
	case tao.KeyCodeKindF13:
		return 0x00BF, true
	case tao.KeyCodeKindF14:
		return 0x00C0, true
	case tao.KeyCodeKindF15:
		return 0x00C1, true
	case tao.KeyCodeKindF16:
		return 0x00C2, true
	case tao.KeyCodeKindF17:
		return 0x00C3, true
	case tao.KeyCodeKindF18:
		return 0x00C4, true
	case tao.KeyCodeKindF19:
		return 0x00C5, true
	case tao.KeyCodeKindF20:
		return 0x00C6, true
	case tao.KeyCodeKindF21:
		return 0x00C7, true
	case tao.KeyCodeKindF22:
		return 0x00C8, true
	case tao.KeyCodeKindF23:
		return 0x00C9, true
	case tao.KeyCodeKindF24:
		return 0x00CA, true
	case tao.KeyCodeKindPrintScreen:
		return 0x006B, true
	case tao.KeyCodeKindScrollLock:
		return 0x004E, true
	case tao.KeyCodeKindPause:
		return 0x007F, true
	case tao.KeyCodeKindBrowserBack:
		return 0x00A6, true
	case tao.KeyCodeKindBrowserFavorites:
		return 0x00A4, true
	case tao.KeyCodeKindBrowserForward:
		return 0x00A7, true
	case tao.KeyCodeKindBrowserHome:
		return 0x00B4, true
	case tao.KeyCodeKindBrowserRefresh:
		return 0x00B5, true
	case tao.KeyCodeKindBrowserSearch:
		return 0x00E1, true
	case tao.KeyCodeKindBrowserStop:
		return 0x0088, true
	case tao.KeyCodeKindLaunchApp1:
		return 0x0098, true
	case tao.KeyCodeKindLaunchApp2:
		return 0x0094, true
	case tao.KeyCodeKindLaunchMail:
		return 0x00A3, true
	case tao.KeyCodeKindMediaPlayPause:
		return 0x00AC, true
	case tao.KeyCodeKindMediaSelect:
		return 0x00B3, true
	case tao.KeyCodeKindMediaStop:
		return 0x00AE, true
	case tao.KeyCodeKindMediaTrackNext:
		return 0x00AB, true
	case tao.KeyCodeKindMediaTrackPrevious:
		return 0x00AD, true
	case tao.KeyCodeKindAudioVolumeDown:
		return 0x007A, true
	case tao.KeyCodeKindAudioVolumeMute:
		return 0x0079, true
	case tao.KeyCodeKindAudioVolumeUp:
		return 0x007B, true
	case tao.KeyCodeKindUnidentified:
		switch gtk := code.Native().(type) {
		case tao.NativeKeyCodeGtk:
			return uint32(gtk.Code), true
		case *tao.NativeKeyCodeGtk:
			if gtk != nil {
				return uint32(gtk.Code), true
			}
		}
		return 0, false
	default:
		return 0, false
	}
}

// KeyCodeFromScancode translates keycode_from_scancode.
func KeyCodeFromScancode(scancode uint32) tao.KeyCode {
	switch scancode {
	case 0x0009:
		return tao.NewKeyCode(tao.KeyCodeKindEscape)
	case 0x000A:
		return tao.NewKeyCode(tao.KeyCodeKindDigit1)
	case 0x000B:
		return tao.NewKeyCode(tao.KeyCodeKindDigit2)
	case 0x000C:
		return tao.NewKeyCode(tao.KeyCodeKindDigit3)
	case 0x000D:
		return tao.NewKeyCode(tao.KeyCodeKindDigit4)
	case 0x000E:
		return tao.NewKeyCode(tao.KeyCodeKindDigit5)
	case 0x000F:
		return tao.NewKeyCode(tao.KeyCodeKindDigit6)
	case 0x0010:
		return tao.NewKeyCode(tao.KeyCodeKindDigit7)
	case 0x0011:
		return tao.NewKeyCode(tao.KeyCodeKindDigit8)
	case 0x0012:
		return tao.NewKeyCode(tao.KeyCodeKindDigit9)
	case 0x0013:
		return tao.NewKeyCode(tao.KeyCodeKindDigit0)
	case 0x0014:
		return tao.NewKeyCode(tao.KeyCodeKindMinus)
	case 0x0015:
		return tao.NewKeyCode(tao.KeyCodeKindEqual)
	case 0x0016:
		return tao.NewKeyCode(tao.KeyCodeKindBackspace)
	case 0x0017:
		return tao.NewKeyCode(tao.KeyCodeKindTab)
	case 0x0018:
		return tao.NewKeyCode(tao.KeyCodeKindKeyQ)
	case 0x0019:
		return tao.NewKeyCode(tao.KeyCodeKindKeyW)
	case 0x001A:
		return tao.NewKeyCode(tao.KeyCodeKindKeyE)
	case 0x001B:
		return tao.NewKeyCode(tao.KeyCodeKindKeyR)
	case 0x001C:
		return tao.NewKeyCode(tao.KeyCodeKindKeyT)
	case 0x001D:
		return tao.NewKeyCode(tao.KeyCodeKindKeyY)
	case 0x001E:
		return tao.NewKeyCode(tao.KeyCodeKindKeyU)
	case 0x001F:
		return tao.NewKeyCode(tao.KeyCodeKindKeyI)
	case 0x0020:
		return tao.NewKeyCode(tao.KeyCodeKindKeyO)
	case 0x0021:
		return tao.NewKeyCode(tao.KeyCodeKindKeyP)
	case 0x0022:
		return tao.NewKeyCode(tao.KeyCodeKindBracketLeft)
	case 0x0023:
		return tao.NewKeyCode(tao.KeyCodeKindBracketRight)
	case 0x0024:
		return tao.NewKeyCode(tao.KeyCodeKindEnter)
	case 0x0025:
		return tao.NewKeyCode(tao.KeyCodeKindControlLeft)
	case 0x0026:
		return tao.NewKeyCode(tao.KeyCodeKindKeyA)
	case 0x0027:
		return tao.NewKeyCode(tao.KeyCodeKindKeyS)
	case 0x0028:
		return tao.NewKeyCode(tao.KeyCodeKindKeyD)
	case 0x0029:
		return tao.NewKeyCode(tao.KeyCodeKindKeyF)
	case 0x002A:
		return tao.NewKeyCode(tao.KeyCodeKindKeyG)
	case 0x002B:
		return tao.NewKeyCode(tao.KeyCodeKindKeyH)
	case 0x002C:
		return tao.NewKeyCode(tao.KeyCodeKindKeyJ)
	case 0x002D:
		return tao.NewKeyCode(tao.KeyCodeKindKeyK)
	case 0x002E:
		return tao.NewKeyCode(tao.KeyCodeKindKeyL)
	case 0x002F:
		return tao.NewKeyCode(tao.KeyCodeKindSemicolon)
	case 0x0030:
		return tao.NewKeyCode(tao.KeyCodeKindQuote)
	case 0x0031:
		return tao.NewKeyCode(tao.KeyCodeKindBackquote)
	case 0x0032:
		return tao.NewKeyCode(tao.KeyCodeKindShiftLeft)
	case 0x0033:
		return tao.NewKeyCode(tao.KeyCodeKindBackslash)
	case 0x0034:
		return tao.NewKeyCode(tao.KeyCodeKindKeyZ)
	case 0x0035:
		return tao.NewKeyCode(tao.KeyCodeKindKeyX)
	case 0x0036:
		return tao.NewKeyCode(tao.KeyCodeKindKeyC)
	case 0x0037:
		return tao.NewKeyCode(tao.KeyCodeKindKeyV)
	case 0x0038:
		return tao.NewKeyCode(tao.KeyCodeKindKeyB)
	case 0x0039:
		return tao.NewKeyCode(tao.KeyCodeKindKeyN)
	case 0x003A:
		return tao.NewKeyCode(tao.KeyCodeKindKeyM)
	case 0x003B:
		return tao.NewKeyCode(tao.KeyCodeKindComma)
	case 0x003C:
		return tao.NewKeyCode(tao.KeyCodeKindPeriod)
	case 0x003D:
		return tao.NewKeyCode(tao.KeyCodeKindSlash)
	case 0x003E:
		return tao.NewKeyCode(tao.KeyCodeKindShiftRight)
	case 0x003F:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadMultiply)
	case 0x0040:
		return tao.NewKeyCode(tao.KeyCodeKindAltLeft)
	case 0x0041:
		return tao.NewKeyCode(tao.KeyCodeKindSpace)
	case 0x0042:
		return tao.NewKeyCode(tao.KeyCodeKindCapsLock)
	case 0x0043:
		return tao.NewKeyCode(tao.KeyCodeKindF1)
	case 0x0044:
		return tao.NewKeyCode(tao.KeyCodeKindF2)
	case 0x0045:
		return tao.NewKeyCode(tao.KeyCodeKindF3)
	case 0x0046:
		return tao.NewKeyCode(tao.KeyCodeKindF4)
	case 0x0047:
		return tao.NewKeyCode(tao.KeyCodeKindF5)
	case 0x0048:
		return tao.NewKeyCode(tao.KeyCodeKindF6)
	case 0x0049:
		return tao.NewKeyCode(tao.KeyCodeKindF7)
	case 0x004A:
		return tao.NewKeyCode(tao.KeyCodeKindF8)
	case 0x004B:
		return tao.NewKeyCode(tao.KeyCodeKindF9)
	case 0x004C:
		return tao.NewKeyCode(tao.KeyCodeKindF10)
	case 0x004D:
		return tao.NewKeyCode(tao.KeyCodeKindNumLock)
	case 0x004E:
		return tao.NewKeyCode(tao.KeyCodeKindScrollLock)
	case 0x004F:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad7)
	case 0x0050:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad8)
	case 0x0051:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad9)
	case 0x0052:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadSubtract)
	case 0x0053:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad4)
	case 0x0054:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad5)
	case 0x0055:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad6)
	case 0x0056:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadAdd)
	case 0x0057:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad1)
	case 0x0058:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad2)
	case 0x0059:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad3)
	case 0x005A:
		return tao.NewKeyCode(tao.KeyCodeKindNumpad0)
	case 0x005B:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadDecimal)
	case 0x005E:
		return tao.NewKeyCode(tao.KeyCodeKindIntlBackslash)
	case 0x005F:
		return tao.NewKeyCode(tao.KeyCodeKindF11)
	case 0x0060:
		return tao.NewKeyCode(tao.KeyCodeKindF12)
	case 0x0061:
		return tao.NewKeyCode(tao.KeyCodeKindIntlRo)
	case 0x0064:
		return tao.NewKeyCode(tao.KeyCodeKindConvert)
	case 0x0065:
		return tao.NewKeyCode(tao.KeyCodeKindKanaMode)
	case 0x0066:
		return tao.NewKeyCode(tao.KeyCodeKindNonConvert)
	case 0x0068:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadEnter)
	case 0x0069:
		return tao.NewKeyCode(tao.KeyCodeKindControlRight)
	case 0x006A:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadDivide)
	case 0x006B:
		return tao.NewKeyCode(tao.KeyCodeKindPrintScreen)
	case 0x006C:
		return tao.NewKeyCode(tao.KeyCodeKindAltRight)
	case 0x006E:
		return tao.NewKeyCode(tao.KeyCodeKindHome)
	case 0x006F:
		return tao.NewKeyCode(tao.KeyCodeKindArrowUp)
	case 0x0070:
		return tao.NewKeyCode(tao.KeyCodeKindPageUp)
	case 0x0071:
		return tao.NewKeyCode(tao.KeyCodeKindArrowLeft)
	case 0x0072:
		return tao.NewKeyCode(tao.KeyCodeKindArrowRight)
	case 0x0073:
		return tao.NewKeyCode(tao.KeyCodeKindEnd)
	case 0x0074:
		return tao.NewKeyCode(tao.KeyCodeKindArrowDown)
	case 0x0075:
		return tao.NewKeyCode(tao.KeyCodeKindPageDown)
	case 0x0076:
		return tao.NewKeyCode(tao.KeyCodeKindInsert)
	case 0x0077:
		return tao.NewKeyCode(tao.KeyCodeKindDelete)
	case 0x0079:
		return tao.NewKeyCode(tao.KeyCodeKindAudioVolumeMute)
	case 0x007A:
		return tao.NewKeyCode(tao.KeyCodeKindAudioVolumeDown)
	case 0x007B:
		return tao.NewKeyCode(tao.KeyCodeKindAudioVolumeUp)
	case 0x007D:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadEqual)
	case 0x007F:
		return tao.NewKeyCode(tao.KeyCodeKindPause)
	case 0x0081:
		return tao.NewKeyCode(tao.KeyCodeKindNumpadComma)
	case 0x0082:
		return tao.NewKeyCode(tao.KeyCodeKindLang1)
	case 0x0083:
		return tao.NewKeyCode(tao.KeyCodeKindLang2)
	case 0x0084:
		return tao.NewKeyCode(tao.KeyCodeKindIntlYen)
	case 0x0085:
		return tao.NewKeyCode(tao.KeyCodeKindSuperLeft)
	case 0x0086:
		return tao.NewKeyCode(tao.KeyCodeKindSuperRight)
	case 0x0087:
		return tao.NewKeyCode(tao.KeyCodeKindContextMenu)
	case 0x0088:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserStop)
	case 0x0089:
		return tao.NewKeyCode(tao.KeyCodeKindAgain)
	case 0x008A:
		return tao.NewKeyCode(tao.KeyCodeKindProps)
	case 0x008B:
		return tao.NewKeyCode(tao.KeyCodeKindUndo)
	case 0x008C:
		return tao.NewKeyCode(tao.KeyCodeKindSelect)
	case 0x008D:
		return tao.NewKeyCode(tao.KeyCodeKindCopy)
	case 0x008E:
		return tao.NewKeyCode(tao.KeyCodeKindOpen)
	case 0x008F:
		return tao.NewKeyCode(tao.KeyCodeKindPaste)
	case 0x0090:
		return tao.NewKeyCode(tao.KeyCodeKindFind)
	case 0x0091:
		return tao.NewKeyCode(tao.KeyCodeKindCut)
	case 0x0092:
		return tao.NewKeyCode(tao.KeyCodeKindHelp)
	case 0x0094:
		return tao.NewKeyCode(tao.KeyCodeKindLaunchApp2)
	case 0x0097:
		return tao.NewKeyCode(tao.KeyCodeKindWakeUp)
	case 0x0098:
		return tao.NewKeyCode(tao.KeyCodeKindLaunchApp1)
	case 0x00A3:
		return tao.NewKeyCode(tao.KeyCodeKindLaunchMail)
	case 0x00A4:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserFavorites)
	case 0x00A6:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserBack)
	case 0x00A7:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserForward)
	case 0x00A9:
		return tao.NewKeyCode(tao.KeyCodeKindEject)
	case 0x00AB:
		return tao.NewKeyCode(tao.KeyCodeKindMediaTrackNext)
	case 0x00AC:
		return tao.NewKeyCode(tao.KeyCodeKindMediaPlayPause)
	case 0x00AD:
		return tao.NewKeyCode(tao.KeyCodeKindMediaTrackPrevious)
	case 0x00AE:
		return tao.NewKeyCode(tao.KeyCodeKindMediaStop)
	case 0x00B3:
		return tao.NewKeyCode(tao.KeyCodeKindMediaSelect)
	case 0x00B4:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserHome)
	case 0x00B5:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserRefresh)
	case 0x00BF:
		return tao.NewKeyCode(tao.KeyCodeKindF13)
	case 0x00C0:
		return tao.NewKeyCode(tao.KeyCodeKindF14)
	case 0x00C1:
		return tao.NewKeyCode(tao.KeyCodeKindF15)
	case 0x00C2:
		return tao.NewKeyCode(tao.KeyCodeKindF16)
	case 0x00C3:
		return tao.NewKeyCode(tao.KeyCodeKindF17)
	case 0x00C4:
		return tao.NewKeyCode(tao.KeyCodeKindF18)
	case 0x00C5:
		return tao.NewKeyCode(tao.KeyCodeKindF19)
	case 0x00C6:
		return tao.NewKeyCode(tao.KeyCodeKindF20)
	case 0x00C7:
		return tao.NewKeyCode(tao.KeyCodeKindF21)
	case 0x00C8:
		return tao.NewKeyCode(tao.KeyCodeKindF22)
	case 0x00C9:
		return tao.NewKeyCode(tao.KeyCodeKindF23)
	case 0x00CA:
		return tao.NewKeyCode(tao.KeyCodeKindF24)
	case 0x00E1:
		return tao.NewKeyCode(tao.KeyCodeKindBrowserSearch)
	default:
		return tao.NewKeyCodeUnidentified(tao.NativeKeyCodeGtk{Code: uint16(scancode)})
	}
}
