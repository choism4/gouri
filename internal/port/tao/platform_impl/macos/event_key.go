// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/event.rs (key helpers
// only; EventWrapper and EventProxy belong to M2).
//
// Ownership:
// - keyStrings caches interned strings in a Go map guarded by keyStringsMu
//   (no Box::leak needed; ClearKeyStrings resets it in tests).
// - inputSource returned by TISCopyCurrentKeyboardLayoutInputSource is owned
//   by GetModifierlessChar and released via defer CFRelease on every exit path
//   after the null check.

package macos

import (
	"log/slog"
	"sync"
	"unicode/utf16"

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

// KeyEventExtra implements tao.PlatformKeyEventExtra for macOS.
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

// GetModifierlessChar translates get_modifierless_char.
func GetModifierlessChar(scancode uint16) tao.Key {
	inputSource := macKeySys.TISCopyCurrentKeyboardLayoutInputSource()
	if inputSource == 0 {
		slog.Error("tao: `TISCopyCurrentKeyboardLayoutInputSource` returned null ptr")
		return tao.KeyUnidentified{Native: tao.NativeKeyCodeMacOS{Code: scancode}}
	}
	defer macKeySys.CFRelease(inputSource)

	layoutData := macKeySys.TISGetInputSourcePropertyUnicodeKeyLayoutData(inputSource)
	if layoutData == 0 {
		slog.Error("tao: `TISGetInputSourceProperty` returned null ptr")
		return tao.KeyUnidentified{Native: tao.NativeKeyCodeMacOS{Code: scancode}}
	}
	layout := macKeySys.CFDataGetBytePtr(layoutData)
	keyboardType := macKeySys.LMGetKbdType()

	var buf [16]uint16
	var deadKeys uint32
	actualLen, status := macKeySys.UCKeyTranslate(
		layout,
		scancode,
		kUCKeyActionDisplay,
		0,
		uint32(keyboardType),
		kUCKeyTranslateNoDeadKeysBit,
		&deadKeys,
		buf[:],
	)
	if status != 0 {
		slog.Error("tao: `UCKeyTranslate` returned non-zero status", "status", status)
		return tao.KeyUnidentified{Native: tao.NativeKeyCodeMacOS{Code: scancode}}
	}
	if actualLen == 0 {
		slog.Error("tao: `UCKeyTranslate` succeeded with 0 length")
		return tao.KeyUnidentified{Native: tao.NativeKeyCodeMacOS{Code: scancode}}
	}
	if actualLen > len(buf) {
		actualLen = len(buf)
	}
	chars := string(utf16.Decode(buf[:actualLen]))
	return tao.KeyCharacter{Text: insertOrGetKeyStr(chars)}
}

func getLogicalKeyChar(nsEvent KeyEventSource, modifierlessChars string) tao.Key {
	s := nsEvent.CharactersIgnoringModifiers()
	if s == "" {
		// Probably a dead key.
		for _, r := range modifierlessChars {
			ch := r
			return tao.KeyDead{Char: &ch}
		}
		return tao.KeyDead{}
	}
	return tao.KeyCharacter{Text: insertOrGetKeyStr(s)}
}

// CreateKeyEvent translates create_key_event.
func CreateKeyEvent(
	nsEvent KeyEventSource,
	isPress bool,
	isRepeat bool,
	inIME bool,
	keyOverride *tao.KeyCode,
) tao.KeyEvent {
	state := tao.ElementStateReleased
	if isPress {
		state = tao.ElementStatePressed
	}

	scancode := GetScancode(nsEvent)
	var physicalKey tao.KeyCode
	if keyOverride != nil {
		physicalKey = *keyOverride
	} else {
		physicalKey = KeyCodeFromScancode(uint32(scancode))
	}

	var textWithAllModifiers *string
	if keyOverride == nil {
		chars := nsEvent.Characters()
		if chars != "" {
			if physicalKey.Kind() == tao.KeyCodeKindUnidentified {
				physicalKey = ExtraFunctionKeyToCode(scancode, chars)
			}
			interned := insertOrGetKeyStr(chars)
			textWithAllModifiers = &interned
		}
	}

	keyFromCode := CodeToKey(physicalKey, scancode)
	var logicalKey, keyWithoutModifiers tao.Key
	if _, isUnid := keyFromCode.(tao.KeyUnidentified); !isUnid {
		logicalKey = keyFromCode
		keyWithoutModifiers = keyFromCode
	} else {
		keyWithoutModifiers = GetModifierlessChar(scancode)

		flags := nsEvent.ModifierFlags()
		hasAlt := flags.Contains(NSEventModifierFlagOption)
		hasCtrl := flags.Contains(NSEventModifierFlagControl)
		if hasAlt || hasCtrl || textWithAllModifiers == nil || !isPress {
			modifierlessChars := ""
			if ch, ok := keyWithoutModifiers.(tao.KeyCharacter); ok {
				modifierlessChars = ch.Text
			}
			logicalKey = getLogicalKeyChar(nsEvent, modifierlessChars)
		} else {
			logicalKey = tao.KeyCharacter{Text: *textWithAllModifiers}
		}
	}

	var text *string
	if !inIME && isPress {
		if s, ok := logicalKey.ToText(); ok {
			cp := s
			text = &cp
		}
	}

	return tao.KeyEvent{
		Location:    codeToLocation(physicalKey),
		LogicalKey:  logicalKey,
		PhysicalKey: physicalKey,
		Repeat:      isRepeat,
		State:       state,
		Text:        text,
		PlatformSpecific: KeyEventExtra{
			TextWithAllMods: textWithAllModifiers,
			KeyWithoutMods:  keyWithoutModifiers,
		},
	}
}

// CodeToKey translates code_to_key.
func CodeToKey(code tao.KeyCode, scancode uint16) tao.Key {
	switch code.Kind() {
	case tao.KeyCodeKindEnter:
		return tao.KeyNamed{Key: tao.NamedKeyEnter}
	case tao.KeyCodeKindTab:
		return tao.KeyNamed{Key: tao.NamedKeyTab}
	case tao.KeyCodeKindSpace:
		return tao.KeyNamed{Key: tao.NamedKeySpace}
	case tao.KeyCodeKindBackspace:
		return tao.KeyNamed{Key: tao.NamedKeyBackspace}
	case tao.KeyCodeKindEscape:
		return tao.KeyNamed{Key: tao.NamedKeyEscape}
	case tao.KeyCodeKindSuperRight, tao.KeyCodeKindSuperLeft:
		return tao.KeyNamed{Key: tao.NamedKeySuper}
	case tao.KeyCodeKindShiftLeft, tao.KeyCodeKindShiftRight:
		return tao.KeyNamed{Key: tao.NamedKeyShift}
	case tao.KeyCodeKindAltLeft, tao.KeyCodeKindAltRight:
		return tao.KeyNamed{Key: tao.NamedKeyAlt}
	case tao.KeyCodeKindControlLeft, tao.KeyCodeKindControlRight:
		return tao.KeyNamed{Key: tao.NamedKeyControl}
	case tao.KeyCodeKindNumLock:
		return tao.KeyNamed{Key: tao.NamedKeyNumLock}
	case tao.KeyCodeKindAudioVolumeUp:
		return tao.KeyNamed{Key: tao.NamedKeyAudioVolumeUp}
	case tao.KeyCodeKindAudioVolumeDown:
		return tao.KeyNamed{Key: tao.NamedKeyAudioVolumeDown}
	case tao.KeyCodeKindNumpadEnter:
		return tao.KeyNamed{Key: tao.NamedKeyEnter}
	case tao.KeyCodeKindF1:
		return tao.KeyNamed{Key: tao.NamedKeyF1}
	case tao.KeyCodeKindF2:
		return tao.KeyNamed{Key: tao.NamedKeyF2}
	case tao.KeyCodeKindF3:
		return tao.KeyNamed{Key: tao.NamedKeyF3}
	case tao.KeyCodeKindF4:
		return tao.KeyNamed{Key: tao.NamedKeyF4}
	case tao.KeyCodeKindF5:
		return tao.KeyNamed{Key: tao.NamedKeyF5}
	case tao.KeyCodeKindF6:
		return tao.KeyNamed{Key: tao.NamedKeyF6}
	case tao.KeyCodeKindF7:
		return tao.KeyNamed{Key: tao.NamedKeyF7}
	case tao.KeyCodeKindF8:
		return tao.KeyNamed{Key: tao.NamedKeyF8}
	case tao.KeyCodeKindF9:
		return tao.KeyNamed{Key: tao.NamedKeyF9}
	case tao.KeyCodeKindF10:
		return tao.KeyNamed{Key: tao.NamedKeyF10}
	case tao.KeyCodeKindF11:
		return tao.KeyNamed{Key: tao.NamedKeyF11}
	case tao.KeyCodeKindF12:
		return tao.KeyNamed{Key: tao.NamedKeyF12}
	case tao.KeyCodeKindF13:
		return tao.KeyNamed{Key: tao.NamedKeyF13}
	case tao.KeyCodeKindF14:
		return tao.KeyNamed{Key: tao.NamedKeyF14}
	case tao.KeyCodeKindF15:
		return tao.KeyNamed{Key: tao.NamedKeyF15}
	case tao.KeyCodeKindF16:
		return tao.KeyNamed{Key: tao.NamedKeyF16}
	case tao.KeyCodeKindF17:
		return tao.KeyNamed{Key: tao.NamedKeyF17}
	case tao.KeyCodeKindF18:
		return tao.KeyNamed{Key: tao.NamedKeyF18}
	case tao.KeyCodeKindF19:
		return tao.KeyNamed{Key: tao.NamedKeyF19}
	case tao.KeyCodeKindF20:
		return tao.KeyNamed{Key: tao.NamedKeyF20}
	case tao.KeyCodeKindInsert:
		return tao.KeyNamed{Key: tao.NamedKeyInsert}
	case tao.KeyCodeKindHome:
		return tao.KeyNamed{Key: tao.NamedKeyHome}
	case tao.KeyCodeKindPageUp:
		return tao.KeyNamed{Key: tao.NamedKeyPageUp}
	case tao.KeyCodeKindDelete:
		return tao.KeyNamed{Key: tao.NamedKeyDelete}
	case tao.KeyCodeKindEnd:
		return tao.KeyNamed{Key: tao.NamedKeyEnd}
	case tao.KeyCodeKindPageDown:
		return tao.KeyNamed{Key: tao.NamedKeyPageDown}
	case tao.KeyCodeKindArrowLeft:
		return tao.KeyNamed{Key: tao.NamedKeyArrowLeft}
	case tao.KeyCodeKindArrowRight:
		return tao.KeyNamed{Key: tao.NamedKeyArrowRight}
	case tao.KeyCodeKindArrowDown:
		return tao.KeyNamed{Key: tao.NamedKeyArrowDown}
	case tao.KeyCodeKindArrowUp:
		return tao.KeyNamed{Key: tao.NamedKeyArrowUp}
	default:
		return tao.KeyUnidentified{Native: tao.NativeKeyCodeMacOS{Code: scancode}}
	}
}

func codeToLocation(code tao.KeyCode) tao.KeyLocation {
	switch code.Kind() {
	case tao.KeyCodeKindSuperRight, tao.KeyCodeKindShiftRight, tao.KeyCodeKindAltRight, tao.KeyCodeKindControlRight:
		return tao.KeyLocationRight
	case tao.KeyCodeKindSuperLeft, tao.KeyCodeKindShiftLeft, tao.KeyCodeKindAltLeft, tao.KeyCodeKindControlLeft:
		return tao.KeyLocationLeft
	case tao.KeyCodeKindNumLock, tao.KeyCodeKindNumpadDecimal, tao.KeyCodeKindNumpadMultiply,
		tao.KeyCodeKindNumpadAdd, tao.KeyCodeKindNumpadDivide, tao.KeyCodeKindNumpadEnter,
		tao.KeyCodeKindNumpadSubtract, tao.KeyCodeKindNumpadEqual,
		tao.KeyCodeKindNumpad0, tao.KeyCodeKindNumpad1, tao.KeyCodeKindNumpad2,
		tao.KeyCodeKindNumpad3, tao.KeyCodeKindNumpad4, tao.KeyCodeKindNumpad5,
		tao.KeyCodeKindNumpad6, tao.KeyCodeKindNumpad7, tao.KeyCodeKindNumpad8,
		tao.KeyCodeKindNumpad9:
		return tao.KeyLocationNumpad
	default:
		return tao.KeyLocationStandard
	}
}

// ExtraFunctionKeyToCode translates extra_function_key_to_code.
func ExtraFunctionKeyToCode(scancode uint16, s string) tao.KeyCode {
	if s == "" {
		return tao.NewKeyCodeUnidentified(tao.NativeKeyCodeMacOS{Code: scancode})
	}
	encoded := utf16.Encode([]rune(s))
	if len(encoded) == 0 {
		return tao.NewKeyCodeUnidentified(tao.NativeKeyCodeMacOS{Code: scancode})
	}
	switch encoded[0] {
	case 0xf718:
		return tao.NewKeyCode(tao.KeyCodeKindF21)
	case 0xf719:
		return tao.NewKeyCode(tao.KeyCodeKindF22)
	case 0xf71a:
		return tao.NewKeyCode(tao.KeyCodeKindF23)
	case 0xf71b:
		return tao.NewKeyCode(tao.KeyCodeKindF24)
	default:
		return tao.NewKeyCodeUnidentified(tao.NativeKeyCodeMacOS{Code: scancode})
	}
}

// EventMods translates event_mods.
func EventMods(event KeyEventSource) tao.ModifiersState {
	flags := event.ModifierFlags()
	var m tao.ModifiersState
	m.Set(tao.ModifiersStateShift, flags.Contains(NSEventModifierFlagShift))
	m.Set(tao.ModifiersStateControl, flags.Contains(NSEventModifierFlagControl))
	m.Set(tao.ModifiersStateAlt, flags.Contains(NSEventModifierFlagOption))
	m.Set(tao.ModifiersStateSuper, flags.Contains(NSEventModifierFlagCommand))
	return m
}

// GetScancode translates get_scancode.
func GetScancode(event KeyEventSource) uint16 {
	return event.KeyCode()
}
