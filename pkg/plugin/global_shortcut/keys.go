package global_shortcut

import (
	"strconv"
	"strings"
)

// keyMapping describes one shortcut key. The accepted names, macOS virtual key codes
// and Windows virtual-key codes follow global-hotkey (parse_key, key_to_scancode and
// key_to_vk), which Tauri's global-shortcut plugin uses.
type keyMapping struct {
	name string
	// mac is the macOS virtual key code, or -1 when Carbon cannot register the key.
	mac int32
	// winVK is the Windows virtual-key code, or 0 when RegisterHotKey cannot use it.
	winVK uint32
	// macMedia is the NX_KEYTYPE for macOS media keys, or 0.
	macMedia uint32
}

const (
	noMac int32 = -1

	vkCancel = 0x03

	nxKeyTypePlay     = 16
	nxKeyTypeNext     = 17
	nxKeyTypePrevious = 18
	nxKeyTypeFast     = 19
	nxKeyTypeRewind   = 20
)

type keyDef struct {
	aliases []string // lower-case accepted spellings; the first is not special
	key     keyMapping
}

func defKey(name string, mac int32, winVK uint32, aliases ...string) keyDef {
	return keyDef{aliases: aliases, key: keyMapping{name: name, mac: mac, winVK: winVK}}
}

// macFunctionKeyCodes are the macOS virtual key codes of F1..F20 (F21 and up have none).
var macFunctionKeyCodes = [...]int32{
	0x7A, 0x78, 0x63, 0x76, 0x60, 0x61, 0x62, 0x64, 0x65, 0x6D, // F1-F10
	0x67, 0x6F, 0x69, 0x6B, 0x71, 0x6A, 0x40, 0x4F, 0x50, 0x5A, // F11-F20
}

// macNumpadDigitCodes are the macOS virtual key codes of Numpad0..Numpad9.
var macNumpadDigitCodes = [10]int32{0x52, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58, 0x59, 0x5B, 0x5C}

func keyDefs() []keyDef {
	defs := []keyDef{
		// Letters.
		defKey("A", 0x00, 0x41, "a", "keya"), defKey("S", 0x01, 0x53, "s", "keys"),
		defKey("D", 0x02, 0x44, "d", "keyd"), defKey("F", 0x03, 0x46, "f", "keyf"),
		defKey("H", 0x04, 0x48, "h", "keyh"), defKey("G", 0x05, 0x47, "g", "keyg"),
		defKey("Z", 0x06, 0x5A, "z", "keyz"), defKey("X", 0x07, 0x58, "x", "keyx"),
		defKey("C", 0x08, 0x43, "c", "keyc"), defKey("V", 0x09, 0x56, "v", "keyv"),
		defKey("B", 0x0B, 0x42, "b", "keyb"), defKey("Q", 0x0C, 0x51, "q", "keyq"),
		defKey("W", 0x0D, 0x57, "w", "keyw"), defKey("E", 0x0E, 0x45, "e", "keye"),
		defKey("R", 0x0F, 0x52, "r", "keyr"), defKey("Y", 0x10, 0x59, "y", "keyy"),
		defKey("T", 0x11, 0x54, "t", "keyt"), defKey("O", 0x1F, 0x4F, "o", "keyo"),
		defKey("U", 0x20, 0x55, "u", "keyu"), defKey("I", 0x22, 0x49, "i", "keyi"),
		defKey("P", 0x23, 0x50, "p", "keyp"), defKey("L", 0x25, 0x4C, "l", "keyl"),
		defKey("J", 0x26, 0x4A, "j", "keyj"), defKey("K", 0x28, 0x4B, "k", "keyk"),
		defKey("N", 0x2D, 0x4E, "n", "keyn"), defKey("M", 0x2E, 0x4D, "m", "keym"),
		// Digits.
		defKey("1", 0x12, 0x31, "1", "digit1"), defKey("2", 0x13, 0x32, "2", "digit2"),
		defKey("3", 0x14, 0x33, "3", "digit3"), defKey("4", 0x15, 0x34, "4", "digit4"),
		defKey("5", 0x17, 0x35, "5", "digit5"), defKey("6", 0x16, 0x36, "6", "digit6"),
		defKey("7", 0x1A, 0x37, "7", "digit7"), defKey("8", 0x1C, 0x38, "8", "digit8"),
		defKey("9", 0x19, 0x39, "9", "digit9"), defKey("0", 0x1D, 0x30, "0", "digit0"),
		// Punctuation.
		defKey("Equal", 0x18, 0xBB, "=", "equal", "+", "plus"),
		defKey("Minus", 0x1B, 0xBD, "-", "minus"),
		defKey("BracketRight", 0x1E, 0xDD, "]", "bracketright"),
		defKey("BracketLeft", 0x21, 0xDB, "[", "bracketleft"),
		defKey("Quote", 0x27, 0xDE, "'", "quote"),
		defKey("Semicolon", 0x29, 0xBA, ";", "semicolon"),
		defKey("Backslash", 0x2A, 0xDC, "\\", "backslash"),
		defKey("Comma", 0x2B, 0xBC, ",", "comma"),
		defKey("Slash", 0x2C, 0xBF, "/", "slash"),
		defKey("Period", 0x2F, 0xBE, ".", "period"),
		defKey("Backquote", 0x32, 0xC0, "`", "backquote"),
		defKey("IntlBackslash", 0x0A, 0xE2, "intlbackslash"),
		defKey("IntlRo", 0x5E, 0xE2, "intlro"),
		defKey("IntlYen", 0x5D, 0xDC, "intlyen"),
		// Editing and navigation.
		defKey("Enter", 0x24, 0x0D, "enter", "return"),
		defKey("Tab", 0x30, 0x09, "tab"),
		defKey("Space", 0x31, 0x20, "space"),
		defKey("Backspace", 0x33, 0x08, "backspace"),
		defKey("Escape", 0x35, 0x1B, "escape", "esc"),
		defKey("CapsLock", 0x39, 0x14, "capslock"),
		defKey("ContextMenu", noMac, 0x5D, "contextmenu"),
		defKey("Convert", noMac, 0x1C, "convert"),
		defKey("NonConvert", noMac, 0x1D, "nonconvert"),
		defKey("KanaMode", noMac, 0x15, "kanamode"),
		defKey("Lang1", 0x68, 0, "lang1"),
		defKey("Lang2", 0x66, 0, "lang2"),
		defKey("Delete", 0x75, 0x2E, "delete", "del"),
		defKey("Insert", 0x72, 0x2D, "insert"),
		defKey("Help", 0x72, 0x2F, "help"),
		defKey("Home", 0x73, 0x24, "home"),
		defKey("End", 0x77, 0x23, "end"),
		defKey("PageUp", 0x74, 0x21, "pageup"),
		defKey("PageDown", 0x79, 0x22, "pagedown"),
		defKey("ArrowLeft", 0x7B, 0x25, "arrowleft", "left"),
		defKey("ArrowRight", 0x7C, 0x27, "arrowright", "right"),
		defKey("ArrowDown", 0x7D, 0x28, "arrowdown", "down"),
		defKey("ArrowUp", 0x7E, 0x26, "arrowup", "up"),
		defKey("PrintScreen", 0x46, 0x2C, "printscreen"),
		defKey("ScrollLock", noMac, 0x91, "scrolllock"),
		defKey("Pause", noMac, 0x13, "pause", "pausebreak"),
		// Numpad.
		defKey("NumLock", 0x47, 0x90, "numlock"),
		defKey("NumpadAdd", 0x45, 0x6B, "numpadadd", "numadd", "numpadplus", "numplus"),
		defKey("NumpadClear", noMac, 0x0C, "numpadclear", "numclear"),
		defKey("NumpadComma", 0x5F, 0x6C, "numpadcomma"),
		defKey("NumpadDecimal", 0x41, 0x6E, "numpaddecimal", "numdecimal"),
		defKey("NumpadDivide", 0x4B, 0x6F, "numpaddivide", "numdivide"),
		defKey("NumpadEnter", 0x4C, 0x0D, "numpadenter", "numenter"),
		defKey("NumpadEqual", 0x51, 0x92, "numpadequal", "numequal"),
		defKey("NumpadMultiply", 0x43, 0x6A, "numpadmultiply", "nummultiply"),
		defKey("NumpadSubtract", 0x4E, 0x6D, "numpadsubtract", "numsubtract"),
		// Browser and launch keys (Windows only).
		defKey("BrowserBack", noMac, 0xA6, "browserback"),
		defKey("BrowserForward", noMac, 0xA7, "browserforward"),
		defKey("BrowserRefresh", noMac, 0xA8, "browserrefresh"),
		defKey("BrowserStop", noMac, 0xA9, "browserstop"),
		defKey("BrowserSearch", noMac, 0xAA, "browsersearch"),
		defKey("BrowserFavorites", noMac, 0xAB, "browserfavorites"),
		defKey("BrowserHome", noMac, 0xAC, "browserhome"),
		defKey("LaunchMail", noMac, 0xB4, "launchmail"),
		defKey("MediaSelect", noMac, 0xB5, "mediaselect", "launchmediaplayer"),
		defKey("LaunchApp1", noMac, 0xB6, "launchapp1", "launchapplication1", "mycomputer"),
		defKey("LaunchApp2", noMac, 0xB7, "launchapp2", "launchapplication2", "calculator"),
		defKey("Sleep", noMac, 0x5F, "sleep"),
		// Volume keys: Carbon key codes on macOS.
		defKey("AudioVolumeUp", 0x48, 0xAF, "audiovolumeup", "volumeup"),
		defKey("AudioVolumeDown", 0x49, 0xAE, "audiovolumedown", "volumedown"),
		defKey("AudioVolumeMute", 0x4A, 0xAD, "audiovolumemute", "volumemute"),
		// Media keys.
		defKey("MediaPlay", noMac, 0xFA, "mediaplay"),
		defKey("MediaPause", noMac, 0x13, "mediapause"),
		defKey("MediaStop", noMac, 0xB2, "mediastop"),
		media("MediaPlayPause", 0xB3, nxKeyTypePlay, "mediaplaypause"),
		media("MediaTrackNext", 0xB0, nxKeyTypeNext, "mediatracknext"),
		media("MediaTrackPrevious", 0xB1, nxKeyTypePrevious, "mediatrackprevious", "mediatrackprev"),
		media("MediaFastForward", 0, nxKeyTypeFast, "mediafastforward"),
		media("MediaRewind", 0, nxKeyTypeRewind, "mediarewind"),
	}
	for n := 1; n <= 24; n++ {
		mac := noMac
		if n <= len(macFunctionKeyCodes) {
			mac = macFunctionKeyCodes[n-1]
		}
		name := "F" + strconv.Itoa(n)
		defs = append(defs, defKey(name, mac, uint32(0x70+n-1), strings.ToLower(name)))
	}
	for n := 0; n <= 9; n++ {
		d := strconv.Itoa(n)
		defs = append(defs, defKey("Numpad"+d, macNumpadDigitCodes[n], uint32(0x60+n), "numpad"+d, "num"+d))
	}
	return defs
}

func media(name string, winVK, nx uint32, aliases ...string) keyDef {
	return keyDef{aliases: aliases, key: keyMapping{name: name, mac: noMac, winVK: winVK, macMedia: nx}}
}

var keyTable = func() map[string]keyMapping {
	table := make(map[string]keyMapping)
	for _, def := range keyDefs() {
		for _, alias := range def.aliases {
			if _, dup := table[alias]; dup {
				panic("global_shortcut: duplicate key alias " + alias)
			}
			table[alias] = def.key
		}
	}
	return table
}()

// lookupKey resolves a shortcut key token (case-insensitive) to its mapping.
func lookupKey(token string) (keyMapping, bool) {
	m, ok := keyTable[strings.ToLower(strings.TrimSpace(token))]
	return m, ok
}

// NSEvent modifier flag bits used to match media-key events.
const (
	nsEventModifierShift   = 1 << 17
	nsEventModifierControl = 1 << 18
	nsEventModifierOption  = 1 << 19
	nsEventModifierCommand = 1 << 20
)

// decodeMediaKeyEvent unpacks the data1 field of a macOS system-defined
// (NX_SUBTYPE_AUX_CONTROL_BUTTONS) event: the NX_KEYTYPE in the high 16 bits, the
// key state in bits 8-15 (0xA = down) and the repeat flag in bit 0, as global-hotkey
// reads it.
func decodeMediaKeyEvent(data1 int64) (nxKeyType uint32, pressed, repeat bool) {
	nxKeyType = uint32((data1 & 0xFFFF0000) >> 16)
	flags := data1 & 0xFFFF
	return nxKeyType, (flags&0xFF00)>>8 == 0xA, flags&1 != 0
}

// modifiersFromNSEventFlags converts NSEvent.modifierFlags into Modifiers.
func modifiersFromNSEventFlags(flags uint64) Modifiers {
	var mods Modifiers
	if flags&nsEventModifierShift != 0 {
		mods |= ModShift
	}
	if flags&nsEventModifierControl != 0 {
		mods |= ModControl
	}
	if flags&nsEventModifierOption != 0 {
		mods |= ModAlt
	}
	if flags&nsEventModifierCommand != 0 {
		mods |= ModSuper
	}
	return mods
}
