// Differential tests against compiled unmodified tao 0.37.3
// src/platform_impl/macos/{keycode,event}.rs.

package macos

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/tao"
)

type fakeNSEvent struct {
	keyCode uint16
	chars   string
	charsIg string
	flags   NSEventModifierFlags
}

func (e fakeNSEvent) KeyCode() uint16                     { return e.keyCode }
func (e fakeNSEvent) Characters() string                  { return e.chars }
func (e fakeNSEvent) CharactersIgnoringModifiers() string { return e.charsIg }
func (e fakeNSEvent) ModifierFlags() NSEventModifierFlags { return e.flags }

type fakeMacKeySys struct {
	inputNull    bool
	dataNull     bool
	kbdType      uint8
	translateRC  int32
	translate    []uint16
	releases     int
	lastLayout   uintptr
	lastVK       uint16
	lastAction   uint16
	lastMods     uint32
	lastKbdType  uint32
	lastOpts     uint32
	lastDeadIn   uint32
	lastOutLen   int
	sawDeadState bool
}

func installFakeMacKeySys(t *testing.T, f *fakeMacKeySys) *fakeMacKeySys {
	t.Helper()
	old := macKeySys
	macKeySys = f
	ClearKeyStrings()
	t.Cleanup(func() {
		macKeySys = old
		ClearKeyStrings()
	})
	return f
}

func (f *fakeMacKeySys) TISCopyCurrentKeyboardLayoutInputSource() uintptr {
	if f.inputNull {
		return 0
	}
	return 0x101
}
func (f *fakeMacKeySys) TISGetInputSourcePropertyUnicodeKeyLayoutData(uintptr) uintptr {
	if f.dataNull {
		return 0
	}
	return 0x202
}
func (f *fakeMacKeySys) CFDataGetBytePtr(p uintptr) uintptr { return p }
func (f *fakeMacKeySys) CFRelease(p uintptr) {
	if p != 0 {
		f.releases++
	}
}
func (f *fakeMacKeySys) LMGetKbdType() uint8 { return f.kbdType }
func (f *fakeMacKeySys) UCKeyTranslate(layout uintptr, vk uint16, action uint16, mods uint32, kbdType uint32, opts uint32, deadKeyState *uint32, out []uint16) (int, int32) {
	f.lastLayout = layout
	f.lastVK = vk
	f.lastAction = action
	f.lastMods = mods
	f.lastKbdType = kbdType
	f.lastOpts = opts
	f.lastOutLen = len(out)
	if deadKeyState != nil {
		f.sawDeadState = true
		f.lastDeadIn = *deadKeyState
		*deadKeyState = 0xDEAD // prove next call starts from 0, not previous output
	}
	if f.translateRC != 0 {
		return 0, f.translateRC
	}
	n := copy(out, f.translate)
	return n, 0
}

func oracleKeyCodeName(k tao.KeyCode) string {
	if k.Kind() == tao.KeyCodeKindUnidentified {
		switch n := k.Native().(type) {
		case tao.NativeKeyCodeMacOS:
			return fmt.Sprintf("Unidentified:MacOS(%d)", n.Code)
		default:
			return "Unidentified:Unidentified"
		}
	}
	return k.String()
}

func oracleKeyName(k tao.Key) string {
	switch v := k.(type) {
	case tao.KeyCharacter:
		return fmt.Sprintf("Char(%q)", v.Text)
	case tao.KeyUnidentified:
		if m, ok := v.Native.(tao.NativeKeyCodeMacOS); ok {
			return fmt.Sprintf("Unidentified:MacOS(%d)", m.Code)
		}
		return "Unidentified:Unidentified"
	case tao.KeyDead:
		if v.Char == nil {
			return "Dead(None)"
		}
		return fmt.Sprintf("Dead(%q)", *v.Char)
	case tao.KeyNamed:
		return "Named:" + v.String()
	default:
		return fmt.Sprintf("Unknown(%T)", k)
	}
}

func oracleLocationName(l tao.KeyLocation) string {
	switch l {
	case tao.KeyLocationStandard:
		return "Standard"
	case tao.KeyLocationLeft:
		return "Left"
	case tao.KeyLocationRight:
		return "Right"
	case tao.KeyLocationNumpad:
		return "Numpad"
	default:
		return "Unknown"
	}
}

func oracleStateName(s tao.ElementState) string {
	if s == tao.ElementStatePressed {
		return "Pressed"
	}
	return "Released"
}

func oracleOptString(p *string) string {
	if p == nil {
		return "None"
	}
	return fmt.Sprintf("Some(%q)", *p)
}

func rustFlagsToNS(fl uint32) NSEventModifierFlags {
	var out NSEventModifierFlags
	if fl&1 != 0 {
		out |= NSEventModifierFlagShift
	}
	if fl&2 != 0 {
		out |= NSEventModifierFlagControl
	}
	if fl&4 != 0 {
		out |= NSEventModifierFlagOption
	}
	if fl&8 != 0 {
		out |= NSEventModifierFlagCommand
	}
	return out
}

func TestMacOSKeyboardMatchesCompiledUpstream(t *testing.T) {
	f, err := os.Open("testdata/upstream_macos_keyboard.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	sys := installFakeMacKeySys(t, &fakeMacKeySys{kbdType: 40})
	var backend ScancodeBackend

	byName := make(map[string]tao.KeyCode, 200)
	for kind := tao.KeyCodeKind(1); kind < tao.KeyCodeKind(250); kind++ {
		kc := tao.NewKeyCode(kind)
		name := kc.String()
		if strings.HasPrefix(name, "KeyCode(") {
			break
		}
		byName[name] = kc
	}
	byName["Unidentified:MacOS(94)"] = tao.NewKeyCodeUnidentified(tao.NativeKeyCodeMacOS{Code: 0x5E})

	extraInputs := map[string]string{
		"f21":   "\uf718",
		"f22":   "\uf719",
		"f23":   "\uf71a",
		"f24":   "\uf71b",
		"other": "a",
		"empty": "",
	}
	enter := tao.NewKeyCode(tao.KeyCodeKindEnter)
	type scen struct {
		sc       uint16
		ch, chi  string
		fl       uint32
		press    bool
		repeat   bool
		inIME    bool
		override *tao.KeyCode
		uck      []uint16
	}
	scenarios := map[string]scen{
		"us_a":           {0x00, "a", "a", 0, true, false, false, nil, utf16.Encode([]rune("a"))},
		"us_shift_a":     {0x00, "A", "a", 1, true, false, false, nil, utf16.Encode([]rune("a"))},
		"us_opt_e_dead":  {0x0E, "", "", 4, true, false, false, nil, utf16.Encode([]rune("e"))},
		"us_ctrl_a":      {0x00, "\x01", "a", 2, true, false, false, nil, utf16.Encode([]rune("a"))},
		"us_release_a":   {0x00, "a", "a", 0, false, false, false, nil, utf16.Encode([]rune("a"))},
		"de_caret":       {0x0A, "^", "^", 0, true, false, false, nil, utf16.Encode([]rune("^"))},
		"fr_dead_e":      {0x21, "", "", 0, true, false, false, nil, utf16.Encode([]rune("^"))},
		"ja_f21":         {0x6C, "\uf718", "\uf718", 0, true, false, false, nil, nil},
		"in_ime":         {0x00, "a", "a", 0, true, false, true, nil, utf16.Encode([]rune("a"))},
		"override_enter": {0x00, "a", "a", 0, true, false, false, &enter, nil},
		"repeat_space":   {0x31, " ", " ", 0, true, true, false, nil, nil},
		"numpad_enter":   {0x4C, "\r", "\r", 0, true, false, false, nil, nil},
		"numpad_1":       {0x53, "1", "1", 0, true, false, false, nil, utf16.Encode([]rune("1"))},
	}

	sc := bufio.NewScanner(f)
	rows := 0
	diffs := 0
	for sc.Scan() {
		parts := strings.Split(sc.Text(), "\t")
		rows++
		switch parts[0] {
		case "FROM":
			val, err := strconv.ParseUint(parts[1], 0, 32)
			if err != nil {
				t.Fatalf("bad scancode %q: %v", parts[1], err)
			}
			got := oracleKeyCodeName(tao.KeyCodeFromScancode(backend, uint32(val)))
			if got != parts[2] {
				diffs++
				t.Errorf("FROM %s: got %s, want %s", parts[1], got, parts[2])
			}
		case "TO":
			kc, ok := byName[parts[1]]
			if !ok {
				t.Fatalf("unknown keycode %q", parts[1])
			}
			gotSc, gotOK := kc.ToScancode(backend)
			if parts[2] == "NONE" {
				if gotOK {
					diffs++
					t.Errorf("TO %s: got %#x, want NONE", parts[1], gotSc)
				}
			} else {
				wantSc, err := strconv.ParseUint(parts[2], 0, 32)
				if err != nil {
					t.Fatalf("bad sc %q: %v", parts[2], err)
				}
				if !gotOK || gotSc != uint32(wantSc) {
					diffs++
					t.Errorf("TO %s: got (%#x,%v), want %#x", parts[1], gotSc, gotOK, wantSc)
				}
			}
		case "CODEKEY":
			kc, ok := byName[parts[1]]
			if !ok {
				t.Fatalf("unknown keycode %q", parts[1])
			}
			got := oracleKeyName(CodeToKey(kc, 0x7F))
			if got != parts[2] {
				diffs++
				t.Errorf("CODEKEY %s: got %s, want %s", parts[1], got, parts[2])
			}
		case "EXTRA":
			got := oracleKeyCodeName(ExtraFunctionKeyToCode(0x42, extraInputs[parts[1]]))
			if got != parts[2] {
				diffs++
				t.Errorf("EXTRA %s: got %s, want %s", parts[1], got, parts[2])
			}
		case "EV":
			s := scenarios[parts[1]]
			sys.translate = s.uck
			ns := fakeNSEvent{keyCode: s.sc, chars: s.ch, charsIg: s.chi, flags: rustFlagsToNS(s.fl)}
			ev := CreateKeyEvent(ns, s.press, s.repeat, s.inIME, s.override)
			wantMods, _ := strconv.ParseUint(parts[9], 0, 32)
			gotMods := uint32(EventMods(ns))
			// Normalize Rust Debug quotes on Char/Dead/Some with single-quote/escape differences safely.
			norm := func(x string) string {
				x = strings.ReplaceAll(x, "\\u{1}", "\\x01")
				x = strings.ReplaceAll(x, "\\uf718", "\uf718")
				x = strings.ReplaceAll(x, "\\u{f718}", "\uf718")
				x = strings.ReplaceAll(x, "'", "\"")
				return x
			}
			gotLine := fmt.Sprintf("%s\t%s\t%s\t%s\t%v\t%s\t%s",
				oracleKeyCodeName(ev.PhysicalKey),
				oracleKeyName(ev.LogicalKey),
				oracleLocationName(ev.Location),
				oracleStateName(ev.State),
				ev.Repeat,
				oracleOptString(ev.Text),
				oracleKeyName(ev.KeyWithoutModifiers()),
			)
			wantLine := fmt.Sprintf("%s\t%s\t%s\t%s\t%s\t%s\t%s",
				parts[2], parts[3], parts[4], parts[5], parts[6], parts[7], parts[8],
			)
			if norm(gotLine) != norm(wantLine) || gotMods != uint32(wantMods) {
				diffs++
				t.Errorf("EV %s:\n got  %s mods=%#x\n want %s mods=%#x", parts[1], norm(gotLine), gotMods, norm(wantLine), wantMods)
			}
		default:
			t.Fatalf("unknown row kind %q", parts[0])
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if rows != 665 || diffs != 0 {
		t.Fatalf("compared %d rows with %d diffs (want 665 rows, 0 diffs)", rows, diffs)
	}
}

func TestMacOSModifierlessCharErrorsAndCFReleaseAndMods(t *testing.T) {
	// 1. Input source null -> no CFRelease, Unidentified.
	f := installFakeMacKeySys(t, &fakeMacKeySys{inputNull: true})
	if k := GetModifierlessChar(0x00); !k.Equal(tao.KeyUnidentified{Native: tao.NativeKeyCodeMacOS{Code: 0x00}}) || f.releases != 0 {
		t.Fatalf("inputNull: k=%v releases=%d", k, f.releases)
	}

	// 2. Layout data null -> CFRelease called once, Unidentified.
	f = installFakeMacKeySys(t, &fakeMacKeySys{dataNull: true})
	if k := GetModifierlessChar(0x01); !k.Equal(tao.KeyUnidentified{Native: tao.NativeKeyCodeMacOS{Code: 0x01}}) || f.releases != 1 {
		t.Fatalf("dataNull: k=%v releases=%d", k, f.releases)
	}

	// 3. UCKeyTranslate non-zero status -> CFRelease called once, Unidentified.
	f = installFakeMacKeySys(t, &fakeMacKeySys{translateRC: -50})
	if k := GetModifierlessChar(0x02); !k.Equal(tao.KeyUnidentified{Native: tao.NativeKeyCodeMacOS{Code: 0x02}}) || f.releases != 1 {
		t.Fatalf("rc=-50: k=%v releases=%d", k, f.releases)
	}

	// 4. UCKeyTranslate returns 0 length -> CFRelease called once, Unidentified.
	f = installFakeMacKeySys(t, &fakeMacKeySys{})
	if k := GetModifierlessChar(0x03); !k.Equal(tao.KeyUnidentified{Native: tao.NativeKeyCodeMacOS{Code: 0x03}}) || f.releases != 1 {
		t.Fatalf("len=0: k=%v releases=%d", k, f.releases)
	}

	// 5. Success verifies literal Carbon arguments, initial dead state 0, buffer length 16, and CFRelease.
	f = installFakeMacKeySys(t, &fakeMacKeySys{kbdType: 40, translate: utf16.Encode([]rune("é"))})
	if k := GetModifierlessChar(0x0E); !k.Equal(tao.KeyCharacter{Text: "é"}) ||
		f.releases != 1 || f.lastLayout != 0x202 || f.lastVK != 0x0E ||
		f.lastAction != 3 || f.lastMods != 0 || f.lastKbdType != 40 || f.lastOpts != 1 ||
		!f.sawDeadState || f.lastDeadIn != 0 || f.lastOutLen != 16 {
		t.Fatalf("ok: k=%v releases=%d layout=%#x vk=%#x action=%d mods=%d kbd=%d opts=%d sawDead=%v deadIn=%#x outLen=%d",
			k, f.releases, f.lastLayout, f.lastVK, f.lastAction, f.lastMods, f.lastKbdType, f.lastOpts,
			f.sawDeadState, f.lastDeadIn, f.lastOutLen)
	}
	// Second call must start with deadKeyState == 0 again (not 0xDEAD left from previous call).
	f.lastDeadIn = 0xBEEF
	if k := GetModifierlessChar(0x0E); !k.Equal(tao.KeyCharacter{Text: "é"}) || f.lastDeadIn != 0 {
		t.Fatalf("second call deadIn=%#x, want 0", f.lastDeadIn)
	}

	// 6. All 16 EventMods combinations using literal macOS NSEventModifierFlags bits.
	const (
		litShift   NSEventModifierFlags = 1 << 17
		litControl NSEventModifierFlags = 1 << 18
		litOption  NSEventModifierFlags = 1 << 19
		litCommand NSEventModifierFlags = 1 << 20
	)
	for bits := uint32(0); bits < 16; bits++ {
		var nsFlags NSEventModifierFlags
		if bits&1 != 0 {
			nsFlags |= litShift
		}
		if bits&2 != 0 {
			nsFlags |= litControl
		}
		if bits&4 != 0 {
			nsFlags |= litOption
		}
		if bits&8 != 0 {
			nsFlags |= litCommand
		}
		got := EventMods(fakeNSEvent{flags: nsFlags})
		if got.ShiftKey() != (bits&1 != 0) ||
			got.ControlKey() != (bits&2 != 0) ||
			got.AltKey() != (bits&4 != 0) ||
			got.SuperKey() != (bits&8 != 0) {
			t.Fatalf("EventMods bits=%#x nsFlags=%#x got=%#x", bits, nsFlags, got)
		}
	}

	// 7. KeyEventExtra nil vs set.
	if _, ok := (KeyEventExtra{}).TextWithAllModifiers(); ok {
		t.Fatal("nil TextWithAllMods should return false")
	}
	s := "x"
	if got, ok := (KeyEventExtra{TextWithAllMods: &s}).TextWithAllModifiers(); !ok || got != "x" {
		t.Fatalf("TextWithAllModifiers = (%q, %v)", got, ok)
	}

	// 8. All keyLocations covered.
	for _, tc := range []struct {
		sc   uint32
		want tao.KeyLocation
	}{
		{0x38, tao.KeyLocationLeft},
		{0x3C, tao.KeyLocationRight},
		{0x3B, tao.KeyLocationLeft},
		{0x3E, tao.KeyLocationRight},
		{0x3A, tao.KeyLocationLeft},
		{0x3D, tao.KeyLocationRight},
		{0x37, tao.KeyLocationLeft},
		{0x36, tao.KeyLocationRight},
		{0x47, tao.KeyLocationNumpad},
		{0x4C, tao.KeyLocationNumpad},
		{0x52, tao.KeyLocationNumpad},
		{0x00, tao.KeyLocationStandard},
	} {
		if got := codeToLocation(KeyCodeFromScancode(tc.sc)); got != tc.want {
			t.Errorf("sc %#x location = %v, want %v", tc.sc, got, tc.want)
		}
	}

	// 9. Dead(None) when both charactersIgnoringModifiers and modifierlessChars are empty.
	f = installFakeMacKeySys(t, &fakeMacKeySys{inputNull: true})
	ev := CreateKeyEvent(fakeNSEvent{keyCode: 0x21}, true, false, false, nil)
	if !ev.LogicalKey.Equal(tao.KeyDead{}) {
		t.Fatalf("expected Dead(None), got %v", ev.LogicalKey)
	}

	// 10. Option+A with literal bit 19 and non-empty characters uses charactersIgnoringModifiers ("a"), not "å".
	f = installFakeMacKeySys(t, &fakeMacKeySys{translate: utf16.Encode([]rune("a"))})
	evOpt := CreateKeyEvent(fakeNSEvent{
		keyCode: 0x00,
		chars:   "å",
		charsIg: "a",
		flags:   1 << 19,
	}, true, false, false, nil)
	if !evOpt.LogicalKey.Equal(tao.KeyCharacter{Text: "a"}) {
		t.Fatalf("Option+A logicalKey = %v, want Char('a')", evOpt.LogicalKey)
	}
	if got, ok := evOpt.TextWithAllModifiers(); !ok || got != "å" {
		t.Fatalf("Option+A TextWithAllModifiers = (%q, %v), want ('å', true)", got, ok)
	}

	// 11. TextWithAllModifiers on Ctrl, release, inIME, and keyOverride.
	evCtrl := CreateKeyEvent(fakeNSEvent{
		keyCode: 0x00,
		chars:   "\x01",
		charsIg: "a",
		flags:   1 << 18,
	}, true, false, false, nil)
	if got, ok := evCtrl.TextWithAllModifiers(); !ok || got != "\x01" {
		t.Fatalf("Ctrl+A TextWithAllModifiers = (%q, %v), want ('\\x01', true)", got, ok)
	}
	evRel := CreateKeyEvent(fakeNSEvent{
		keyCode: 0x00,
		chars:   "a",
		charsIg: "a",
	}, false, false, false, nil)
	if got, ok := evRel.TextWithAllModifiers(); !ok || got != "a" {
		t.Fatalf("release A TextWithAllModifiers = (%q, %v), want ('a', true)", got, ok)
	}
	if evRel.Text != nil {
		t.Fatalf("release A Text = %v, want nil", *evRel.Text)
	}
	evIME := CreateKeyEvent(fakeNSEvent{
		keyCode: 0x00,
		chars:   "a",
		charsIg: "a",
	}, true, false, true, nil)
	if got, ok := evIME.TextWithAllModifiers(); !ok || got != "a" {
		t.Fatalf("inIME A TextWithAllModifiers = (%q, %v), want ('a', true)", got, ok)
	}
	if evIME.Text != nil {
		t.Fatalf("inIME A Text = %v, want nil", *evIME.Text)
	}
	enterOverride := tao.NewKeyCode(tao.KeyCodeKindEnter)
	evOvr := CreateKeyEvent(fakeNSEvent{
		keyCode: 0x00,
		chars:   "a",
		charsIg: "a",
	}, true, false, false, &enterOverride)
	if _, ok := evOvr.TextWithAllModifiers(); ok {
		t.Fatal("override TextWithAllModifiers should be absent")
	}
}
