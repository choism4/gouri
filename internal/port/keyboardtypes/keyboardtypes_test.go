// Copyright 2019 The keyboard-types contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package keyboardtypes

import "testing"

// Upstream tests carried over from keyboard-types 0.8.3 src/key.rs:
// test_is_key_string, into.
func TestIsKeyString(t *testing.T) {
	if !isKeyString("A") {
		t.Error(`isKeyString("A") = false, want true`)
	}
	if isKeyString("AA") {
		t.Error(`isKeyString("AA") = true, want false`)
	}
	if isKeyString("\t") {
		t.Error(`isKeyString("\t") = true, want false`)
	}
	if !isKeyString("€") {
		t.Error(`isKeyString("€") = false, want true`)
	}
	if !isKeyString("+") {
		t.Error(`isKeyString("+") = false, want true`)
	}
	if !isKeyString("e\u0301") {
		t.Error(`isKeyString("e\u0301") = false, want true`)
	}
}

func TestKeyIntoAndDefaults(t *testing.T) {
	if !KeyFromNamedKey(NamedKeyEnter).Equal(KeyNamed{Value: NamedKeyEnter}) {
		t.Error("KeyFromNamedKey(Enter) mismatch")
	}
	if DefaultCode() != CodeUnidentified {
		t.Error("DefaultCode mismatch")
	}
	if DefaultNamedKey() != NamedKeyUnidentified {
		t.Error("DefaultNamedKey mismatch")
	}
	if !DefaultKey().Equal(KeyNamed{Value: NamedKeyUnidentified}) {
		t.Error("DefaultKey mismatch")
	}
}

func TestAllCodesAndNamedKeysRoundTrip(t *testing.T) {
	for i := range codeNames {
		c := Code(i)
		parsed, err := ParseCode(c.String())
		if err != nil || parsed != c {
			t.Errorf("Code[%d] (%q) roundtrip = (%v, %v)", i, c.String(), parsed, err)
		}
	}
	if _, err := ParseCode("keya"); err == nil {
		t.Error("ParseCode should be case-sensitive")
	}

	for i := range namedKeyNames {
		k := NamedKey(i)
		parsed, err := ParseNamedKey(k.String())
		if err != nil || parsed != k {
			t.Errorf("NamedKey[%d] (%q) roundtrip = (%v, %v)", i, k.String(), parsed, err)
		}
	}
	if _, err := ParseNamedKey("enter"); err == nil {
		t.Error("ParseNamedKey should be case-sensitive")
	}
}

func TestModifiers(t *testing.T) {
	m := ModifiersShift | ModifiersControl
	if !m.Shift() || !m.Ctrl() || m.Alt() || m.Meta() {
		t.Fatalf("unexpected modifiers: %#x", m)
	}
	m.Set(ModifiersAlt, true)
	m.Set(ModifiersShift, false)
	if m.Shift() || !m.Alt() || !m.Intersects(ModifiersAlt|ModifiersMeta) {
		t.Fatalf("Set/Intersects mismatch: %#x", m)
	}
	if ModifiersAlt != 0x01 || ModifiersControl != 0x08 || ModifiersMeta != 0x40 || ModifiersShift != 0x200 || ModifiersSuper != 0x2000 {
		t.Fatal("modifier bit values mismatch")
	}
}

func TestLegacyCharCodeAndKeyCode(t *testing.T) {
	if got := (KeyCharacter{Value: "a"}).LegacyCharCode(); got != 'a' {
		t.Errorf("LegacyCharCode(a) = %d, want %d", got, 'a')
	}
	if got := (KeyCharacter{Value: "a"}).LegacyKeyCode(); got != 'A' {
		t.Errorf("LegacyKeyCode(a) = %d, want %d", got, 'A')
	}
	if got := (KeyCharacter{Value: "+"}).LegacyKeyCode(); got != 187 {
		t.Errorf("LegacyKeyCode(+) = %d, want 187", got)
	}
	if got := (KeyNamed{Value: NamedKeyEnter}).LegacyKeyCode(); got != 13 {
		t.Errorf("LegacyKeyCode(Enter) = %d, want 13", got)
	}
	if got := (KeyNamed{Value: NamedKeyEnter}).LegacyCharCode(); got != 0 {
		t.Errorf("LegacyCharCode(Enter) = %d, want 0", got)
	}
}
