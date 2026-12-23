// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/keyboard.rs.
//
// Ownership:
// - keyStrings caches interned strings in a Go map guarded by keyStringsMu
//   (no Box::leak needed; ClearKeyStrings resets it in tests).
// - GdkKeymap* returned by gdk_keymap_get_default is borrowed and never unreffed.
// - keys/keyvals arrays returned by gdk_keymap_get_entries_for_keycode are
//   copied out and freed with g_free on every exit path where non-null
//   (upstream only calls g_free when nkeys > 0).
//
// Upstream quirks preserved verbatim:
// - MakeKeyEvent keeps upstream's swapped variable semantics: text and
//   text_with_all_modifiers both receive the group-0/level-0 character (not the
//   event keyval's modified character), and location comes from the
//   group-0/level-0 keyval.
// - RawKeyToLocation includes Meta_L/Meta_R even though RawKeyToKey does not.
// - GetModifiers returns only the modifier bit of that single key event.
// - hardwareKeycodeToKeyval selects the first entry with group==0 && level==0
//   and returns false if no such entry exists.
// - Departure for crash safety: gdk_keymap_get_default() returning null returns
//   (0, false) instead of dereferencing a null pointer.

package linux

import (
	"sync"

	"github.com/choism4/gouri/internal/port/tao"
)

var (
	keyStringsMu sync.Mutex
	keyStrings   = make(map[string]string)
)

func insertOrGetKeyStr(s string) string {
	keyStringsMu.Lock()
	defer keyStringsMu.Unlock()
	if existing, ok := keyStrings[s]; ok {
		return existing
	}
	keyStrings[s] = s
	return s
}

// ClearKeyStrings empties the interned key string cache.
func ClearKeyStrings() {
	keyStringsMu.Lock()
	clear(keyStrings)
	keyStringsMu.Unlock()
}

// KeyEventExtra implements tao.PlatformKeyEventExtra for Linux (GTK/GDK).
type KeyEventExtra struct {
	TextWithAllMods *string
	KeyWithoutMods  tao.Key
}

// TextWithAllModifiers implements tao.PlatformKeyEventExtra.
func (e KeyEventExtra) TextWithAllModifiers() (string, bool) {
	if e.TextWithAllMods == nil {
		return "", false
	}
	return *e.TextWithAllMods, true
}

// KeyWithoutModifiers implements tao.PlatformKeyEventExtra.
func (e KeyEventExtra) KeyWithoutModifiers() tao.Key {
	return e.KeyWithoutMods
}

// RawKeyToKey translates raw_key_to_key.
func RawKeyToKey(gdkKey RawKey) (tao.Key, bool) {
	switch gdkKey {
	case GDKKeyEscape:
		return tao.KeyNamed{Key: tao.NamedKeyEscape}, true
	case GDKKeyBackSpace:
		return tao.KeyNamed{Key: tao.NamedKeyBackspace}, true
	case GDKKeyTab, GDKKeyISO_Left_Tab:
		return tao.KeyNamed{Key: tao.NamedKeyTab}, true
	case GDKKeyReturn:
		return tao.KeyNamed{Key: tao.NamedKeyEnter}, true
	case GDKKeyControlL, GDKKeyControlR:
		return tao.KeyNamed{Key: tao.NamedKeyControl}, true
	case GDKKeyAltL, GDKKeyAltR:
		return tao.KeyNamed{Key: tao.NamedKeyAlt}, true
	case GDKKeyShiftL, GDKKeyShiftR:
		return tao.KeyNamed{Key: tao.NamedKeyShift}, true
	case GDKKeySuperL, GDKKeySuperR:
		return tao.KeyNamed{Key: tao.NamedKeySuper}, true
	case GDKKeyCapsLock:
		return tao.KeyNamed{Key: tao.NamedKeyCapsLock}, true
	case GDKKeyF1:
		return tao.KeyNamed{Key: tao.NamedKeyF1}, true
	case GDKKeyF2:
		return tao.KeyNamed{Key: tao.NamedKeyF2}, true
	case GDKKeyF3:
		return tao.KeyNamed{Key: tao.NamedKeyF3}, true
	case GDKKeyF4:
		return tao.KeyNamed{Key: tao.NamedKeyF4}, true
	case GDKKeyF5:
		return tao.KeyNamed{Key: tao.NamedKeyF5}, true
	case GDKKeyF6:
		return tao.KeyNamed{Key: tao.NamedKeyF6}, true
	case GDKKeyF7:
		return tao.KeyNamed{Key: tao.NamedKeyF7}, true
	case GDKKeyF8:
		return tao.KeyNamed{Key: tao.NamedKeyF8}, true
	case GDKKeyF9:
		return tao.KeyNamed{Key: tao.NamedKeyF9}, true
	case GDKKeyF10:
		return tao.KeyNamed{Key: tao.NamedKeyF10}, true
	case GDKKeyF11:
		return tao.KeyNamed{Key: tao.NamedKeyF11}, true
	case GDKKeyF12:
		return tao.KeyNamed{Key: tao.NamedKeyF12}, true
	case GDKKeyF13:
		return tao.KeyNamed{Key: tao.NamedKeyF13}, true
	case GDKKeyF14:
		return tao.KeyNamed{Key: tao.NamedKeyF14}, true
	case GDKKeyF15:
		return tao.KeyNamed{Key: tao.NamedKeyF15}, true
	case GDKKeyF16:
		return tao.KeyNamed{Key: tao.NamedKeyF16}, true
	case GDKKeyF17:
		return tao.KeyNamed{Key: tao.NamedKeyF17}, true
	case GDKKeyF18:
		return tao.KeyNamed{Key: tao.NamedKeyF18}, true
	case GDKKeyF19:
		return tao.KeyNamed{Key: tao.NamedKeyF19}, true
	case GDKKeyF20:
		return tao.KeyNamed{Key: tao.NamedKeyF20}, true
	case GDKKeyF21:
		return tao.KeyNamed{Key: tao.NamedKeyF21}, true
	case GDKKeyF22:
		return tao.KeyNamed{Key: tao.NamedKeyF22}, true
	case GDKKeyF23:
		return tao.KeyNamed{Key: tao.NamedKeyF23}, true
	case GDKKeyF24:
		return tao.KeyNamed{Key: tao.NamedKeyF24}, true
	case GDKKeyPrint:
		return tao.KeyNamed{Key: tao.NamedKeyPrintScreen}, true
	case GDKKeyScrollLock:
		return tao.KeyNamed{Key: tao.NamedKeyScrollLock}, true
	case GDKKeyPause:
		return tao.KeyNamed{Key: tao.NamedKeyPause}, true
	case GDKKeyInsert:
		return tao.KeyNamed{Key: tao.NamedKeyInsert}, true
	case GDKKeyDelete:
		return tao.KeyNamed{Key: tao.NamedKeyDelete}, true
	case GDKKeyHome:
		return tao.KeyNamed{Key: tao.NamedKeyHome}, true
	case GDKKeyEnd:
		return tao.KeyNamed{Key: tao.NamedKeyEnd}, true
	case GDKKeyPageUp:
		return tao.KeyNamed{Key: tao.NamedKeyPageUp}, true
	case GDKKeyPageDown:
		return tao.KeyNamed{Key: tao.NamedKeyPageDown}, true
	case GDKKeyNumLock:
		return tao.KeyNamed{Key: tao.NamedKeyNumLock}, true
	case GDKKeyUp:
		return tao.KeyNamed{Key: tao.NamedKeyArrowUp}, true
	case GDKKeyDown:
		return tao.KeyNamed{Key: tao.NamedKeyArrowDown}, true
	case GDKKeyLeft:
		return tao.KeyNamed{Key: tao.NamedKeyArrowLeft}, true
	case GDKKeyRight:
		return tao.KeyNamed{Key: tao.NamedKeyArrowRight}, true
	case GDKKeyClear:
		return tao.KeyNamed{Key: tao.NamedKeyClear}, true
	case GDKKeyMenu:
		return tao.KeyNamed{Key: tao.NamedKeyContextMenu}, true
	case GDKKeyWakeUp:
		return tao.KeyNamed{Key: tao.NamedKeyWakeUp}, true
	case GDKKeyLaunch0:
		return tao.KeyNamed{Key: tao.NamedKeyLaunchApplication1}, true
	case GDKKeyLaunch1:
		return tao.KeyNamed{Key: tao.NamedKeyLaunchApplication2}, true
	case GDKKeyISO_Level3_Shift:
		return tao.KeyNamed{Key: tao.NamedKeyAltGraph}, true
	case GDKKeyKPBegin:
		return tao.KeyNamed{Key: tao.NamedKeyClear}, true
	case GDKKeyKPDelete:
		return tao.KeyNamed{Key: tao.NamedKeyDelete}, true
	case GDKKeyKPDown:
		return tao.KeyNamed{Key: tao.NamedKeyArrowDown}, true
	case GDKKeyKPEnd:
		return tao.KeyNamed{Key: tao.NamedKeyEnd}, true
	case GDKKeyKPEnter:
		return tao.KeyNamed{Key: tao.NamedKeyEnter}, true
	case GDKKeyKPF1:
		return tao.KeyNamed{Key: tao.NamedKeyF1}, true
	case GDKKeyKPF2:
		return tao.KeyNamed{Key: tao.NamedKeyF2}, true
	case GDKKeyKPF3:
		return tao.KeyNamed{Key: tao.NamedKeyF3}, true
	case GDKKeyKPF4:
		return tao.KeyNamed{Key: tao.NamedKeyF4}, true
	case GDKKeyKPHome:
		return tao.KeyNamed{Key: tao.NamedKeyHome}, true
	case GDKKeyKPInsert:
		return tao.KeyNamed{Key: tao.NamedKeyInsert}, true
	case GDKKeyKPLeft:
		return tao.KeyNamed{Key: tao.NamedKeyArrowLeft}, true
	case GDKKeyKPPageDown:
		return tao.KeyNamed{Key: tao.NamedKeyPageDown}, true
	case GDKKeyKPPageUp:
		return tao.KeyNamed{Key: tao.NamedKeyPageUp}, true
	case GDKKeyKPRight:
		return tao.KeyNamed{Key: tao.NamedKeyArrowRight}, true
	case GDKKeyKPTab:
		return tao.KeyNamed{Key: tao.NamedKeyTab}, true
	case GDKKeyKPUp:
		return tao.KeyNamed{Key: tao.NamedKeyArrowUp}, true
	// JIS
	case GDKKeyZenkaku_Hankaku:
		return tao.KeyNamed{Key: tao.NamedKeyZenkakuHankaku}, true
	case GDKKeyHiragana_Katakana:
		return tao.KeyNamed{Key: tao.NamedKeyHiraganaKatakana}, true
	case GDKKeyHenkan:
		return tao.KeyNamed{Key: tao.NamedKeyConvert}, true
	case GDKKeyMuhenkan:
		return tao.KeyNamed{Key: tao.NamedKeyNonConvert}, true
	default:
		return nil, false
	}
}

// RawKeyToLocation translates raw_key_to_location.
func RawKeyToLocation(raw RawKey) tao.KeyLocation {
	switch raw {
	case GDKKeyControlL, GDKKeyShiftL, GDKKeyAltL, GDKKeySuperL, GDKKeyMetaL:
		return tao.KeyLocationLeft
	case GDKKeyControlR, GDKKeyShiftR, GDKKeyAltR, GDKKeySuperR, GDKKeyMetaR:
		return tao.KeyLocationRight
	case GDKKeyKP0, GDKKeyKP1, GDKKeyKP2, GDKKeyKP3, GDKKeyKP4,
		GDKKeyKP5, GDKKeyKP6, GDKKeyKP7, GDKKeyKP8, GDKKeyKP9,
		GDKKeyKPAdd, GDKKeyKPBegin, GDKKeyKPDecimal, GDKKeyKPDelete,
		GDKKeyKPDivide, GDKKeyKPDown, GDKKeyKPEnd, GDKKeyKPEnter,
		GDKKeyKPEqual, GDKKeyKPF1, GDKKeyKPF2, GDKKeyKPF3, GDKKeyKPF4,
		GDKKeyKPHome, GDKKeyKPInsert, GDKKeyKPLeft, GDKKeyKPMultiply,
		GDKKeyKPPageDown, GDKKeyKPPageUp, GDKKeyKPRight, GDKKeyKPSeparator,
		GDKKeyKPSpace, GDKKeyKPSubtract, GDKKeyKPTab, GDKKeyKPUp:
		return tao.KeyLocationNumpad
	default:
		return tao.KeyLocationStandard
	}
}

var modifierMap = []struct {
	key tao.Key
	mod tao.ModifiersState
}{
	{tao.KeyNamed{Key: tao.NamedKeyShift}, tao.ModifiersStateShift},
	{tao.KeyNamed{Key: tao.NamedKeyAlt}, tao.ModifiersStateAlt},
	{tao.KeyNamed{Key: tao.NamedKeyControl}, tao.ModifiersStateControl},
	{tao.KeyNamed{Key: tao.NamedKeySuper}, tao.ModifiersStateSuper},
}

func keyvalToKey(keyval RawKey, scancode uint16, unicode rune) tao.Key {
	if k, ok := RawKeyToKey(keyval); ok {
		return k
	}
	if unicode != 0 && unicode >= ' ' && unicode != 0x7f {
		return tao.KeyCharacter{Text: insertOrGetKeyStr(string(unicode))}
	}
	return tao.KeyUnidentified{Native: tao.NativeKeyCodeGtk{Code: scancode}}
}

// GetModifiers translates get_modifiers.
func GetModifiers(key EventKey) tao.ModifiersState {
	scancode := key.HardwareKeycode()
	keyval := key.Keyval()
	unicode := gdkKeySys.GdkKeyvalToUnicode(keyval)
	keyFromCode := keyvalToKey(keyval, scancode, unicode)
	var result tao.ModifiersState
	for _, entry := range modifierMap {
		if keyFromCode.Equal(entry.key) {
			result |= entry.mod
		}
	}
	return result
}

// MakeKeyEvent translates make_key_event.
func MakeKeyEvent(
	key EventKey,
	isRepeat bool,
	keyOverride *tao.KeyCode,
	state tao.ElementState,
) (tao.KeyEvent, bool) {
	scancode := key.HardwareKeycode()
	// Preserves upstream variable naming and behavior verbatim:
	// keyvalWithoutModifiers is actually the event's keyval (with modifiers),
	// and keyvalWithModifiers is actually the group-0/level-0 keyval (without modifiers).
	keyvalWithoutModifiers := key.Keyval()
	keyvalWithModifiers := keyvalWithoutModifiers
	if resolved, ok := hardwareKeycodeToKeyval(scancode); ok {
		keyvalWithModifiers = resolved
	}
	textWithoutModifiers := gdkKeySys.GdkKeyvalToUnicode(keyvalWithModifiers)
	textWithModifiers := gdkKeySys.GdkKeyvalToUnicode(keyvalWithoutModifiers)

	var physicalKey tao.KeyCode
	if keyOverride != nil {
		physicalKey = *keyOverride
	} else {
		physicalKey = KeyCodeFromScancode(uint32(scancode))
	}

	keyWithoutModifiers := keyvalToKey(keyvalWithModifiers, scancode, textWithoutModifiers)
	logicalKey := keyvalToKey(keyvalWithoutModifiers, scancode, textWithModifiers)

	if _, isUnid := keyWithoutModifiers.(tao.KeyUnidentified); isUnid {
		return tao.KeyEvent{}, false
	}

	location := RawKeyToLocation(keyvalWithModifiers)
	var textWithAllModifiers *string
	if textWithoutModifiers != 0 {
		interned := insertOrGetKeyStr(string(textWithoutModifiers))
		textWithAllModifiers = &interned
	}
	return tao.KeyEvent{
		Location:    location,
		LogicalKey:  logicalKey,
		PhysicalKey: physicalKey,
		Repeat:      isRepeat,
		State:       state,
		Text:        textWithAllModifiers,
		PlatformSpecific: KeyEventExtra{
			TextWithAllMods: textWithAllModifiers,
			KeyWithoutMods:  keyWithoutModifiers,
		},
	}, true
}

// hardwareKeycodeToKeyval translates hardware_keycode_to_keyval.
func hardwareKeycodeToKeyval(keycode uint16) (RawKey, bool) {
	keymap := gdkKeySys.GdkKeymapGetDefault()
	if keymap == 0 {
		return 0, false
	}
	keys, keyvals, ok := gdkKeySys.GdkKeymapGetEntriesForKeycode(keymap, uint32(keycode))
	if !ok || len(keys) == 0 || len(keyvals) == 0 {
		return 0, false
	}
	n := len(keys)
	if len(keyvals) < n {
		n = len(keyvals)
	}
	for i := 0; i < n; i++ {
		if keys[i].Group == 0 && keys[i].Level == 0 {
			return keyvals[i], true
		}
	}
	return 0, false
}
