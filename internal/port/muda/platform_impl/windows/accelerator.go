// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/accelerator/windows.rs. Upstream has these as methods of the shared
// accelerator types. They are functions here because only this package needs them.

package windows

import (
	"strings"
	"unicode/utf8"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/muda"
)

// VkKeyScanW has the virtual key in the low byte and the shift state in the high byte.
const (
	vkKeyScanKeyMask = 0x00ff
	vkKeyScanShift   = 0x01
	vkKeyScanControl = 0x02
	vkKeyScanAlt     = 0x04
)

func unsupportedKey(value string) error {
	return muda.AcceleratorParseError{Kind: muda.AcceleratorParseErrorUnsupportedKey, Value: value}
}

// toAccel is MenuAccelerator::to_accel.
func toAccel(sys Sys, a *muda.MenuAccelerator, menuID uint16) (ACCEL, error) {
	if a.Physical != nil {
		vk, err := codeToVK(a.Physical.Key())
		if err != nil {
			return ACCEL{}, err
		}
		return acceleratorToAccel(a.Physical.Modifiers(), vk, menuID)
	}
	vk, err := keyToVK(sys, a.Logical.Key())
	if err != nil {
		return ACCEL{}, err
	}
	return acceleratorToAccel(a.Logical.Modifiers(), vk, menuID)
}

func acceleratorToAccel(modifiers kt.Modifiers, vk uint16, menuID uint16) (ACCEL, error) {
	const supported = kt.ModifiersShift | kt.ModifiersControl | kt.ModifiersAlt
	if unsupported := modifiers &^ supported; unsupported != 0 {
		return ACCEL{}, unsupportedKey("Windows accelerator modifier: " + debugModifiers(unsupported))
	}
	virt := uint8(FVIRTKEY)
	if modifiers.Contains(kt.ModifiersShift) {
		virt |= FSHIFT
	}
	if modifiers.Contains(kt.ModifiersControl) {
		virt |= FCONTROL
	}
	if modifiers.Contains(kt.ModifiersAlt) {
		virt |= FALT
	}
	// A character can need Shift, as + does in Ctrl++, or on some layouts Ctrl and Alt.
	shiftState := vk >> 8
	if shiftState&vkKeyScanShift != 0 {
		virt |= FSHIFT
	}
	if shiftState&vkKeyScanControl != 0 {
		virt |= FCONTROL
	}
	if shiftState&vkKeyScanAlt != 0 {
		virt |= FALT
	}
	return ACCEL{FVirt: virt, Key: vk & vkKeyScanKeyMask, Cmd: menuID}, nil
}

// debugModifiers is the {:?} text the bitflags crate gives to Modifiers.
func debugModifiers(m kt.Modifiers) string {
	names := []struct {
		flag kt.Modifiers
		name string
	}{
		{kt.ModifiersAlt, "ALT"}, {kt.ModifiersAltGraph, "ALT_GRAPH"}, {kt.ModifiersCapsLock, "CAPS_LOCK"},
		{kt.ModifiersControl, "CONTROL"}, {kt.ModifiersFn, "FN"}, {kt.ModifiersFnLock, "FN_LOCK"},
		{kt.ModifiersMeta, "META"}, {kt.ModifiersNumLock, "NUM_LOCK"}, {kt.ModifiersScrollLock, "SCROLL_LOCK"},
		{kt.ModifiersShift, "SHIFT"}, {kt.ModifiersSymbol, "SYMBOL"}, {kt.ModifiersSymbolLock, "SYMBOL_LOCK"},
		{kt.ModifiersHyper, "HYPER"}, {kt.ModifiersSuper, "SUPER"},
	}
	var set []string
	for _, n := range names {
		if m.Contains(n.flag) {
			set = append(set, n.name)
		}
	}
	return "Modifiers(" + strings.Join(set, " | ") + ")"
}

func codeToVK(code kt.Code) (uint16, error) {
	switch code {
	case kt.CodeBackquote:
		return VK_OEM_3, nil
	case kt.CodeBackslash:
		return VK_OEM_5, nil
	case kt.CodeBracketLeft:
		return VK_OEM_4, nil
	case kt.CodeBracketRight:
		return VK_OEM_6, nil
	case kt.CodeComma:
		return VK_OEM_COMMA, nil
	case kt.CodeDigit0:
		return VK_0, nil
	case kt.CodeDigit1:
		return VK_1, nil
	case kt.CodeDigit2:
		return VK_2, nil
	case kt.CodeDigit3:
		return VK_3, nil
	case kt.CodeDigit4:
		return VK_4, nil
	case kt.CodeDigit5:
		return VK_5, nil
	case kt.CodeDigit6:
		return VK_6, nil
	case kt.CodeDigit7:
		return VK_7, nil
	case kt.CodeDigit8:
		return VK_8, nil
	case kt.CodeDigit9:
		return VK_9, nil
	case kt.CodeEqual:
		return VK_OEM_PLUS, nil
	case kt.CodeIntlBackslash:
		return VK_OEM_102, nil
	case kt.CodeIntlYen:
		return VK_OEM_5, nil
	case kt.CodeKeyA:
		return VK_A, nil
	case kt.CodeKeyB:
		return VK_B, nil
	case kt.CodeKeyC:
		return VK_C, nil
	case kt.CodeKeyD:
		return VK_D, nil
	case kt.CodeKeyE:
		return VK_E, nil
	case kt.CodeKeyF:
		return VK_F, nil
	case kt.CodeKeyG:
		return VK_G, nil
	case kt.CodeKeyH:
		return VK_H, nil
	case kt.CodeKeyI:
		return VK_I, nil
	case kt.CodeKeyJ:
		return VK_J, nil
	case kt.CodeKeyK:
		return VK_K, nil
	case kt.CodeKeyL:
		return VK_L, nil
	case kt.CodeKeyM:
		return VK_M, nil
	case kt.CodeKeyN:
		return VK_N, nil
	case kt.CodeKeyO:
		return VK_O, nil
	case kt.CodeKeyP:
		return VK_P, nil
	case kt.CodeKeyQ:
		return VK_Q, nil
	case kt.CodeKeyR:
		return VK_R, nil
	case kt.CodeKeyS:
		return VK_S, nil
	case kt.CodeKeyT:
		return VK_T, nil
	case kt.CodeKeyU:
		return VK_U, nil
	case kt.CodeKeyV:
		return VK_V, nil
	case kt.CodeKeyW:
		return VK_W, nil
	case kt.CodeKeyX:
		return VK_X, nil
	case kt.CodeKeyY:
		return VK_Y, nil
	case kt.CodeKeyZ:
		return VK_Z, nil
	case kt.CodeMinus:
		return VK_OEM_MINUS, nil
	case kt.CodePeriod:
		return VK_OEM_PERIOD, nil
	case kt.CodeQuote:
		return VK_OEM_7, nil
	case kt.CodeSemicolon:
		return VK_OEM_1, nil
	case kt.CodeSlash:
		return VK_OEM_2, nil
	case kt.CodeAltLeft:
		return VK_LMENU, nil
	case kt.CodeAltRight:
		return VK_RMENU, nil
	case kt.CodeBackspace:
		return VK_BACK, nil
	case kt.CodeCapsLock:
		return VK_CAPITAL, nil
	case kt.CodeContextMenu:
		return VK_APPS, nil
	case kt.CodeControlLeft:
		return VK_LCONTROL, nil
	case kt.CodeControlRight:
		return VK_RCONTROL, nil
	case kt.CodeEnter:
		return VK_RETURN, nil
	case kt.CodeMetaLeft:
		return VK_LWIN, nil
	case kt.CodeMetaRight:
		return VK_RWIN, nil
	case kt.CodeShiftLeft:
		return VK_LSHIFT, nil
	case kt.CodeShiftRight:
		return VK_RSHIFT, nil
	case kt.CodeSpace:
		return VK_SPACE, nil
	case kt.CodeTab:
		return VK_TAB, nil
	case kt.CodeConvert:
		return VK_CONVERT, nil
	case kt.CodeKanaMode, kt.CodeLang1:
		return VK_KANA, nil
	case kt.CodeLang2:
		return VK_KANJI, nil
	case kt.CodeNonConvert:
		return VK_NONCONVERT, nil
	case kt.CodeDelete:
		return VK_DELETE, nil
	case kt.CodeEnd:
		return VK_END, nil
	case kt.CodeHelp:
		return VK_HELP, nil
	case kt.CodeHome:
		return VK_HOME, nil
	case kt.CodeInsert:
		return VK_INSERT, nil
	case kt.CodePageDown:
		return VK_NEXT, nil
	case kt.CodePageUp:
		return VK_PRIOR, nil
	case kt.CodeArrowDown:
		return VK_DOWN, nil
	case kt.CodeArrowLeft:
		return VK_LEFT, nil
	case kt.CodeArrowRight:
		return VK_RIGHT, nil
	case kt.CodeArrowUp:
		return VK_UP, nil
	case kt.CodeNumLock:
		return VK_NUMLOCK, nil
	case kt.CodeNumpad0:
		return VK_NUMPAD0, nil
	case kt.CodeNumpad1:
		return VK_NUMPAD1, nil
	case kt.CodeNumpad2:
		return VK_NUMPAD2, nil
	case kt.CodeNumpad3:
		return VK_NUMPAD3, nil
	case kt.CodeNumpad4:
		return VK_NUMPAD4, nil
	case kt.CodeNumpad5:
		return VK_NUMPAD5, nil
	case kt.CodeNumpad6:
		return VK_NUMPAD6, nil
	case kt.CodeNumpad7:
		return VK_NUMPAD7, nil
	case kt.CodeNumpad8:
		return VK_NUMPAD8, nil
	case kt.CodeNumpad9:
		return VK_NUMPAD9, nil
	case kt.CodeNumpadAdd:
		return VK_ADD, nil
	case kt.CodeNumpadBackspace:
		return VK_BACK, nil
	case kt.CodeNumpadClear:
		return VK_CLEAR, nil
	case kt.CodeNumpadComma:
		return VK_SEPARATOR, nil
	case kt.CodeNumpadDecimal:
		return VK_DECIMAL, nil
	case kt.CodeNumpadDivide:
		return VK_DIVIDE, nil
	case kt.CodeNumpadEnter:
		return VK_RETURN, nil
	case kt.CodeNumpadEqual:
		return VK_OEM_NEC_EQUAL, nil
	case kt.CodeNumpadMultiply:
		return VK_MULTIPLY, nil
	case kt.CodeNumpadSubtract:
		return VK_SUBTRACT, nil
	case kt.CodeEscape:
		return VK_ESCAPE, nil
	case kt.CodePrintScreen:
		return VK_SNAPSHOT, nil
	case kt.CodeScrollLock:
		return VK_SCROLL, nil
	case kt.CodePause:
		return VK_PAUSE, nil
	case kt.CodeBrowserBack:
		return VK_BROWSER_BACK, nil
	case kt.CodeBrowserFavorites:
		return VK_BROWSER_FAVORITES, nil
	case kt.CodeBrowserForward:
		return VK_BROWSER_FORWARD, nil
	case kt.CodeBrowserHome:
		return VK_BROWSER_HOME, nil
	case kt.CodeBrowserRefresh:
		return VK_BROWSER_REFRESH, nil
	case kt.CodeBrowserSearch:
		return VK_BROWSER_SEARCH, nil
	case kt.CodeBrowserStop:
		return VK_BROWSER_STOP, nil
	case kt.CodeLaunchApp1:
		return VK_LAUNCH_APP1, nil
	case kt.CodeLaunchApp2:
		return VK_LAUNCH_APP2, nil
	case kt.CodeLaunchMail:
		return VK_LAUNCH_MAIL, nil
	case kt.CodeMediaPlayPause:
		return VK_MEDIA_PLAY_PAUSE, nil
	case kt.CodeMediaSelect:
		return VK_LAUNCH_MEDIA_SELECT, nil
	case kt.CodeMediaStop:
		return VK_MEDIA_STOP, nil
	case kt.CodeMediaTrackNext:
		return VK_MEDIA_NEXT_TRACK, nil
	case kt.CodeMediaTrackPrevious:
		return VK_MEDIA_PREV_TRACK, nil
	case kt.CodeSleep:
		return VK_SLEEP, nil
	case kt.CodeAudioVolumeDown:
		return VK_VOLUME_DOWN, nil
	case kt.CodeAudioVolumeMute:
		return VK_VOLUME_MUTE, nil
	case kt.CodeAudioVolumeUp:
		return VK_VOLUME_UP, nil
	case kt.CodeHiragana:
		return VK_DBE_HIRAGANA, nil
	case kt.CodeKatakana:
		return VK_DBE_KATAKANA, nil
	case kt.CodeF1:
		return VK_F1, nil
	case kt.CodeF2:
		return VK_F2, nil
	case kt.CodeF3:
		return VK_F3, nil
	case kt.CodeF4:
		return VK_F4, nil
	case kt.CodeF5:
		return VK_F5, nil
	case kt.CodeF6:
		return VK_F6, nil
	case kt.CodeF7:
		return VK_F7, nil
	case kt.CodeF8:
		return VK_F8, nil
	case kt.CodeF9:
		return VK_F9, nil
	case kt.CodeF10:
		return VK_F10, nil
	case kt.CodeF11:
		return VK_F11, nil
	case kt.CodeF12:
		return VK_F12, nil
	case kt.CodeF13:
		return VK_F13, nil
	case kt.CodeF14:
		return VK_F14, nil
	case kt.CodeF15:
		return VK_F15, nil
	case kt.CodeF16:
		return VK_F16, nil
	case kt.CodeF17:
		return VK_F17, nil
	case kt.CodeF18:
		return VK_F18, nil
	case kt.CodeF19:
		return VK_F19, nil
	case kt.CodeF20:
		return VK_F20, nil
	case kt.CodeF21:
		return VK_F21, nil
	case kt.CodeF22:
		return VK_F22, nil
	case kt.CodeF23:
		return VK_F23, nil
	case kt.CodeF24:
		return VK_F24, nil
	}
	return 0, unsupportedKey(code.String())
}

func keyToVK(sys Sys, key kt.Key) (uint16, error) {
	switch key := key.(type) {
	case kt.KeyCharacter:
		return characterToVK(sys, key.Value)
	case kt.KeyNamed:
		return namedKeyToVK(key.Value)
	}
	return 0, unsupportedKey("")
}

func namedKeyToVK(key kt.NamedKey) (uint16, error) {
	switch key {
	case kt.NamedKeyAlt:
		return VK_MENU, nil
	case kt.NamedKeyAltGraph:
		return VK_RMENU, nil
	case kt.NamedKeyCapsLock:
		return VK_CAPITAL, nil
	case kt.NamedKeyControl:
		return VK_CONTROL, nil
	case kt.NamedKeyMeta, kt.NamedKeySuper:
		return VK_LWIN, nil
	case kt.NamedKeyNumLock:
		return VK_NUMLOCK, nil
	case kt.NamedKeyScrollLock:
		return VK_SCROLL, nil
	case kt.NamedKeyShift:
		return VK_SHIFT, nil
	case kt.NamedKeyEnter:
		return VK_RETURN, nil
	case kt.NamedKeyTab:
		return VK_TAB, nil
	case kt.NamedKeyArrowDown:
		return VK_DOWN, nil
	case kt.NamedKeyArrowLeft:
		return VK_LEFT, nil
	case kt.NamedKeyArrowRight:
		return VK_RIGHT, nil
	case kt.NamedKeyArrowUp:
		return VK_UP, nil
	case kt.NamedKeyEnd:
		return VK_END, nil
	case kt.NamedKeyHome:
		return VK_HOME, nil
	case kt.NamedKeyPageDown:
		return VK_NEXT, nil
	case kt.NamedKeyPageUp:
		return VK_PRIOR, nil
	case kt.NamedKeyBackspace:
		return VK_BACK, nil
	case kt.NamedKeyClear:
		return VK_CLEAR, nil
	case kt.NamedKeyCrSel:
		return VK_CRSEL, nil
	case kt.NamedKeyDelete:
		return VK_DELETE, nil
	case kt.NamedKeyEraseEof:
		return VK_EREOF, nil
	case kt.NamedKeyExSel:
		return VK_EXSEL, nil
	case kt.NamedKeyInsert:
		return VK_INSERT, nil
	case kt.NamedKeyAccept:
		return VK_ACCEPT, nil
	case kt.NamedKeyAttn:
		return VK_ATTN, nil
	case kt.NamedKeyCancel:
		return VK_CANCEL, nil
	case kt.NamedKeyContextMenu:
		return VK_APPS, nil
	case kt.NamedKeyEscape:
		return VK_ESCAPE, nil
	case kt.NamedKeyExecute:
		return VK_EXECUTE, nil
	case kt.NamedKeyHelp:
		return VK_HELP, nil
	case kt.NamedKeyPause:
		return VK_PAUSE, nil
	case kt.NamedKeyPlay:
		return VK_PLAY, nil
	case kt.NamedKeySelect:
		return VK_SELECT, nil
	case kt.NamedKeyZoomIn, kt.NamedKeyZoomOut, kt.NamedKeyZoomToggle:
		return VK_ZOOM, nil
	case kt.NamedKeyPrintScreen:
		return VK_SNAPSHOT, nil
	case kt.NamedKeyStandby:
		return VK_SLEEP, nil
	case kt.NamedKeyAlphanumeric:
		return VK_DBE_ALPHANUMERIC, nil
	case kt.NamedKeyCodeInput:
		return VK_DBE_CODEINPUT, nil
	case kt.NamedKeyConvert:
		return VK_CONVERT, nil
	case kt.NamedKeyFinalMode:
		return VK_FINAL, nil
	case kt.NamedKeyModeChange:
		return VK_MODECHANGE, nil
	case kt.NamedKeyNonConvert:
		return VK_NONCONVERT, nil
	case kt.NamedKeyProcess:
		return VK_PROCESSKEY, nil
	case kt.NamedKeyHangulMode, kt.NamedKeyKanaMode:
		return VK_KANA, nil
	case kt.NamedKeyHanjaMode, kt.NamedKeyKanjiMode:
		return VK_KANJI, nil
	case kt.NamedKeyJunjaMode:
		return VK_JUNJA, nil
	case kt.NamedKeyHankaku:
		return VK_DBE_SBCSCHAR, nil
	case kt.NamedKeyHiragana:
		return VK_DBE_HIRAGANA, nil
	case kt.NamedKeyKatakana:
		return VK_DBE_KATAKANA, nil
	case kt.NamedKeyRomaji:
		return VK_DBE_ROMAN, nil
	case kt.NamedKeyZenkaku:
		return VK_DBE_DBCSCHAR, nil
	case kt.NamedKeyMediaPlayPause:
		return VK_MEDIA_PLAY_PAUSE, nil
	case kt.NamedKeyMediaStop:
		return VK_MEDIA_STOP, nil
	case kt.NamedKeyMediaTrackNext:
		return VK_MEDIA_NEXT_TRACK, nil
	case kt.NamedKeyMediaTrackPrevious:
		return VK_MEDIA_PREV_TRACK, nil
	case kt.NamedKeyAudioVolumeDown:
		return VK_VOLUME_DOWN, nil
	case kt.NamedKeyAudioVolumeMute:
		return VK_VOLUME_MUTE, nil
	case kt.NamedKeyAudioVolumeUp:
		return VK_VOLUME_UP, nil
	case kt.NamedKeyLaunchApplication1:
		return VK_LAUNCH_APP1, nil
	case kt.NamedKeyLaunchApplication2:
		return VK_LAUNCH_APP2, nil
	case kt.NamedKeyLaunchMail:
		return VK_LAUNCH_MAIL, nil
	case kt.NamedKeyLaunchMediaPlayer:
		return VK_LAUNCH_MEDIA_SELECT, nil
	case kt.NamedKeyBrowserBack:
		return VK_BROWSER_BACK, nil
	case kt.NamedKeyBrowserFavorites:
		return VK_BROWSER_FAVORITES, nil
	case kt.NamedKeyBrowserForward:
		return VK_BROWSER_FORWARD, nil
	case kt.NamedKeyBrowserHome:
		return VK_BROWSER_HOME, nil
	case kt.NamedKeyBrowserRefresh:
		return VK_BROWSER_REFRESH, nil
	case kt.NamedKeyBrowserSearch:
		return VK_BROWSER_SEARCH, nil
	case kt.NamedKeyBrowserStop:
		return VK_BROWSER_STOP, nil
	case kt.NamedKeyMediaApps:
		return VK_APPS, nil
	case kt.NamedKeyF1:
		return VK_F1, nil
	case kt.NamedKeyF2:
		return VK_F2, nil
	case kt.NamedKeyF3:
		return VK_F3, nil
	case kt.NamedKeyF4:
		return VK_F4, nil
	case kt.NamedKeyF5:
		return VK_F5, nil
	case kt.NamedKeyF6:
		return VK_F6, nil
	case kt.NamedKeyF7:
		return VK_F7, nil
	case kt.NamedKeyF8:
		return VK_F8, nil
	case kt.NamedKeyF9:
		return VK_F9, nil
	case kt.NamedKeyF10:
		return VK_F10, nil
	case kt.NamedKeyF11:
		return VK_F11, nil
	case kt.NamedKeyF12:
		return VK_F12, nil
	case kt.NamedKeyF13:
		return VK_F13, nil
	case kt.NamedKeyF14:
		return VK_F14, nil
	case kt.NamedKeyF15:
		return VK_F15, nil
	case kt.NamedKeyF16:
		return VK_F16, nil
	case kt.NamedKeyF17:
		return VK_F17, nil
	case kt.NamedKeyF18:
		return VK_F18, nil
	case kt.NamedKeyF19:
		return VK_F19, nil
	case kt.NamedKeyF20:
		return VK_F20, nil
	case kt.NamedKeyF21:
		return VK_F21, nil
	case kt.NamedKeyF22:
		return VK_F22, nil
	case kt.NamedKeyF23:
		return VK_F23, nil
	case kt.NamedKeyF24:
		return VK_F24, nil
	}
	return 0, unsupportedKey(key.String())
}

func characterToVK(sys Sys, character string) (uint16, error) {
	c, size := utf8.DecodeRuneInString(character)
	if size == 0 {
		return 0, unsupportedKey(character)
	}
	// Upstream has the first character under the same name by now, so its error names only that.
	if size < len(character) || c > 0xffff {
		return 0, unsupportedKey(string(c))
	}
	result := sys.VkKeyScanW(uint16(c))
	if result == -1 {
		return 0, unsupportedKey(string(c))
	}
	return uint16(result), nil
}

// displayAccelerator is <MenuAccelerator as Display>: what the menu shows after the tab.
func displayAccelerator(a *muda.MenuAccelerator) string {
	if a.Physical != nil {
		label, ok := codeDisplay(a.Physical.Key())
		if !ok {
			label = a.Physical.Key().String()
		}
		return writeModifiers(a.Physical.Modifiers()) + label
	}
	label, ok := keyDisplay(a.Logical.Key())
	if !ok {
		label = a.Logical.Key().String()
	}
	return writeModifiers(a.Logical.Modifiers()) + label
}

func writeModifiers(modifiers kt.Modifiers) string {
	var out string
	for _, m := range []struct {
		flag kt.Modifiers
		text string
	}{
		{kt.ModifiersControl, "Ctrl+"}, {kt.ModifiersShift, "Shift+"}, {kt.ModifiersAlt, "Alt+"},
		{kt.ModifiersMeta, "Meta+"}, {kt.ModifiersSuper, "Super+"}, {kt.ModifiersHyper, "Hyper+"},
	} {
		if modifiers.Contains(m.flag) {
			out += m.text
		}
	}
	return out
}

func codeDisplay(code kt.Code) (string, bool) {
	switch code {
	case kt.CodeBackquote:
		return "`", true
	case kt.CodeBackslash:
		return "\\", true
	case kt.CodeBracketLeft:
		return "[", true
	case kt.CodeBracketRight:
		return "]", true
	case kt.CodeComma:
		return ",", true
	case kt.CodeDigit0, kt.CodeNumpad0:
		return "0", true
	case kt.CodeDigit1, kt.CodeNumpad1:
		return "1", true
	case kt.CodeDigit2, kt.CodeNumpad2:
		return "2", true
	case kt.CodeDigit3, kt.CodeNumpad3:
		return "3", true
	case kt.CodeDigit4, kt.CodeNumpad4:
		return "4", true
	case kt.CodeDigit5, kt.CodeNumpad5:
		return "5", true
	case kt.CodeDigit6, kt.CodeNumpad6:
		return "6", true
	case kt.CodeDigit7, kt.CodeNumpad7:
		return "7", true
	case kt.CodeDigit8, kt.CodeNumpad8:
		return "8", true
	case kt.CodeDigit9, kt.CodeNumpad9:
		return "9", true
	case kt.CodeEqual, kt.CodeNumpadEqual:
		return "=", true
	case kt.CodeIntlYen:
		return "\\", true
	case kt.CodeKeyA:
		return "A", true
	case kt.CodeKeyB:
		return "B", true
	case kt.CodeKeyC:
		return "C", true
	case kt.CodeKeyD:
		return "D", true
	case kt.CodeKeyE:
		return "E", true
	case kt.CodeKeyF:
		return "F", true
	case kt.CodeKeyG:
		return "G", true
	case kt.CodeKeyH:
		return "H", true
	case kt.CodeKeyI:
		return "I", true
	case kt.CodeKeyJ:
		return "J", true
	case kt.CodeKeyK:
		return "K", true
	case kt.CodeKeyL:
		return "L", true
	case kt.CodeKeyM:
		return "M", true
	case kt.CodeKeyN:
		return "N", true
	case kt.CodeKeyO:
		return "O", true
	case kt.CodeKeyP:
		return "P", true
	case kt.CodeKeyQ:
		return "Q", true
	case kt.CodeKeyR:
		return "R", true
	case kt.CodeKeyS:
		return "S", true
	case kt.CodeKeyT:
		return "T", true
	case kt.CodeKeyU:
		return "U", true
	case kt.CodeKeyV:
		return "V", true
	case kt.CodeKeyW:
		return "W", true
	case kt.CodeKeyX:
		return "X", true
	case kt.CodeKeyY:
		return "Y", true
	case kt.CodeKeyZ:
		return "Z", true
	case kt.CodeMinus, kt.CodeNumpadSubtract:
		return "-", true
	case kt.CodePeriod, kt.CodeNumpadDecimal:
		return ".", true
	case kt.CodeQuote:
		return "'", true
	case kt.CodeSemicolon:
		return ";", true
	case kt.CodeSlash, kt.CodeNumpadDivide:
		return "/", true
	case kt.CodeAltLeft, kt.CodeAltRight:
		return "Alt", true
	case kt.CodeBackspace, kt.CodeNumpadBackspace:
		return "Backspace", true
	case kt.CodeCapsLock:
		return "CapsLock", true
	case kt.CodeContextMenu:
		return "Menu", true
	case kt.CodeControlLeft, kt.CodeControlRight:
		return "Ctrl", true
	case kt.CodeEnter, kt.CodeNumpadEnter:
		return "Enter", true
	case kt.CodeMetaLeft, kt.CodeMetaRight:
		return "Win", true
	case kt.CodeShiftLeft, kt.CodeShiftRight:
		return "Shift", true
	case kt.CodeSpace:
		return "Space", true
	case kt.CodeTab:
		return "Tab", true
	case kt.CodeConvert:
		return "Convert", true
	case kt.CodeKanaMode, kt.CodeLang1:
		return "Kana", true
	case kt.CodeLang2:
		return "Kanji", true
	case kt.CodeNonConvert:
		return "NonConvert", true
	case kt.CodeDelete:
		return "Del", true
	case kt.CodeEnd:
		return "End", true
	case kt.CodeHelp:
		return "Help", true
	case kt.CodeHome:
		return "Home", true
	case kt.CodeInsert:
		return "Ins", true
	case kt.CodePageDown:
		return "PgDn", true
	case kt.CodePageUp:
		return "PgUp", true
	case kt.CodeArrowDown:
		return "Down", true
	case kt.CodeArrowLeft:
		return "Left", true
	case kt.CodeArrowRight:
		return "Right", true
	case kt.CodeArrowUp:
		return "Up", true
	case kt.CodeNumLock:
		return "NumLock", true
	case kt.CodeNumpadAdd:
		return "+", true
	case kt.CodeNumpadClear:
		return "Clear", true
	case kt.CodeNumpadComma:
		return ",", true
	case kt.CodeNumpadMultiply:
		return "*", true
	case kt.CodeEscape:
		return "Esc", true
	case kt.CodePrintScreen:
		return "PrintScreen", true
	case kt.CodeScrollLock:
		return "ScrollLock", true
	case kt.CodePause:
		return "Pause", true
	case kt.CodeBrowserBack:
		return "BrowserBack", true
	case kt.CodeBrowserFavorites:
		return "BrowserFavorites", true
	case kt.CodeBrowserForward:
		return "BrowserForward", true
	case kt.CodeBrowserHome:
		return "BrowserHome", true
	case kt.CodeBrowserRefresh:
		return "BrowserRefresh", true
	case kt.CodeBrowserSearch:
		return "BrowserSearch", true
	case kt.CodeBrowserStop:
		return "BrowserStop", true
	case kt.CodeLaunchApp1:
		return "LaunchApp1", true
	case kt.CodeLaunchApp2:
		return "LaunchApp2", true
	case kt.CodeLaunchMail:
		return "LaunchMail", true
	case kt.CodeMediaPlayPause:
		return "MediaPlayPause", true
	case kt.CodeMediaSelect:
		return "MediaSelect", true
	case kt.CodeMediaStop:
		return "MediaStop", true
	case kt.CodeMediaTrackNext:
		return "MediaTrackNext", true
	case kt.CodeMediaTrackPrevious:
		return "MediaTrackPrevious", true
	case kt.CodeSleep:
		return "Sleep", true
	case kt.CodeAudioVolumeDown:
		return "VolumeDown", true
	case kt.CodeAudioVolumeMute:
		return "VolumeMute", true
	case kt.CodeAudioVolumeUp:
		return "VolumeUp", true
	case kt.CodeHiragana:
		return "Hiragana", true
	case kt.CodeKatakana:
		return "Katakana", true
	case kt.CodeF1:
		return "F1", true
	case kt.CodeF2:
		return "F2", true
	case kt.CodeF3:
		return "F3", true
	case kt.CodeF4:
		return "F4", true
	case kt.CodeF5:
		return "F5", true
	case kt.CodeF6:
		return "F6", true
	case kt.CodeF7:
		return "F7", true
	case kt.CodeF8:
		return "F8", true
	case kt.CodeF9:
		return "F9", true
	case kt.CodeF10:
		return "F10", true
	case kt.CodeF11:
		return "F11", true
	case kt.CodeF12:
		return "F12", true
	case kt.CodeF13:
		return "F13", true
	case kt.CodeF14:
		return "F14", true
	case kt.CodeF15:
		return "F15", true
	case kt.CodeF16:
		return "F16", true
	case kt.CodeF17:
		return "F17", true
	case kt.CodeF18:
		return "F18", true
	case kt.CodeF19:
		return "F19", true
	case kt.CodeF20:
		return "F20", true
	case kt.CodeF21:
		return "F21", true
	case kt.CodeF22:
		return "F22", true
	case kt.CodeF23:
		return "F23", true
	case kt.CodeF24:
		return "F24", true
	}
	return "", false
}

func keyDisplay(key kt.Key) (string, bool) {
	switch key := key.(type) {
	case kt.KeyCharacter:
		return characterDisplay(key.Value)
	case kt.KeyNamed:
		return namedKeyDisplay(key.Value)
	}
	return "", false
}

func namedKeyDisplay(key kt.NamedKey) (string, bool) {
	switch key {
	case kt.NamedKeyAlt:
		return "Alt", true
	case kt.NamedKeyAltGraph:
		return "AltGr", true
	case kt.NamedKeyCapsLock:
		return "CapsLock", true
	case kt.NamedKeyControl:
		return "Ctrl", true
	case kt.NamedKeyMeta, kt.NamedKeySuper:
		return "Win", true
	case kt.NamedKeyNumLock:
		return "NumLock", true
	case kt.NamedKeyScrollLock:
		return "ScrollLock", true
	case kt.NamedKeyShift:
		return "Shift", true
	case kt.NamedKeyEnter:
		return "Enter", true
	case kt.NamedKeyTab:
		return "Tab", true
	case kt.NamedKeyArrowDown:
		return "Down", true
	case kt.NamedKeyArrowLeft:
		return "Left", true
	case kt.NamedKeyArrowRight:
		return "Right", true
	case kt.NamedKeyArrowUp:
		return "Up", true
	case kt.NamedKeyEnd:
		return "End", true
	case kt.NamedKeyHome:
		return "Home", true
	case kt.NamedKeyPageDown:
		return "PgDn", true
	case kt.NamedKeyPageUp:
		return "PgUp", true
	case kt.NamedKeyBackspace:
		return "Backspace", true
	case kt.NamedKeyClear:
		return "Clear", true
	case kt.NamedKeyCrSel:
		return "CrSel", true
	case kt.NamedKeyDelete:
		return "Del", true
	case kt.NamedKeyEraseEof:
		return "EraseEof", true
	case kt.NamedKeyExSel:
		return "ExSel", true
	case kt.NamedKeyInsert:
		return "Ins", true
	case kt.NamedKeyAccept:
		return "Accept", true
	case kt.NamedKeyAttn:
		return "Attn", true
	case kt.NamedKeyCancel:
		return "Cancel", true
	case kt.NamedKeyContextMenu:
		return "Menu", true
	case kt.NamedKeyEscape:
		return "Esc", true
	case kt.NamedKeyExecute:
		return "Execute", true
	case kt.NamedKeyHelp:
		return "Help", true
	case kt.NamedKeyPause:
		return "Pause", true
	case kt.NamedKeyPlay:
		return "Play", true
	case kt.NamedKeySelect:
		return "Select", true
	case kt.NamedKeyZoomIn, kt.NamedKeyZoomOut, kt.NamedKeyZoomToggle:
		return "Zoom", true
	case kt.NamedKeyPrintScreen:
		return "PrintScreen", true
	case kt.NamedKeyStandby:
		return "Sleep", true
	case kt.NamedKeyAlphanumeric:
		return "Alphanumeric", true
	case kt.NamedKeyCodeInput:
		return "CodeInput", true
	case kt.NamedKeyConvert:
		return "Convert", true
	case kt.NamedKeyFinalMode:
		return "FinalMode", true
	case kt.NamedKeyModeChange:
		return "ModeChange", true
	case kt.NamedKeyNonConvert:
		return "NonConvert", true
	case kt.NamedKeyProcess:
		return "Process", true
	case kt.NamedKeyHangulMode, kt.NamedKeyKanaMode:
		return "Kana", true
	case kt.NamedKeyHanjaMode, kt.NamedKeyKanjiMode:
		return "Kanji", true
	case kt.NamedKeyJunjaMode:
		return "JunjaMode", true
	case kt.NamedKeyHankaku:
		return "Hankaku", true
	case kt.NamedKeyHiragana:
		return "Hiragana", true
	case kt.NamedKeyKatakana:
		return "Katakana", true
	case kt.NamedKeyRomaji:
		return "Romaji", true
	case kt.NamedKeyZenkaku:
		return "Zenkaku", true
	case kt.NamedKeyMediaPlayPause:
		return "MediaPlayPause", true
	case kt.NamedKeyMediaStop:
		return "MediaStop", true
	case kt.NamedKeyMediaTrackNext:
		return "MediaTrackNext", true
	case kt.NamedKeyMediaTrackPrevious:
		return "MediaTrackPrevious", true
	case kt.NamedKeyAudioVolumeDown:
		return "VolumeDown", true
	case kt.NamedKeyAudioVolumeMute:
		return "VolumeMute", true
	case kt.NamedKeyAudioVolumeUp:
		return "VolumeUp", true
	case kt.NamedKeyLaunchApplication1:
		return "LaunchApplication1", true
	case kt.NamedKeyLaunchApplication2:
		return "LaunchApplication2", true
	case kt.NamedKeyLaunchMail:
		return "LaunchMail", true
	case kt.NamedKeyLaunchMediaPlayer:
		return "LaunchMediaPlayer", true
	case kt.NamedKeyBrowserBack:
		return "BrowserBack", true
	case kt.NamedKeyBrowserFavorites:
		return "BrowserFavorites", true
	case kt.NamedKeyBrowserForward:
		return "BrowserForward", true
	case kt.NamedKeyBrowserHome:
		return "BrowserHome", true
	case kt.NamedKeyBrowserRefresh:
		return "BrowserRefresh", true
	case kt.NamedKeyBrowserSearch:
		return "BrowserSearch", true
	case kt.NamedKeyBrowserStop:
		return "BrowserStop", true
	case kt.NamedKeyMediaApps:
		return "MediaApps", true
	case kt.NamedKeyF1:
		return "F1", true
	case kt.NamedKeyF2:
		return "F2", true
	case kt.NamedKeyF3:
		return "F3", true
	case kt.NamedKeyF4:
		return "F4", true
	case kt.NamedKeyF5:
		return "F5", true
	case kt.NamedKeyF6:
		return "F6", true
	case kt.NamedKeyF7:
		return "F7", true
	case kt.NamedKeyF8:
		return "F8", true
	case kt.NamedKeyF9:
		return "F9", true
	case kt.NamedKeyF10:
		return "F10", true
	case kt.NamedKeyF11:
		return "F11", true
	case kt.NamedKeyF12:
		return "F12", true
	case kt.NamedKeyF13:
		return "F13", true
	case kt.NamedKeyF14:
		return "F14", true
	case kt.NamedKeyF15:
		return "F15", true
	case kt.NamedKeyF16:
		return "F16", true
	case kt.NamedKeyF17:
		return "F17", true
	case kt.NamedKeyF18:
		return "F18", true
	case kt.NamedKeyF19:
		return "F19", true
	case kt.NamedKeyF20:
		return "F20", true
	case kt.NamedKeyF21:
		return "F21", true
	case kt.NamedKeyF22:
		return "F22", true
	case kt.NamedKeyF23:
		return "F23", true
	case kt.NamedKeyF24:
		return "F24", true
	}
	return "", false
}

func characterDisplay(character string) (string, bool) {
	if character == " " {
		return "Space", true
	}
	if utf8.RuneCountInString(character) == 1 {
		return muda.RustToUppercase(character), true
	}
	return "", false
}
