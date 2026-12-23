// Tests written for the Go translation of keyboard_layout.rs covering US,
// Korean 2-set, German, French and Japanese layout fixtures, all 16 modifier
// combinations, AltGr, dead keys, Hangul/Japanese keys, and numpad NumLock
// on/off.

package windows

import (
	"testing"
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/tao"
)

const (
	hklUS HKL = 0x0409
	hklDE HKL = 0x0407
	hklFR HKL = 0x040C
	hklJA HKL = 0x0411
	hklKO HKL = 0x0412
)

type layoutFixture struct {
	hkl         HKL
	vkToSC      map[uint16]uint32
	scToVK      map[uint32]uint16
	numpadChars map[uint16]string
	deadKeys    map[uint16]map[WindowsModifiers]rune
	chars       map[uint16]map[WindowsModifiers]string
}

func makeStandardVKMaps() (map[uint16]uint32, map[uint32]uint16) {
	vk2sc := map[uint16]uint32{
		'A': 0x1E, 'E': 0x12, 'Q': 0x10, 'X': 0x2D, 'Y': 0x15, 'Z': 0x2C,
		'2': 0x03, '7': 0x08, '8': 0x09, '9': 0x0A, '0': 0x0B,
		VK_OEM_1: 0x27, VK_OEM_3: 0x29, VK_OEM_4: 0x1A, VK_OEM_5: 0x2B,
		VK_OEM_6: 0x1B, VK_OEM_7: 0x28, VK_OEM_102: 0x56,
		VK_LSHIFT: 0x2A, VK_RSHIFT: 0x36,
		VK_LCONTROL: 0x1D, VK_RCONTROL: 0xE01D,
		VK_LMENU: 0x38, VK_RMENU: 0xE038,
		VK_RETURN: 0x1C, VK_SPACE: 0x39, VK_TAB: 0x0F, VK_BACK: 0x0E, VK_ESCAPE: 0x01,
		VK_CAPITAL: 0x3A, VK_NUMLOCK: 0xE045, VK_PAUSE: 0x45,
		VK_LEFT: 0x4B, VK_RIGHT: 0x4D, VK_UP: 0x48, VK_DOWN: 0x50,
		VK_HOME: 0x47, VK_END: 0x4F, VK_PRIOR: 0x49, VK_NEXT: 0x51,
		VK_INSERT: 0x52, VK_DELETE: 0x53, VK_CLEAR: 0x4C,
		VK_NUMPAD0: 0x52, VK_NUMPAD1: 0x4F, VK_NUMPAD2: 0x50, VK_NUMPAD3: 0x51,
		VK_NUMPAD4: 0x4B, VK_NUMPAD5: 0x4C, VK_NUMPAD6: 0x4D, VK_NUMPAD7: 0x47,
		VK_NUMPAD8: 0x48, VK_NUMPAD9: 0x49,
		VK_ADD: 0x4E, VK_SUBTRACT: 0x4A, VK_MULTIPLY: 0x37,
		VK_DIVIDE: 0xE035, VK_DECIMAL: 0x53, VK_SEPARATOR: 0x7E,
	}
	sc2vk := make(map[uint32]uint16, len(vk2sc))
	for vk, sc := range vk2sc {
		sc2vk[sc] = vk
	}
	// Extended nav keys report their own VK.
	for sc, vk := range map[uint32]uint16{
		0xE04B: VK_LEFT, 0xE04D: VK_RIGHT, 0xE048: VK_UP, 0xE050: VK_DOWN,
		0xE047: VK_HOME, 0xE04F: VK_END, 0xE049: VK_PRIOR, 0xE051: VK_NEXT,
		0xE052: VK_INSERT, 0xE053: VK_DELETE, 0xE01C: VK_RETURN,
		0xE038: VK_RMENU, 0xE01D: VK_RCONTROL,
	} {
		sc2vk[sc] = vk
	}
	return vk2sc, sc2vk
}

func fiveLayoutFixtures() map[HKL]*layoutFixture {
	usVK, usSC := makeStandardVKMaps()
	koVK, koSC := makeStandardVKMaps()
	koVK[VK_HANGUL] = 0xE0F2
	koVK[VK_HANJA] = 0xE0F1
	koSC[0xE0F2] = VK_HANGUL
	koSC[0xE0F1] = VK_HANJA

	jaVK, jaSC := makeStandardVKMaps()
	jaVK[VK_KANA] = 0x0072
	jaVK[VK_KANJI] = 0x0071
	jaVK[VK_CONVERT] = 0x0079
	jaVK[VK_NONCONVERT] = 0x007B
	jaVK[VK_OEM_FINISH] = 0x0070
	jaVK[VK_OEM_AUTO] = 0x0029
	jaSC[0x0072] = VK_KANA
	jaSC[0x0071] = VK_KANJI
	jaSC[0x0079] = VK_CONVERT
	jaSC[0x007B] = VK_NONCONVERT
	jaSC[0x0070] = VK_OEM_FINISH

	deVK, deSC := makeStandardVKMaps()
	frVK, frSC := makeStandardVKMaps()

	alpha := func(lo, hi string) map[WindowsModifiers]string {
		return map[WindowsModifiers]string{
			0:                            lo,
			WinModShift:                  hi,
			WinModCapsLock:               hi,
			WinModShift | WinModCapsLock: lo,
		}
	}

	return map[HKL]*layoutFixture{
		hklUS: {
			hkl:    hklUS,
			vkToSC: usVK,
			scToVK: usSC,
			numpadChars: map[uint16]string{
				VK_NUMPAD0: "0", VK_NUMPAD1: "1", VK_NUMPAD2: "2", VK_NUMPAD3: "3",
				VK_NUMPAD4: "4", VK_NUMPAD5: "5", VK_NUMPAD6: "6", VK_NUMPAD7: "7",
				VK_NUMPAD8: "8", VK_NUMPAD9: "9", VK_ADD: "+", VK_SUBTRACT: "-",
				VK_MULTIPLY: "*", VK_DECIMAL: ".", VK_SEPARATOR: ",",
				// VK_DIVIDE intentionally omitted to exercise "/" fallback!
			},
			chars: map[uint16]map[WindowsModifiers]string{
				'A': alpha("a", "A"),
				'Q': alpha("q", "Q"),
				'E': alpha("e", "E"),
				'Y': alpha("y", "Y"),
				'Z': alpha("z", "Z"),
				'X': alpha("x", "X"),
			},
		},
		hklKO: {
			hkl:    hklKO,
			vkToSC: koVK,
			scToVK: koSC,
			numpadChars: map[uint16]string{
				VK_DECIMAL: ".", VK_NUMPAD1: "1",
			},
			chars: map[uint16]map[WindowsModifiers]string{
				'A': alpha("ㅁ", "ㅁ"),
				'Q': alpha("ㅂ", "ㅃ"),
				'E': alpha("ㄷ", "ㄸ"),
			},
		},
		hklDE: {
			hkl:    hklDE,
			vkToSC: deVK,
			scToVK: deSC,
			numpadChars: map[uint16]string{
				VK_DECIMAL: ",", VK_NUMPAD5: "5",
			},
			deadKeys: map[uint16]map[WindowsModifiers]rune{
				VK_OEM_3: {0: '^'},
			},
			chars: map[uint16]map[WindowsModifiers]string{
				'Q': {0: "q", WinModShift: "Q", WinModCapsLock: "Q", WinModShift | WinModCapsLock: "q", WinModControl | WinModAlt: "@"},
				'E': {0: "e", WinModShift: "E", WinModCapsLock: "E", WinModControl | WinModAlt: "€"},
				'Y': alpha("z", "Z"),
				'Z': alpha("y", "Y"),
				'X': alpha("x", "X"),
			},
		},
		hklFR: {
			hkl:    hklFR,
			vkToSC: frVK,
			scToVK: frSC,
			numpadChars: map[uint16]string{
				VK_DECIMAL: ",", VK_NUMPAD0: "0",
			},
			deadKeys: map[uint16]map[WindowsModifiers]rune{
				VK_OEM_4: {0: '^', WinModShift: '¨'},
			},
			chars: map[uint16]map[WindowsModifiers]string{
				'A': alpha("q", "Q"),
				'Q': alpha("a", "A"),
				'E': {0: "e", WinModShift: "E", WinModCapsLock: "E", WinModControl | WinModAlt: "€"},
				'2': {0: "é", WinModShift: "2", WinModControl | WinModAlt: "~"},
			},
		},
		hklJA: {
			hkl:    hklJA,
			vkToSC: jaVK,
			scToVK: jaSC,
			numpadChars: map[uint16]string{
				VK_DECIMAL: ".", VK_NUMPAD9: "9",
			},
			chars: map[uint16]map[WindowsModifiers]string{
				'A': alpha("a", "A"),
				'Q': alpha("q", "Q"),
			},
		},
	}
}

func installMultiLayoutStub(t *testing.T, fixtures map[HKL]*layoutFixture, initial HKL) *stubKbdSys {
	t.Helper()
	var deadArmed rune
	s := &stubKbdSys{hkl: initial}
	s.vkToScancode = make(map[HKL]map[uint16]uint32, len(fixtures))
	s.scancodeToVK = make(map[HKL]map[uint32]uint16, len(fixtures))
	for hkl, fx := range fixtures {
		s.vkToScancode[hkl] = fx.vkToSC
		s.scancodeToVK[hkl] = fx.scToVK
	}
	s.toUnicode = func(vkey, _ uint32, state *[256]byte, buf []uint16, _ uint32, hkl HKL) int32 {
		fx := fixtures[hkl]
		if fx == nil {
			return 0
		}
		vk := uint16(vkey)
		mods := ActiveModifiers(state)
		if deadArmed != 0 {
			ch := deadArmed
			deadArmed = 0
			enc := utf16.Encode([]rune{ch})
			return int32(copy(buf, enc))
		}
		if dm, ok := fx.deadKeys[vk]; ok {
			if ch, ok := dm[mods]; ok {
				deadArmed = ch
				return -1
			}
		}
		if ch, ok := fx.numpadChars[vk]; ok && mods == 0 {
			enc := utf16.Encode([]rune(ch))
			return int32(copy(buf, enc))
		}
		if cm, ok := fx.chars[vk]; ok {
			if str, ok := cm[mods]; ok {
				enc := utf16.Encode([]rune(str))
				return int32(copy(buf, enc))
			}
		}
		return 0
	}
	return installStubKbd(t, s)
}

func TestWindowsModifiers(t *testing.T) {
	var state [256]byte
	for m := WindowsModifiers(0); m < WinModFlagsEnd; m++ {
		m.ApplyToKbdState(&state)
		got := ActiveModifiers(&state)
		if got != m {
			t.Fatalf("mod %d roundtrip got %d", m, got)
		}
	}
	// RemoveOnlyCtrl strips Control only when Alt is absent.
	if (WinModControl | WinModShift).RemoveOnlyCtrl() != WinModShift {
		t.Fatal("RemoveOnlyCtrl should strip Control without Alt")
	}
	if (WinModControl | WinModAlt).RemoveOnlyCtrl() != (WinModControl | WinModAlt) {
		t.Fatal("RemoveOnlyCtrl must preserve Control with Alt (AltGr)")
	}
}

func TestPrepareLayoutFiveLayouts(t *testing.T) {
	fixtures := fiveLayoutFixtures()
	stub := installMultiLayoutStub(t, fixtures, hklUS)
	cache := NewLayoutCache()

	// Verify all 5 layouts across all 16 modifier combos.
	for _, hkl := range []HKL{hklUS, hklKO, hklDE, hklFR, hklJA} {
		stub.hkl = hkl
		gotHKL, layout := cache.GetCurrentLayout()
		if gotHKL != hkl || layout == nil {
			t.Fatalf("GetCurrentLayout(%#x) failed", hkl)
		}
		if len(layout.Keys) != int(WinModFlagsEnd) {
			t.Fatalf("hkl=%#x: expected 16 modifier tables, got %d", hkl, len(layout.Keys))
		}
		// Cached lookup hits same pointer.
		_, layout2 := cache.GetCurrentLayout()
		if layout2 != layout {
			t.Fatalf("hkl=%#x: expected cached layout pointer", hkl)
		}
	}
	if len(stub.toUnicodeArgs) == 0 {
		t.Fatal("expected ToUnicodeEx calls during PrepareLayout")
	}
	for i, arg := range stub.toUnicodeArgs {
		if arg.flags != 0 {
			t.Fatalf("ToUnicodeEx call[%d] flags = %d, want 0 (arg=%+v)", i, arg.flags, arg)
		}
		if arg.hkl == 0 || arg.vkey == 0 {
			t.Fatalf("ToUnicodeEx call[%d] unexpected zero hkl/vkey: %+v", i, arg)
		}
	}

	// AltGr detection and second-pass AltRight -> AltGraph upgrade.
	if cache.Layouts[hklUS].HasAltGraph || cache.Layouts[hklKO].HasAltGraph || cache.Layouts[hklJA].HasAltGraph {
		t.Fatal("US/KO/JA must not have AltGr")
	}
	if !cache.Layouts[hklDE].HasAltGraph || !cache.Layouts[hklFR].HasAltGraph {
		t.Fatal("DE/FR must detect AltGr")
	}
	altRight := tao.NewKeyCode(tao.KeyCodeKindAltRight)
	wantAltGr := tao.KeyNamed{Key: tao.NamedKeyAltGraph}
	if !cache.Layouts[hklDE].Keys[0][altRight].Equal(wantAltGr) {
		t.Fatalf("DE AltRight = %v, want AltGraph", cache.Layouts[hklDE].Keys[0][altRight])
	}
	if !cache.Layouts[hklDE].GetKey(0, false, VK_RMENU, 0xE038, altRight).Equal(wantAltGr) {
		t.Fatal("DE GetKey(VK_RMENU) should return AltGraph")
	}
	wantAlt := tao.KeyNamed{Key: tao.NamedKeyAlt}
	if !cache.Layouts[hklUS].GetKey(0, false, VK_RMENU, 0xE038, altRight).Equal(wantAlt) {
		t.Fatal("US GetKey(VK_RMENU) should return Alt")
	}

	// Dead keys on DE and FR.
	deOem3 := cache.Layouts[hklDE].GetKey(0, false, VK_OEM_3, 0x29, tao.NewKeyCode(tao.KeyCodeKindBackquote))
	caret := '^'
	if !deOem3.Equal(tao.KeyDead{Char: &caret}) {
		t.Fatalf("DE OEM_3 = %v, want Dead('^')", deOem3)
	}
	diaeresis := '¨'
	frShiftOem4 := cache.Layouts[hklFR].GetKey(WinModShift, false, VK_OEM_4, 0x1A, tao.NewKeyCode(tao.KeyCodeKindBracketLeft))
	if !frShiftOem4.Equal(tao.KeyDead{Char: &diaeresis}) {
		t.Fatalf("FR Shift+OEM_4 = %v, want Dead('¨')", frShiftOem4)
	}

	// Numpad NumLock on vs off & "/" fallback on NumpadDivide.
	if got := cache.Layouts[hklUS].GetKey(0, true, VK_DECIMAL, 0x53, tao.NewKeyCode(tao.KeyCodeKindNumpadDecimal)); !got.Equal(tao.KeyCharacter{Text: "."}) {
		t.Fatalf("US numpad decimal ON = %v, want '.'", got)
	}
	if got := cache.Layouts[hklDE].GetKey(0, true, VK_DECIMAL, 0x53, tao.NewKeyCode(tao.KeyCodeKindNumpadDecimal)); !got.Equal(tao.KeyCharacter{Text: ","}) {
		t.Fatalf("DE numpad decimal ON = %v, want ','", got)
	}
	if got := cache.Layouts[hklUS].GetKey(0, false, VK_DECIMAL, 0x53, tao.NewKeyCode(tao.KeyCodeKindNumpadDecimal)); !got.Equal(tao.KeyNamed{Key: tao.NamedKeyDelete}) {
		t.Fatalf("US numpad decimal OFF = %v, want Delete", got)
	}
	if got := cache.Layouts[hklUS].GetKey(0, false, VK_DIVIDE, 0xE035, tao.NewKeyCode(tao.KeyCodeKindNumpadDivide)); !got.Equal(tao.KeyCharacter{Text: "/"}) {
		t.Fatalf("US NumpadDivide fallback = %v, want '/'", got)
	}

	// Hangul vs Japanese disambiguation on shared VK constants.
	if got := cache.Layouts[hklKO].GetKey(0, false, VK_HANGUL, 0xE0F2, tao.NewKeyCode(tao.KeyCodeKindLang1)); !got.Equal(tao.KeyNamed{Key: tao.NamedKeyHangulMode}) {
		t.Fatalf("KO VK_HANGUL = %v", got)
	}
	if got := cache.Layouts[hklKO].GetKey(0, false, VK_HANJA, 0xE0F1, tao.NewKeyCode(tao.KeyCodeKindLang2)); !got.Equal(tao.KeyNamed{Key: tao.NamedKeyHanjaMode}) {
		t.Fatalf("KO VK_HANJA = %v", got)
	}
	if got := cache.Layouts[hklJA].GetKey(0, false, VK_KANA, 0x0072, tao.NewKeyCode(tao.KeyCodeKindLang1)); !got.Equal(tao.KeyNamed{Key: tao.NamedKeyKanaMode}) {
		t.Fatalf("JA VK_KANA = %v", got)
	}
	if got := cache.Layouts[hklJA].GetKey(0, false, VK_KANJI, 0x0071, tao.NewKeyCode(tao.KeyCodeKindLang2)); !got.Equal(tao.KeyNamed{Key: tao.NamedKeyKanjiMode}) {
		t.Fatalf("JA VK_KANJI = %v", got)
	}
	if got := cache.Layouts[hklJA].GetKey(0, false, VK_OEM_FINISH, 0x0070, tao.NewKeyCode(tao.KeyCodeKindKanaMode)); !got.Equal(tao.KeyNamed{Key: tao.NamedKeyKatakana}) {
		t.Fatalf("JA VK_OEM_FINISH = %v, want Katakana", got)
	}
	if _, isUnid := vkeyToNonCharKey(VK_OEM_FINISH, tao.NativeKeyCodeWindows{Code: 0x70}, hklUS, false).(tao.KeyUnidentified); !isUnid {
		t.Fatal("non-JA VK_OEM_FINISH must be Unidentified")
	}

	// Upstream quirk: ShiftLeft <-> VK_RSHIFT, ShiftRight <-> VK_LSHIFT.
	if keycodeToVkey(tao.NewKeyCode(tao.KeyCodeKindShiftLeft), hklUS) != VK_RSHIFT {
		t.Fatal("upstream quirk: ShiftLeft maps to VK_RSHIFT in keycodeToVkey")
	}
	if keycodeToVkey(tao.NewKeyCode(tao.KeyCodeKindShiftRight), hklUS) != VK_LSHIFT {
		t.Fatal("upstream quirk: ShiftRight maps to VK_LSHIFT in keycodeToVkey")
	}

	// GetAgnosticMods filters out AltGr on DE.
	stub.hkl = hklDE
	stub.keyState[VK_CONTROL] = -32768
	stub.keyState[VK_MENU] = -32768
	stub.keyState[VK_RMENU] = -32768
	stub.keyState[VK_SHIFT] = -32768
	mods := cache.GetAgnosticMods()
	if !mods.ShiftKey() || mods.ControlKey() || mods.AltKey() || mods.SuperKey() {
		t.Fatalf("DE AltGr GetAgnosticMods = %#x, want only Shift", mods)
	}
	stub.hkl = hklUS
	modsUS := GetAgnosticMods()
	if !modsUS.ShiftKey() || !modsUS.ControlKey() || !modsUS.AltKey() {
		t.Fatalf("US GetAgnosticMods = %#x, want Shift|Ctrl|Alt", modsUS)
	}

	// Cache Clear removes entries.
	cache.Clear()
	if len(cache.Layouts) != 0 || len(cache.Strings) != 0 {
		t.Fatal("Clear did not empty cache")
	}
}
