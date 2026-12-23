// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/keyboard_layout.rs.
//
// Quirks matched verbatim from upstream:
// - keycodeToVkey maps KeyCodeKindShiftLeft -> VK_RSHIFT and
//   KeyCodeKindShiftRight -> VK_LSHIFT (lines 584-585).
// - prepareLayout probes ToUnicodeEx twice on negative length (dead key) with
//   the same key_state and no flag 4.
// - prepareLayout falls back to "/" for KeyCodeKindNumpadDivide when
//   !alt && !ctrl && ToUnicodeEx returns 0.
// - prepareLayout detects AltGr by comparing CONTROL|ALT against empty() on
//   Character keys and upgrades KeyCodeKindAltRight to KeyNamed{AltGraph} in a
//   second pass.

package windows

import (
	"sync"
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/tao"
)

// globalLayoutCache is LAYOUT_CACHE.
var (
	globalLayoutCacheMu sync.Mutex
	globalLayoutCache   = NewLayoutCache()
)

// GetAgnosticMods translates get_agnostic_mods.
func GetAgnosticMods() tao.ModifiersState {
	globalLayoutCacheMu.Lock()
	defer globalLayoutCacheMu.Unlock()
	return globalLayoutCache.GetAgnosticMods()
}

func keyPressed(vkey uint16) bool {
	return (uint16(kbdSys.GetKeyState(int32(vkey))) & (1 << 15)) == (1 << 15)
}

var numpadVkeys = [16]uint16{
	VK_NUMPAD0,
	VK_NUMPAD1,
	VK_NUMPAD2,
	VK_NUMPAD3,
	VK_NUMPAD4,
	VK_NUMPAD5,
	VK_NUMPAD6,
	VK_NUMPAD7,
	VK_NUMPAD8,
	VK_NUMPAD9,
	VK_MULTIPLY,
	VK_ADD,
	VK_SEPARATOR,
	VK_SUBTRACT,
	VK_DECIMAL,
	VK_DIVIDE,
}

var numpadKeycodes = map[tao.KeyCode]bool{
	tao.NewKeyCode(tao.KeyCodeKindNumpad0):        true,
	tao.NewKeyCode(tao.KeyCodeKindNumpad1):        true,
	tao.NewKeyCode(tao.KeyCodeKindNumpad2):        true,
	tao.NewKeyCode(tao.KeyCodeKindNumpad3):        true,
	tao.NewKeyCode(tao.KeyCodeKindNumpad4):        true,
	tao.NewKeyCode(tao.KeyCodeKindNumpad5):        true,
	tao.NewKeyCode(tao.KeyCodeKindNumpad6):        true,
	tao.NewKeyCode(tao.KeyCodeKindNumpad7):        true,
	tao.NewKeyCode(tao.KeyCodeKindNumpad8):        true,
	tao.NewKeyCode(tao.KeyCodeKindNumpad9):        true,
	tao.NewKeyCode(tao.KeyCodeKindNumpadMultiply): true,
	tao.NewKeyCode(tao.KeyCodeKindNumpadAdd):      true,
	tao.NewKeyCode(tao.KeyCodeKindNumpadComma):    true,
	tao.NewKeyCode(tao.KeyCodeKindNumpadSubtract): true,
	tao.NewKeyCode(tao.KeyCodeKindNumpadDecimal):  true,
	tao.NewKeyCode(tao.KeyCodeKindNumpadDivide):   true,
}

// WindowsModifiers is the WindowsModifiers bitflags type.
type WindowsModifiers uint8

// WindowsModifiers bits in exact upstream order.
const (
	WinModShift    WindowsModifiers = 1 << 0
	WinModControl  WindowsModifiers = 1 << 1
	WinModAlt      WindowsModifiers = 1 << 2
	WinModCapsLock WindowsModifiers = 1 << 3
	WinModFlagsEnd WindowsModifiers = 1 << 4
)

// Contains reports whether every bit of other is set.
func (m WindowsModifiers) Contains(other WindowsModifiers) bool { return m&other == other }

// Intersects reports whether any bit of other is set.
func (m WindowsModifiers) Intersects(other WindowsModifiers) bool { return m&other != 0 }

// ActiveModifiers translates WindowsModifiers::active_modifiers.
func ActiveModifiers(keyState *[256]byte) WindowsModifiers {
	shift := keyState[VK_SHIFT]&0x80 != 0
	lshift := keyState[VK_LSHIFT]&0x80 != 0
	rshift := keyState[VK_RSHIFT]&0x80 != 0

	control := keyState[VK_CONTROL]&0x80 != 0
	lcontrol := keyState[VK_LCONTROL]&0x80 != 0
	rcontrol := keyState[VK_RCONTROL]&0x80 != 0

	alt := keyState[VK_MENU]&0x80 != 0
	lalt := keyState[VK_LMENU]&0x80 != 0
	ralt := keyState[VK_RMENU]&0x80 != 0

	caps := keyState[VK_CAPITAL]&0x01 != 0

	var result WindowsModifiers
	if shift || lshift || rshift {
		result |= WinModShift
	}
	if control || lcontrol || rcontrol {
		result |= WinModControl
	}
	if alt || lalt || ralt {
		result |= WinModAlt
	}
	if caps {
		result |= WinModCapsLock
	}
	return result
}

// ApplyToKbdState translates WindowsModifiers::apply_to_kbd_state.
func (m WindowsModifiers) ApplyToKbdState(keyState *[256]byte) {
	if m.Intersects(WinModShift) {
		keyState[VK_SHIFT] |= 0x80
	} else {
		keyState[VK_SHIFT] &^= 0x80
		keyState[VK_LSHIFT] &^= 0x80
		keyState[VK_RSHIFT] &^= 0x80
	}
	if m.Intersects(WinModControl) {
		keyState[VK_CONTROL] |= 0x80
	} else {
		keyState[VK_CONTROL] &^= 0x80
		keyState[VK_LCONTROL] &^= 0x80
		keyState[VK_RCONTROL] &^= 0x80
	}
	if m.Intersects(WinModAlt) {
		keyState[VK_MENU] |= 0x80
	} else {
		keyState[VK_MENU] &^= 0x80
		keyState[VK_LMENU] &^= 0x80
		keyState[VK_RMENU] &^= 0x80
	}
	if m.Intersects(WinModCapsLock) {
		keyState[VK_CAPITAL] |= 0x01
	} else {
		keyState[VK_CAPITAL] &^= 0x01
	}
}

// RemoveOnlyCtrl translates WindowsModifiers::remove_only_ctrl.
func (m WindowsModifiers) RemoveOnlyCtrl() WindowsModifiers {
	if !m.Contains(WinModAlt) {
		m &^= WinModControl
	}
	return m
}

// Layout is tao::platform_impl::windows::keyboard_layout::Layout.
type Layout struct {
	HKL            HKL
	NumlockOnKeys  map[uint16]tao.Key
	NumlockOffKeys map[uint16]tao.Key
	Keys           map[WindowsModifiers]map[tao.KeyCode]tao.Key
	HasAltGraph    bool
}

// GetKey translates Layout::get_key.
func (l *Layout) GetKey(
	mods WindowsModifiers,
	numLockOn bool,
	vkey uint16,
	scancode ExScancode,
	keycode tao.KeyCode,
) tao.Key {
	nativeCode := tao.NativeKeyCodeWindows{Code: scancode}

	unknownAlt := vkey == VK_MENU
	if !unknownAlt {
		keyFromVkey := vkeyToNonCharKey(vkey, nativeCode, l.HKL, l.HasAltGraph)
		if _, isUnid := keyFromVkey.(tao.KeyUnidentified); !isUnid {
			return keyFromVkey
		}
	}
	if numLockOn {
		if key, ok := l.NumlockOnKeys[vkey]; ok {
			return key
		}
	} else if key, ok := l.NumlockOffKeys[vkey]; ok {
		return key
	}
	if keys, ok := l.Keys[mods]; ok {
		if key, ok := keys[keycode]; ok {
			return key
		}
	}
	return tao.KeyUnidentified{Native: nativeCode}
}

// LayoutCache caches prepared layouts keyed by HKL.
type LayoutCache struct {
	Layouts map[HKL]*Layout
	Strings map[string]string
}

// NewLayoutCache constructs an empty LayoutCache.
func NewLayoutCache() *LayoutCache {
	return &LayoutCache{
		Layouts: make(map[HKL]*Layout),
		Strings: make(map[string]string),
	}
}

// Clear drops all cached layouts and interned strings (e.g. on layout reset).
func (c *LayoutCache) Clear() {
	clear(c.Layouts)
	clear(c.Strings)
}

// GetCurrentLayout translates LayoutCache::get_current_layout.
func (c *LayoutCache) GetCurrentLayout() (HKL, *Layout) {
	localeID := kbdSys.GetKeyboardLayout(0)
	if layout, ok := c.Layouts[localeID]; ok {
		return localeID, layout
	}
	layout := c.PrepareLayout(localeID)
	c.Layouts[localeID] = layout
	return localeID, layout
}

// GetAgnosticMods translates LayoutCache::get_agnostic_mods.
func (c *LayoutCache) GetAgnosticMods() tao.ModifiersState {
	_, layout := c.GetCurrentLayout()
	filterOutAltGr := layout.HasAltGraph && keyPressed(VK_RMENU)
	var mods tao.ModifiersState
	mods.Set(tao.ModifiersStateShift, keyPressed(VK_SHIFT))
	mods.Set(tao.ModifiersStateControl, keyPressed(VK_CONTROL) && !filterOutAltGr)
	mods.Set(tao.ModifiersStateAlt, keyPressed(VK_MENU) && !filterOutAltGr)
	mods.Set(tao.ModifiersStateSuper, keyPressed(VK_LWIN) || keyPressed(VK_RWIN))
	return mods
}

// PrepareLayout translates LayoutCache::prepare_layout.
func (c *LayoutCache) PrepareLayout(localeID HKL) *Layout {
	layout := &Layout{
		HKL:            localeID,
		NumlockOnKeys:  make(map[uint16]tao.Key, len(numpadVkeys)),
		NumlockOffKeys: make(map[uint16]tao.Key, len(numpadKeycodes)),
		Keys:           make(map[WindowsModifiers]map[tao.KeyCode]tao.Key, WinModFlagsEnd),
	}

	var keyState [256]byte

	for vk := uint16(0); vk < 256; vk++ {
		scancode := kbdSys.MapVirtualKeyEx(uint32(vk), MAPVK_VK_TO_VSC_EX, localeID)
		if scancode == 0 {
			continue
		}
		keycode := KeyCodeFromScancode(scancode)
		if !isNumpadSpecific(vk) && numpadKeycodes[keycode] {
			nativeCode := tao.NativeKeyCodeWindows{Code: uint16(scancode)}
			mapVkey := keycodeToVkey(keycode, localeID)
			if mapVkey == 0 {
				continue
			}
			mapValue := vkeyToNonCharKey(vk, nativeCode, localeID, false)
			if _, isUnid := mapValue.(tao.KeyUnidentified); isUnid {
				continue
			}
			layout.NumlockOffKeys[mapVkey] = mapValue
		}
	}

	for _, vk := range numpadVkeys {
		scancode := kbdSys.MapVirtualKeyEx(uint32(vk), MAPVK_VK_TO_VSC_EX, localeID)
		res := toUnicodeString(&keyState, vk, scancode, localeID)
		if res.kind == toUnicodeStr {
			s := getOrInsertStr(c.Strings, res.str)
			layout.NumlockOnKeys[vk] = tao.KeyCharacter{Text: s}
		}
	}

	for modBits := WindowsModifiers(0); modBits < WinModFlagsEnd; modBits++ {
		keysForMod := make(map[tao.KeyCode]tao.Key, 256)
		modBits.ApplyToKbdState(&keyState)

		for vk := uint16(0); vk < 256; vk++ {
			scancode := kbdSys.MapVirtualKeyEx(uint32(vk), MAPVK_VK_TO_VSC_EX, localeID)
			if scancode == 0 {
				continue
			}
			nativeCode := tao.NativeKeyCodeWindows{Code: uint16(scancode)}
			keyCode := KeyCodeFromScancode(scancode)
			preliminaryKey := vkeyToNonCharKey(vk, nativeCode, localeID, false)
			if _, isUnid := preliminaryKey.(tao.KeyUnidentified); !isUnid {
				keysForMod[keyCode] = preliminaryKey
				continue
			}

			res := toUnicodeString(&keyState, vk, scancode, localeID)
			var key tao.Key
			switch res.kind {
			case toUnicodeStr:
				s := getOrInsertStr(c.Strings, res.str)
				key = tao.KeyCharacter{Text: s}
			case toUnicodeDead:
				key = tao.KeyDead{Char: res.deadChar}
			default:
				hasAlt := modBits.Contains(WinModAlt)
				hasCtrl := modBits.Contains(WinModControl)
				if !hasAlt && !hasCtrl && keyCode.Kind() == tao.KeyCodeKindNumpadDivide {
					key = tao.KeyCharacter{Text: "/"}
				} else {
					key = preliminaryKey
				}
			}

			const ctrlAlt = WinModControl | WinModAlt
			if !layout.HasAltGraph && modBits == ctrlAlt {
				if simpleKeys, ok := layout.Keys[0]; ok {
					if noAltGr, ok := simpleKeys[keyCode].(tao.KeyCharacter); ok {
						if ch, ok := key.(tao.KeyCharacter); ok {
							layout.HasAltGraph = ch.Text != noAltGr.Text
						}
					}
				}
			}
			keysForMod[keyCode] = key
		}
		layout.Keys[modBits] = keysForMod
	}

	// Second pass: replace AltRight with AltGraph if the layout has AltGr.
	if layout.HasAltGraph {
		altRight := tao.NewKeyCode(tao.KeyCodeKindAltRight)
		for modBits := WindowsModifiers(0); modBits < WinModFlagsEnd; modBits++ {
			if keys, ok := layout.Keys[modBits]; ok {
				if _, exists := keys[altRight]; exists {
					keys[altRight] = tao.KeyNamed{Key: tao.NamedKeyAltGraph}
				}
			}
		}
	}

	return layout
}

type toUnicodeKind uint8

const (
	toUnicodeNone toUnicodeKind = iota
	toUnicodeStr
	toUnicodeDead
)

type toUnicodeResult struct {
	kind     toUnicodeKind
	str      string
	deadChar *rune
}

func decodeWideStrict(wide []uint16) (string, bool) {
	for i := 0; i < len(wide); i++ {
		u := wide[i]
		if u >= 0xD800 && u <= 0xDBFF {
			if i+1 >= len(wide) || wide[i+1] < 0xDC00 || wide[i+1] > 0xDFFF {
				return "", false
			}
			i++
		} else if u >= 0xDC00 && u <= 0xDFFF {
			return "", false
		}
	}
	return string(utf16.Decode(wide)), true
}

func toUnicodeString(keyState *[256]byte, vkey uint16, scancode uint32, localeID HKL) toUnicodeResult {
	var labelWide [8]uint16
	wideLen := kbdSys.ToUnicodeEx(uint32(vkey), scancode, keyState, labelWide[:], 0, localeID)
	if wideLen < 0 {
		// If it's dead, run ToUnicodeEx again to consume the dead key.
		wideLen = kbdSys.ToUnicodeEx(uint32(vkey), scancode, keyState, labelWide[:], 0, localeID)
		if wideLen > 0 {
			if int(wideLen) > len(labelWide) {
				wideLen = int32(len(labelWide))
			}
			if s, ok := decodeWideStrict(labelWide[:wideLen]); ok {
				for _, r := range s {
					ch := r
					return toUnicodeResult{kind: toUnicodeDead, deadChar: &ch}
				}
			}
		}
		return toUnicodeResult{kind: toUnicodeDead}
	}
	if wideLen > 0 {
		if int(wideLen) > len(labelWide) {
			wideLen = int32(len(labelWide))
		}
		if s, ok := decodeWideStrict(labelWide[:wideLen]); ok {
			return toUnicodeResult{kind: toUnicodeStr, str: s}
		}
	}
	return toUnicodeResult{kind: toUnicodeNone}
}

// getOrInsertStr interns s in strings (matching get_or_insert_str without
// Rust's Box::leak).
func getOrInsertStr(strings map[string]string, s string) string {
	if existing, ok := strings[s]; ok {
		return existing
	}
	strings[s] = s
	return s
}

func isNumpadSpecific(vk uint16) bool {
	switch vk {
	case VK_NUMPAD0, VK_NUMPAD1, VK_NUMPAD2, VK_NUMPAD3, VK_NUMPAD4,
		VK_NUMPAD5, VK_NUMPAD6, VK_NUMPAD7, VK_NUMPAD8, VK_NUMPAD9,
		VK_ADD, VK_SUBTRACT, VK_DIVIDE, VK_DECIMAL, VK_SEPARATOR:
		return true
	default:
		return false
	}
}

func keycodeToVkey(keycode tao.KeyCode, hkl HKL) uint16 {
	langID := primaryLangID(hkl)
	isKorean := langID == LANG_KOREAN
	isJapanese := langID == LANG_JAPANESE

	switch keycode.Kind() {
	case tao.KeyCodeKindAltLeft:
		return VK_LMENU
	case tao.KeyCodeKindAltRight:
		return VK_RMENU
	case tao.KeyCodeKindBackspace:
		return VK_BACK
	case tao.KeyCodeKindCapsLock:
		return VK_CAPITAL
	case tao.KeyCodeKindContextMenu:
		return VK_APPS
	case tao.KeyCodeKindControlLeft:
		return VK_LCONTROL
	case tao.KeyCodeKindControlRight:
		return VK_RCONTROL
	case tao.KeyCodeKindEnter:
		return VK_RETURN
	case tao.KeyCodeKindSuperLeft:
		return VK_LWIN
	case tao.KeyCodeKindSuperRight:
		return VK_RWIN
	// Upstream quirk (keyboard_layout.rs:584-585): ShiftLeft and ShiftRight are swapped.
	case tao.KeyCodeKindShiftLeft:
		return VK_RSHIFT
	case tao.KeyCodeKindShiftRight:
		return VK_LSHIFT
	case tao.KeyCodeKindSpace:
		return VK_SPACE
	case tao.KeyCodeKindTab:
		return VK_TAB
	case tao.KeyCodeKindConvert:
		return VK_CONVERT
	case tao.KeyCodeKindKanaMode:
		return VK_KANA
	case tao.KeyCodeKindLang1:
		if isKorean {
			return VK_HANGUL
		}
		if isJapanese {
			return VK_KANA
		}
		return 0
	case tao.KeyCodeKindLang2:
		if isKorean {
			return VK_HANJA
		}
		return 0
	case tao.KeyCodeKindLang3:
		if isJapanese {
			return VK_OEM_FINISH
		}
		return 0
	case tao.KeyCodeKindNonConvert:
		return VK_NONCONVERT
	case tao.KeyCodeKindDelete:
		return VK_DELETE
	case tao.KeyCodeKindEnd:
		return VK_END
	case tao.KeyCodeKindHelp:
		return VK_HELP
	case tao.KeyCodeKindHome:
		return VK_HOME
	case tao.KeyCodeKindInsert:
		return VK_INSERT
	case tao.KeyCodeKindPageDown:
		return VK_NEXT
	case tao.KeyCodeKindPageUp:
		return VK_PRIOR
	case tao.KeyCodeKindArrowDown:
		return VK_DOWN
	case tao.KeyCodeKindArrowLeft:
		return VK_LEFT
	case tao.KeyCodeKindArrowRight:
		return VK_RIGHT
	case tao.KeyCodeKindArrowUp:
		return VK_UP
	case tao.KeyCodeKindNumLock:
		return VK_NUMLOCK
	case tao.KeyCodeKindNumpad0:
		return VK_NUMPAD0
	case tao.KeyCodeKindNumpad1:
		return VK_NUMPAD1
	case tao.KeyCodeKindNumpad2:
		return VK_NUMPAD2
	case tao.KeyCodeKindNumpad3:
		return VK_NUMPAD3
	case tao.KeyCodeKindNumpad4:
		return VK_NUMPAD4
	case tao.KeyCodeKindNumpad5:
		return VK_NUMPAD5
	case tao.KeyCodeKindNumpad6:
		return VK_NUMPAD6
	case tao.KeyCodeKindNumpad7:
		return VK_NUMPAD7
	case tao.KeyCodeKindNumpad8:
		return VK_NUMPAD8
	case tao.KeyCodeKindNumpad9:
		return VK_NUMPAD9
	case tao.KeyCodeKindNumpadAdd:
		return VK_ADD
	case tao.KeyCodeKindNumpadBackspace:
		return VK_BACK
	case tao.KeyCodeKindNumpadClear:
		return VK_CLEAR
	case tao.KeyCodeKindNumpadComma:
		return VK_SEPARATOR
	case tao.KeyCodeKindNumpadDecimal:
		return VK_DECIMAL
	case tao.KeyCodeKindNumpadDivide:
		return VK_DIVIDE
	case tao.KeyCodeKindNumpadEnter:
		return VK_RETURN
	case tao.KeyCodeKindNumpadMultiply:
		return VK_MULTIPLY
	case tao.KeyCodeKindNumpadSubtract:
		return VK_SUBTRACT
	case tao.KeyCodeKindEscape:
		return VK_ESCAPE
	case tao.KeyCodeKindPrintScreen:
		return VK_SNAPSHOT
	case tao.KeyCodeKindScrollLock:
		return VK_SCROLL
	case tao.KeyCodeKindPause:
		return VK_PAUSE
	case tao.KeyCodeKindBrowserBack:
		return VK_BROWSER_BACK
	case tao.KeyCodeKindBrowserFavorites:
		return VK_BROWSER_FAVORITES
	case tao.KeyCodeKindBrowserForward:
		return VK_BROWSER_FORWARD
	case tao.KeyCodeKindBrowserHome:
		return VK_BROWSER_HOME
	case tao.KeyCodeKindBrowserRefresh:
		return VK_BROWSER_REFRESH
	case tao.KeyCodeKindBrowserSearch:
		return VK_BROWSER_SEARCH
	case tao.KeyCodeKindBrowserStop:
		return VK_BROWSER_STOP
	case tao.KeyCodeKindLaunchApp1:
		return VK_LAUNCH_APP1
	case tao.KeyCodeKindLaunchApp2:
		return VK_LAUNCH_APP2
	case tao.KeyCodeKindLaunchMail:
		return VK_LAUNCH_MAIL
	case tao.KeyCodeKindMediaPlayPause:
		return VK_MEDIA_PLAY_PAUSE
	case tao.KeyCodeKindMediaSelect:
		return VK_LAUNCH_MEDIA_SELECT
	case tao.KeyCodeKindMediaStop:
		return VK_MEDIA_STOP
	case tao.KeyCodeKindMediaTrackNext:
		return VK_MEDIA_NEXT_TRACK
	case tao.KeyCodeKindMediaTrackPrevious:
		return VK_MEDIA_PREV_TRACK
	case tao.KeyCodeKindAudioVolumeDown:
		return VK_VOLUME_DOWN
	case tao.KeyCodeKindAudioVolumeMute:
		return VK_VOLUME_MUTE
	case tao.KeyCodeKindAudioVolumeUp:
		return VK_VOLUME_UP
	case tao.KeyCodeKindSelect:
		return VK_SELECT
	case tao.KeyCodeKindF1:
		return VK_F1
	case tao.KeyCodeKindF2:
		return VK_F2
	case tao.KeyCodeKindF3:
		return VK_F3
	case tao.KeyCodeKindF4:
		return VK_F4
	case tao.KeyCodeKindF5:
		return VK_F5
	case tao.KeyCodeKindF6:
		return VK_F6
	case tao.KeyCodeKindF7:
		return VK_F7
	case tao.KeyCodeKindF8:
		return VK_F8
	case tao.KeyCodeKindF9:
		return VK_F9
	case tao.KeyCodeKindF10:
		return VK_F10
	case tao.KeyCodeKindF11:
		return VK_F11
	case tao.KeyCodeKindF12:
		return VK_F12
	case tao.KeyCodeKindF13:
		return VK_F13
	case tao.KeyCodeKindF14:
		return VK_F14
	case tao.KeyCodeKindF15:
		return VK_F15
	case tao.KeyCodeKindF16:
		return VK_F16
	case tao.KeyCodeKindF17:
		return VK_F17
	case tao.KeyCodeKindF18:
		return VK_F18
	case tao.KeyCodeKindF19:
		return VK_F19
	case tao.KeyCodeKindF20:
		return VK_F20
	case tao.KeyCodeKindF21:
		return VK_F21
	case tao.KeyCodeKindF22:
		return VK_F22
	case tao.KeyCodeKindF23:
		return VK_F23
	case tao.KeyCodeKindF24:
		return VK_F24
	default:
		return 0
	}
}

func vkeyToNonCharKey(vkey uint16, nativeCode tao.NativeKeyCode, hkl HKL, hasAltGraph bool) tao.Key {
	langID := primaryLangID(hkl)
	isKorean := langID == LANG_KOREAN
	isJapanese := langID == LANG_JAPANESE

	switch vkey {
	case VK_LBUTTON, VK_RBUTTON, VK_MBUTTON, VK_XBUTTON1, VK_XBUTTON2:
		return tao.KeyUnidentified{Native: tao.NativeKeyCodeUnidentified{}}
	case VK_CANCEL:
		return tao.KeyUnidentified{Native: nativeCode}
	case VK_BACK:
		return tao.KeyNamed{Key: tao.NamedKeyBackspace}
	case VK_TAB:
		return tao.KeyNamed{Key: tao.NamedKeyTab}
	case VK_CLEAR:
		return tao.KeyNamed{Key: tao.NamedKeyClear}
	case VK_RETURN:
		return tao.KeyNamed{Key: tao.NamedKeyEnter}
	case VK_SHIFT, VK_LSHIFT, VK_RSHIFT:
		return tao.KeyNamed{Key: tao.NamedKeyShift}
	case VK_CONTROL, VK_LCONTROL, VK_RCONTROL:
		return tao.KeyNamed{Key: tao.NamedKeyControl}
	case VK_MENU, VK_LMENU:
		return tao.KeyNamed{Key: tao.NamedKeyAlt}
	case VK_RMENU:
		if hasAltGraph {
			return tao.KeyNamed{Key: tao.NamedKeyAltGraph}
		}
		return tao.KeyNamed{Key: tao.NamedKeyAlt}
	case VK_PAUSE:
		return tao.KeyNamed{Key: tao.NamedKeyPause}
	case VK_CAPITAL:
		return tao.KeyNamed{Key: tao.NamedKeyCapsLock}
	case VK_HANGUL: // same value as VK_KANA
		if isKorean {
			return tao.KeyNamed{Key: tao.NamedKeyHangulMode}
		}
		if isJapanese {
			return tao.KeyNamed{Key: tao.NamedKeyKanaMode}
		}
		return tao.KeyUnidentified{Native: nativeCode}
	case VK_JUNJA:
		return tao.KeyNamed{Key: tao.NamedKeyJunjaMode}
	case VK_FINAL:
		return tao.KeyNamed{Key: tao.NamedKeyFinalMode}
	case VK_HANJA: // same value as VK_KANJI
		if isKorean {
			return tao.KeyNamed{Key: tao.NamedKeyHanjaMode}
		}
		if isJapanese {
			return tao.KeyNamed{Key: tao.NamedKeyKanjiMode}
		}
		return tao.KeyUnidentified{Native: nativeCode}
	case VK_ESCAPE:
		return tao.KeyNamed{Key: tao.NamedKeyEscape}
	case VK_CONVERT:
		return tao.KeyNamed{Key: tao.NamedKeyConvert}
	case VK_NONCONVERT:
		return tao.KeyNamed{Key: tao.NamedKeyNonConvert}
	case VK_ACCEPT:
		return tao.KeyNamed{Key: tao.NamedKeyAccept}
	case VK_MODECHANGE:
		return tao.KeyNamed{Key: tao.NamedKeyModeChange}
	case VK_SPACE:
		return tao.KeyNamed{Key: tao.NamedKeySpace}
	case VK_PRIOR:
		return tao.KeyNamed{Key: tao.NamedKeyPageUp}
	case VK_NEXT:
		return tao.KeyNamed{Key: tao.NamedKeyPageDown}
	case VK_END:
		return tao.KeyNamed{Key: tao.NamedKeyEnd}
	case VK_HOME:
		return tao.KeyNamed{Key: tao.NamedKeyHome}
	case VK_LEFT:
		return tao.KeyNamed{Key: tao.NamedKeyArrowLeft}
	case VK_UP:
		return tao.KeyNamed{Key: tao.NamedKeyArrowUp}
	case VK_RIGHT:
		return tao.KeyNamed{Key: tao.NamedKeyArrowRight}
	case VK_DOWN:
		return tao.KeyNamed{Key: tao.NamedKeyArrowDown}
	case VK_SELECT:
		return tao.KeyNamed{Key: tao.NamedKeySelect}
	case VK_PRINT:
		return tao.KeyNamed{Key: tao.NamedKeyPrint}
	case VK_EXECUTE:
		return tao.KeyNamed{Key: tao.NamedKeyExecute}
	case VK_SNAPSHOT:
		return tao.KeyNamed{Key: tao.NamedKeyPrintScreen}
	case VK_INSERT:
		return tao.KeyNamed{Key: tao.NamedKeyInsert}
	case VK_DELETE:
		return tao.KeyNamed{Key: tao.NamedKeyDelete}
	case VK_HELP:
		return tao.KeyNamed{Key: tao.NamedKeyHelp}
	case VK_LWIN, VK_RWIN:
		return tao.KeyNamed{Key: tao.NamedKeySuper}
	case VK_APPS:
		return tao.KeyNamed{Key: tao.NamedKeyContextMenu}
	case VK_SLEEP:
		return tao.KeyNamed{Key: tao.NamedKeyStandby}
	case VK_F1:
		return tao.KeyNamed{Key: tao.NamedKeyF1}
	case VK_F2:
		return tao.KeyNamed{Key: tao.NamedKeyF2}
	case VK_F3:
		return tao.KeyNamed{Key: tao.NamedKeyF3}
	case VK_F4:
		return tao.KeyNamed{Key: tao.NamedKeyF4}
	case VK_F5:
		return tao.KeyNamed{Key: tao.NamedKeyF5}
	case VK_F6:
		return tao.KeyNamed{Key: tao.NamedKeyF6}
	case VK_F7:
		return tao.KeyNamed{Key: tao.NamedKeyF7}
	case VK_F8:
		return tao.KeyNamed{Key: tao.NamedKeyF8}
	case VK_F9:
		return tao.KeyNamed{Key: tao.NamedKeyF9}
	case VK_F10:
		return tao.KeyNamed{Key: tao.NamedKeyF10}
	case VK_F11:
		return tao.KeyNamed{Key: tao.NamedKeyF11}
	case VK_F12:
		return tao.KeyNamed{Key: tao.NamedKeyF12}
	case VK_F13:
		return tao.KeyNamed{Key: tao.NamedKeyF13}
	case VK_F14:
		return tao.KeyNamed{Key: tao.NamedKeyF14}
	case VK_F15:
		return tao.KeyNamed{Key: tao.NamedKeyF15}
	case VK_F16:
		return tao.KeyNamed{Key: tao.NamedKeyF16}
	case VK_F17:
		return tao.KeyNamed{Key: tao.NamedKeyF17}
	case VK_F18:
		return tao.KeyNamed{Key: tao.NamedKeyF18}
	case VK_F19:
		return tao.KeyNamed{Key: tao.NamedKeyF19}
	case VK_F20:
		return tao.KeyNamed{Key: tao.NamedKeyF20}
	case VK_F21:
		return tao.KeyNamed{Key: tao.NamedKeyF21}
	case VK_F22:
		return tao.KeyNamed{Key: tao.NamedKeyF22}
	case VK_F23:
		return tao.KeyNamed{Key: tao.NamedKeyF23}
	case VK_F24:
		return tao.KeyNamed{Key: tao.NamedKeyF24}
	case VK_NUMLOCK:
		return tao.KeyNamed{Key: tao.NamedKeyNumLock}
	case VK_SCROLL:
		return tao.KeyNamed{Key: tao.NamedKeyScrollLock}
	case VK_BROWSER_BACK:
		return tao.KeyNamed{Key: tao.NamedKeyBrowserBack}
	case VK_BROWSER_FORWARD:
		return tao.KeyNamed{Key: tao.NamedKeyBrowserForward}
	case VK_BROWSER_REFRESH:
		return tao.KeyNamed{Key: tao.NamedKeyBrowserRefresh}
	case VK_BROWSER_STOP:
		return tao.KeyNamed{Key: tao.NamedKeyBrowserStop}
	case VK_BROWSER_SEARCH:
		return tao.KeyNamed{Key: tao.NamedKeyBrowserSearch}
	case VK_BROWSER_FAVORITES:
		return tao.KeyNamed{Key: tao.NamedKeyBrowserFavorites}
	case VK_BROWSER_HOME:
		return tao.KeyNamed{Key: tao.NamedKeyBrowserHome}
	case VK_VOLUME_MUTE:
		return tao.KeyNamed{Key: tao.NamedKeyAudioVolumeMute}
	case VK_VOLUME_DOWN:
		return tao.KeyNamed{Key: tao.NamedKeyAudioVolumeDown}
	case VK_VOLUME_UP:
		return tao.KeyNamed{Key: tao.NamedKeyAudioVolumeUp}
	case VK_MEDIA_NEXT_TRACK:
		return tao.KeyNamed{Key: tao.NamedKeyMediaTrackNext}
	case VK_MEDIA_PREV_TRACK:
		return tao.KeyNamed{Key: tao.NamedKeyMediaTrackPrevious}
	case VK_MEDIA_STOP:
		return tao.KeyNamed{Key: tao.NamedKeyMediaStop}
	case VK_MEDIA_PLAY_PAUSE:
		return tao.KeyNamed{Key: tao.NamedKeyMediaPlayPause}
	case VK_LAUNCH_MAIL:
		return tao.KeyNamed{Key: tao.NamedKeyLaunchMail}
	case VK_LAUNCH_MEDIA_SELECT:
		return tao.KeyNamed{Key: tao.NamedKeyLaunchMediaPlayer}
	case VK_LAUNCH_APP1:
		return tao.KeyNamed{Key: tao.NamedKeyLaunchApplication1}
	case VK_LAUNCH_APP2:
		return tao.KeyNamed{Key: tao.NamedKeyLaunchApplication2}
	case VK_PROCESSKEY:
		return tao.KeyNamed{Key: tao.NamedKeyProcess}
	case VK_OEM_ATTN:
		return tao.KeyNamed{Key: tao.NamedKeyAttn}
	case VK_OEM_FINISH:
		if isJapanese {
			return tao.KeyNamed{Key: tao.NamedKeyKatakana}
		}
		return tao.KeyUnidentified{Native: nativeCode}
	case VK_OEM_COPY:
		return tao.KeyNamed{Key: tao.NamedKeyCopy}
	case VK_OEM_AUTO:
		return tao.KeyNamed{Key: tao.NamedKeyHankaku}
	case VK_OEM_ENLW:
		return tao.KeyNamed{Key: tao.NamedKeyZenkaku}
	case VK_OEM_BACKTAB:
		return tao.KeyNamed{Key: tao.NamedKeyRomaji}
	case VK_ATTN:
		return tao.KeyNamed{Key: tao.NamedKeyKanaMode}
	case VK_CRSEL:
		return tao.KeyNamed{Key: tao.NamedKeyCrSel}
	case VK_EXSEL:
		return tao.KeyNamed{Key: tao.NamedKeyExSel}
	case VK_EREOF:
		return tao.KeyNamed{Key: tao.NamedKeyEraseEof}
	case VK_PLAY:
		return tao.KeyNamed{Key: tao.NamedKeyPlay}
	case VK_ZOOM:
		return tao.KeyNamed{Key: tao.NamedKeyZoomToggle}
	case VK_OEM_CLEAR:
		return tao.KeyNamed{Key: tao.NamedKeyClear}
	default:
		return tao.KeyUnidentified{Native: nativeCode}
	}
}
