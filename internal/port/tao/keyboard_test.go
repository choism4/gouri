// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

type fakeScancodeBackend struct {
	lastCode KeyCode
	lastScan uint32
}

func (b *fakeScancodeBackend) KeyCodeToScancode(code KeyCode) (uint32, bool) {
	b.lastCode = code
	if code.Kind() == KeyCodeKindKeyA {
		return 0x1e, true
	}
	return 0, false
}

func (b *fakeScancodeBackend) KeyCodeFromScancode(scancode uint32) KeyCode {
	b.lastScan = scancode
	if scancode == 0x1e {
		return NewKeyCode(KeyCodeKindKeyA)
	}
	return NewKeyCodeUnidentified(NativeKeyCodeWindows{Code: uint16(scancode)})
}

func TestModifiersState(t *testing.T) {
	if ModifiersStateShift != 0b100<<0 ||
		ModifiersStateControl != 0b100<<3 ||
		ModifiersStateAlt != 0b100<<6 ||
		ModifiersStateSuper != 0b100<<9 {
		t.Fatal("ModifiersState bit values mismatch")
	}
	var m ModifiersState = DefaultModifiersState()
	if m.ShiftKey() || m.ControlKey() || m.AltKey() || m.SuperKey() {
		t.Fatal("default ModifiersState must be empty")
	}
	m.Set(ModifiersStateShift|ModifiersStateSuper, true)
	if !m.ShiftKey() || m.ControlKey() || m.AltKey() || !m.SuperKey() {
		t.Fatalf("unexpected modifiers: %b", m)
	}
	if !m.Contains(ModifiersStateShift) || m.Contains(ModifiersStateShift|ModifiersStateAlt) {
		t.Fatal("Contains mismatch")
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	var roundtrip ModifiersState
	if err := json.Unmarshal(raw, &roundtrip); err != nil {
		t.Fatalf("UnmarshalJSON: %v", err)
	}
	if roundtrip != m {
		t.Fatalf("JSON roundtrip = %b, want %b", roundtrip, m)
	}
	// Missing fields default to false (serde(default)).
	var partial ModifiersState
	if err := json.Unmarshal([]byte(`{"alt_key":true}`), &partial); err != nil {
		t.Fatalf("partial UnmarshalJSON: %v", err)
	}
	if partial != ModifiersStateAlt {
		t.Fatalf("partial = %b, want Alt only", partial)
	}
}

func TestNativeKeyCodeAndUnidentifiedKeyCode(t *testing.T) {
	variants := []struct {
		n    NativeKeyCode
		want string
	}{
		{NativeKeyCodeUnidentified{}, "Unidentified"},
		{NativeKeyCodeWindows{Code: 0x10}, "Windows(16)"},
		{NativeKeyCodeMacOS{Code: 0x24}, "MacOS(36)"},
		{NativeKeyCodeGtk{Code: 65}, "Gtk(65)"},
		{NativeKeyCodeAndroid{Code: -1}, "Android(-1)"},
	}
	for i, tc := range variants {
		if got := tc.n.String(); got != tc.want {
			t.Errorf("NativeKeyCode.String() = %q, want %q", got, tc.want)
		}
		if !tc.n.Equal(tc.n) {
			t.Errorf("%v should equal itself", tc.n)
		}
		if i > 0 && tc.n.Equal(variants[i-1].n) {
			t.Errorf("%v must not equal %v", tc.n, variants[i-1].n)
		}
	}

	uWin := NewKeyCodeUnidentified(NativeKeyCodeWindows{Code: 0x10})
	uMac := NewKeyCodeUnidentified(NativeKeyCodeMacOS{Code: 0x10})
	uNil := NewKeyCodeUnidentified(nil)
	if uWin.Equal(uMac) || uWin.Equal(uNil) {
		t.Error("Unidentified with distinct native codes must not be equal")
	}
	if !uNil.Equal(NewKeyCodeUnidentified(NativeKeyCodeUnidentified{})) {
		t.Error("nil native code should normalize to NativeKeyCodeUnidentified")
	}
	// Upstream Display quirk (src/keyboard.rs:827): literal quotes around Unidentified.
	if got := uWin.String(); got != `"Unidentified"` {
		t.Errorf("Unidentified.String() = %q, want %q", got, `"Unidentified"`)
	}
	if got := NewKeyCode(KeyCodeKindKeyA).String(); got != "KeyA" {
		t.Errorf("KeyA.String() = %q, want KeyA", got)
	}
	if uWin.Equal(NewKeyCode(KeyCodeKindKeyA)) {
		t.Error("Unidentified must not equal KeyA")
	}

	b := &fakeScancodeBackend{}
	if sc, ok := NewKeyCode(KeyCodeKindKeyA).ToScancode(b); !ok || sc != 0x1e {
		t.Errorf("ToScancode(KeyA) = (%#x, %v)", sc, ok)
	}
	if kc := KeyCodeFromScancode(b, 0x22); !kc.Equal(NewKeyCodeUnidentified(NativeKeyCodeWindows{Code: 0x22})) {
		t.Errorf("KeyCodeFromScancode(0x22) = %+v", kc)
	}
}

func TestKeyCodeFromStrTableAndQuirks(t *testing.T) {
	// Every generated entry must round-trip case-insensitively through ParseKeyCode.
	for tok, wantKind := range keyCodeFromStr {
		for _, input := range []string{tok, strings.ToLower(tok)} {
			got, err := ParseKeyCode(input)
			if err != nil {
				t.Fatalf("ParseKeyCode(%q) error: %v", input, err)
			}
			if got.Kind() != wantKind {
				t.Errorf("ParseKeyCode(%q) = %s, want %s", input, got, keyCodeNames[wantKind])
			}
		}
	}
	// Explicit upstream quirks.
	if kc, _ := ParseKeyCode(`\`); kc.Kind() != KeyCodeKindIntlBackslash {
		t.Errorf(`ParseKeyCode("\\") = %s, want IntlBackslash`, kc)
	}
	if kc, _ := ParseKeyCode("BACKSLASH"); kc.Kind() != KeyCodeKindBackslash {
		t.Errorf("ParseKeyCode(BACKSLASH) = %s, want Backslash", kc)
	}
	if kc, _ := ParseKeyCode("NUMSUBSTRACT"); kc.Kind() != KeyCodeKindNumpadSubtract {
		t.Errorf("ParseKeyCode(NUMSUBSTRACT) = %s, want NumpadSubtract", kc)
	}
	if kc, _ := ParseKeyCode("NUMPADSUBSTRACT"); kc.Kind() != KeyCodeKindNumpadSubtract {
		t.Errorf("ParseKeyCode(NUMPADSUBSTRACT) = %s, want NumpadSubtract", kc)
	}
	if kc, err := ParseKeyCode("NO_SUCH_KEY"); err != nil || !kc.Equal(NewKeyCodeUnidentified(NativeKeyCodeUnidentified{})) {
		t.Errorf("ParseKeyCode(unknown) = (%v, %v), want (Unidentified, nil)", kc, err)
	}
}

func TestKeyToTextAndEquality(t *testing.T) {
	wantText := map[NamedKey]string{
		NamedKeyEnter:     "\r",
		NamedKeyBackspace: "\x08",
		NamedKeyTab:       "\t",
		NamedKeySpace:     " ",
		NamedKeyEscape:    "\x1b",
	}
	for i := range namedKeyNames {
		nk := NamedKey(i)
		k := KeyNamed{Key: nk}
		got, ok := k.ToText()
		if want, expectOK := wantText[nk]; expectOK {
			if !ok || got != want {
				t.Errorf("%s.ToText() = (%q, %v), want (%q, true)", namedKeyNames[i], got, ok, want)
			}
		} else if ok || got != "" {
			t.Errorf("%s.ToText() = (%q, %v), want (\"\", false)", namedKeyNames[i], got, ok)
		}
		if k.String() != namedKeyNames[i] {
			t.Errorf("%s.String() = %q", namedKeyNames[i], k.String())
		}
	}

	ch := KeyFromString("é")
	if got, ok := ch.ToText(); !ok || got != "é" {
		t.Errorf("KeyCharacter.ToText() = (%q, %v)", got, ok)
	}
	if !ch.Equal(KeyCharacter{Text: "é"}) || ch.Equal(KeyCharacter{Text: "e"}) {
		t.Error("KeyCharacter.Equal mismatch")
	}

	r0, r1 := rune(0), rune('`')
	dNone := KeyDead{}
	dZero := KeyDead{Char: &r0}
	dTick := KeyDead{Char: &r1}
	if dNone.Equal(dZero) || dZero.Equal(dTick) || !dZero.Equal(KeyDead{Char: func() *rune { x := rune(0); return &x }()}) {
		t.Error("KeyDead.Equal mismatch")
	}
	if _, ok := dTick.ToText(); ok {
		t.Error("KeyDead.ToText should be false")
	}

	u1 := KeyUnidentified{Native: NativeKeyCodeGtk{Code: 10}}
	u2 := KeyUnidentified{Native: NativeKeyCodeGtk{Code: 10}}
	u3 := KeyUnidentified{Native: NativeKeyCodeGtk{Code: 11}}
	if !u1.Equal(u2) || u1.Equal(u3) {
		t.Error("KeyUnidentified.Equal mismatch")
	}
	if _, ok := u1.ToText(); ok {
		t.Error("KeyUnidentified.ToText should be false")
	}
}

func TestKeyLocationOrder(t *testing.T) {
	if KeyLocationStandard != 0 || KeyLocationLeft != 1 || KeyLocationRight != 2 || KeyLocationNumpad != 3 {
		t.Error("KeyLocation enum order mismatch")
	}
}

// TestKeyboardTablesMatchUpstreamSource verifies every generated variant and
// FromStr mapping against the full tao 0.37.3 src/keyboard.rs when
// TAO_KEYBOARD_RS is set.
func TestKeyboardTablesMatchUpstreamSource(t *testing.T) {
	path := os.Getenv("TAO_KEYBOARD_RS")
	if path == "" {
		t.Skip("TAO_KEYBOARD_RS not set")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	src := string(raw)

	enumBlock := func(header string) []string {
		idx := strings.Index(src, header)
		if idx < 0 {
			t.Fatalf("header %q not found", header)
		}
		start := strings.IndexByte(src[idx:], '{') + idx
		depth := 0
		end := -1
		for i := start; i < len(src); i++ {
			switch src[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					end = i
				}
			}
			if end >= 0 {
				break
			}
		}
		re := regexp.MustCompile(`^([A-Za-z0-9_]+)(\(.*\))?,$`)
		var out []string
		for _, ln := range strings.Split(src[start+1:end], "\n") {
			ln = strings.TrimSpace(ln)
			if ln == "" || strings.HasPrefix(ln, "//") {
				continue
			}
			if i := strings.Index(ln, "//"); i >= 0 {
				ln = strings.TrimSpace(ln[:i])
			}
			if m := re.FindStringSubmatch(ln); m != nil {
				out = append(out, m[1])
			}
		}
		return out
	}

	wantKC := enumBlock("pub enum KeyCode")
	if len(wantKC) != len(keyCodeNames) {
		t.Fatalf("KeyCode count = %d, upstream = %d", len(keyCodeNames), len(wantKC))
	}
	for i, w := range wantKC {
		if keyCodeNames[i] != w {
			t.Errorf("KeyCode[%d] = %q, upstream = %q", i, keyCodeNames[i], w)
		}
	}

	wantKey := enumBlock("pub enum Key<'a>")[3:]
	if len(wantKey) != len(namedKeyNames) {
		t.Fatalf("NamedKey count = %d, upstream = %d", len(namedKeyNames), len(wantKey))
	}
	for i, w := range wantKey {
		if namedKeyNames[i] != w {
			t.Errorf("NamedKey[%d] = %q, upstream = %q", i, namedKeyNames[i], w)
		}
	}

	// Verify every FromStr arm against upstream src/keyboard.rs.
	fsIdx := strings.Index(src, "impl FromStr for KeyCode")
	mIdx := strings.Index(src[fsIdx:], "match accelerator_string.to_uppercase().as_str()") + fsIdx
	bStart := strings.IndexByte(src[mIdx:], '{') + mIdx
	bEnd := strings.Index(src[bStart:], "};") + bStart
	reArm := regexp.MustCompile(`^(.*?)\s*=>\s*KeyCode::([A-Za-z0-9_]+)(?:\(.*\))?,?$`)
	reTok := regexp.MustCompile(`"((?:\\.|[^"\\])*)"`)
	wantMap := make(map[string]string)
	for _, ln := range strings.Split(src[bStart+1:bEnd], "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "//") {
			continue
		}
		m := reArm.FindStringSubmatch(ln)
		if m == nil {
			t.Fatalf("unexpected FromStr line: %q", ln)
		}
		lhs, variant := strings.TrimSpace(m[1]), m[2]
		if lhs == "_" {
			continue
		}
		for _, tm := range reTok.FindAllStringSubmatch(lhs, -1) {
			tok := strings.ReplaceAll(tm[1], `\\`, "\x00")
			tok = strings.ReplaceAll(tok, `\"`, `"`)
			tok = strings.ReplaceAll(tok, "\x00", `\`)
			wantMap[tok] = variant
		}
	}
	if len(wantMap) != len(keyCodeFromStr) {
		t.Fatalf("FromStr entry count = %d, upstream = %d", len(keyCodeFromStr), len(wantMap))
	}
	for tok, wantVariant := range wantMap {
		kind, ok := keyCodeFromStr[tok]
		if !ok {
			t.Errorf("missing FromStr token %q -> %s", tok, wantVariant)
			continue
		}
		if keyCodeNames[kind] != wantVariant {
			t.Errorf("FromStr[%q] = %s, upstream = %s", tok, keyCodeNames[kind], wantVariant)
		}
	}
}
