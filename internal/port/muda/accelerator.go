// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/accelerator/mod.rs.
// Named code and key tables are generated into accelerator_tables.go by
// gen_accelerator_tables.py.

package muda

import (
	"fmt"
	"strings"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
)

// TargetOS selects OS-specific accelerator rules (CmdOrCtrl and predefined
// shortcuts) without build tags so shared code is testable for every desktop OS
// on any host.
type TargetOS int

const (
	TargetOSMacOS TargetOS = iota
	TargetOSWindows
	TargetOSLinux
)

// CmdOrCtrlFor returns CMD_OR_CTRL for os (Meta on macOS, Control elsewhere).
func CmdOrCtrlFor(os TargetOS) kt.Modifiers {
	if os == TargetOSMacOS {
		return kt.ModifiersMeta
	}
	return kt.ModifiersControl
}

// AcceleratorParseErrorKind identifies the parse error variant.
type AcceleratorParseErrorKind int

const (
	// AcceleratorParseErrorUnsupportedKey is AcceleratorParseError::UnsupportedKey.
	AcceleratorParseErrorUnsupportedKey AcceleratorParseErrorKind = iota
	// AcceleratorParseErrorEmptyToken is AcceleratorParseError::EmptyToken.
	AcceleratorParseErrorEmptyToken
	// AcceleratorParseErrorInvalidFormat is AcceleratorParseError::InvalidFormat.
	AcceleratorParseErrorInvalidFormat
)

// AcceleratorParseError matches muda::accelerator::AcceleratorParseError.
type AcceleratorParseError struct {
	Kind  AcceleratorParseErrorKind
	Value string
}

func (e AcceleratorParseError) Error() string {
	switch e.Kind {
	case AcceleratorParseErrorUnsupportedKey:
		return fmt.Sprintf(
			"Couldn't recognize \"%s\" as a valid key for accelerator, if you feel like it should be, please report this to https://github.com/tauri-apps/muda",
			e.Value,
		)
	case AcceleratorParseErrorEmptyToken:
		return fmt.Sprintf("Found empty token while parsing accelerator: %s", e.Value)
	case AcceleratorParseErrorInvalidFormat:
		return fmt.Sprintf(
			"Invalid accelerator format: \"%s\", an accelerator should have the modifiers first and only one main key, for example: \"Shift + Alt + K\"",
			e.Value,
		)
	default:
		return "Invalid accelerator"
	}
}

// Accelerator represents a physical-key keyboard shortcut.
type Accelerator struct {
	mods kt.Modifiers
	key  kt.Code
	id   uint32
}

// NewAccelerator creates an Accelerator and computes its canonical hash id.
func NewAccelerator(mods kt.Modifiers, key kt.Code) Accelerator {
	return Accelerator{
		mods: mods,
		key:  key,
		id:   generateAcceleratorHash(mods, key.String()),
	}
}

func generateAcceleratorHash(mods kt.Modifiers, keyDebug string) uint32 {
	var b strings.Builder
	if mods.Contains(kt.ModifiersShift) {
		b.WriteString("shift+")
	}
	if mods.Contains(kt.ModifiersControl) {
		b.WriteString("control+")
	}
	if mods.Contains(kt.ModifiersAlt) {
		b.WriteString("alt+")
	}
	if mods.Contains(kt.ModifiersMeta) {
		b.WriteString("meta+")
	}
	if mods.Contains(kt.ModifiersSuper) {
		b.WriteString("meta+")
	}
	b.WriteString(keyDebug)
	return uint32(defaultHasherString(b.String()))
}

// ID returns the hash id associated with this accelerator.
func (a Accelerator) ID() uint32 { return a.id }

// Modifiers returns the modifier flags for this accelerator.
func (a Accelerator) Modifiers() kt.Modifiers { return a.mods }

// Key returns the physical key code for this accelerator.
func (a Accelerator) Key() kt.Code { return a.key }

// Matches reports whether modifiers and key match this Accelerator (masking to
// SHIFT | CONTROL | ALT | META | SUPER as upstream does).
func (a Accelerator) Matches(modifiers kt.Modifiers, key kt.Code) bool {
	const baseMods = kt.ModifiersShift | kt.ModifiersControl | kt.ModifiersAlt | kt.ModifiersMeta | kt.ModifiersSuper
	return a.mods == (modifiers&baseMods) && a.key == key
}

// KeyAccelerator represents a logical-key keyboard shortcut.
type KeyAccelerator struct {
	mods kt.Modifiers
	key  kt.Key
	id   uint32
}

// ownedKey returns key as a value. A pointer to a key is a kt.Key too, but what it points to can change.
// A nil pointer becomes nil, which is no key.
func ownedKey(key kt.Key) kt.Key {
	switch k := key.(type) {
	case *kt.KeyCharacter:
		if k == nil {
			return nil
		}
		return *k
	case *kt.KeyNamed:
		if k == nil {
			return nil
		}
		return *k
	}
	return key
}

// NewKeyAccelerator creates a KeyAccelerator and computes its hash id. It copies a key that is given as
// a pointer.
func NewKeyAccelerator(mods kt.Modifiers, key kt.Key) KeyAccelerator {
	key = ownedKey(key)
	keyDebug := "<nil>"
	if key != nil {
		if ch, ok := key.(kt.KeyCharacter); ok {
			keyDebug = "Character(" + rustDebugString(ch.Value) + ")"
		} else {
			keyDebug = "Named(" + key.String() + ")"
		}
	}
	return KeyAccelerator{
		mods: mods,
		key:  key,
		id:   generateAcceleratorHash(mods, keyDebug),
	}
}

// ID returns the hash id associated with this key accelerator.
func (a KeyAccelerator) ID() uint32 { return a.id }

// Modifiers returns the modifier flags for this key accelerator.
func (a KeyAccelerator) Modifiers() kt.Modifiers { return a.mods }

// Key returns the logical key for this key accelerator.
func (a KeyAccelerator) Key() kt.Key { return a.key }

// Equal reports value equality matching PartialEq.
func (a KeyAccelerator) Equal(o KeyAccelerator) bool {
	if a.mods != o.mods || a.id != o.id {
		return false
	}
	if a.key == nil || o.key == nil {
		return a.key == o.key
	}
	return a.key.Equal(o.key)
}

// Matches reports whether modifiers and key match this KeyAccelerator.
func (a KeyAccelerator) Matches(modifiers kt.Modifiers, key kt.Key) bool {
	const baseMods = kt.ModifiersShift | kt.ModifiersControl | kt.ModifiersAlt | kt.ModifiersMeta | kt.ModifiersSuper
	if a.mods != (modifiers & baseMods) {
		return false
	}
	key = ownedKey(key)
	if a.key == nil || key == nil {
		return a.key == key
	}
	return a.key.Equal(key)
}

// MenuAccelerator holds either a physical Accelerator or a logical
// KeyAccelerator.
type MenuAccelerator struct {
	Physical *Accelerator
	Logical  *KeyAccelerator
}

// physicalAccelerator is accelerator.map(MenuAccelerator::Physical).
func physicalAccelerator(accelerator *Accelerator) *MenuAccelerator {
	if accelerator == nil {
		return nil
	}
	cp := *accelerator
	return &MenuAccelerator{Physical: &cp}
}

// logicalAccelerator is accelerator.map(MenuAccelerator::Logical).
func logicalAccelerator(accelerator *KeyAccelerator) *MenuAccelerator {
	if accelerator == nil {
		return nil
	}
	cp := *accelerator
	return &MenuAccelerator{Logical: &cp}
}

// Clone returns a copy of a.
func (a *MenuAccelerator) Clone() *MenuAccelerator {
	if a == nil {
		return nil
	}
	out := &MenuAccelerator{}
	if a.Physical != nil {
		cp := *a.Physical
		out.Physical = &cp
	}
	if a.Logical != nil {
		cp := *a.Logical
		out.Logical = &cp
	}
	return out
}

// ParseAcceleratorFor parses an Accelerator string using os for CmdOrCtrl.
func ParseAcceleratorFor(accelerator string, os TargetOS) (Accelerator, error) {
	modsStr, codeStr, err := splitKeyAndModifiers(accelerator)
	if err != nil {
		return Accelerator{}, err
	}
	mods, err := parseModifiers(accelerator, modsStr, os)
	if err != nil {
		return Accelerator{}, err
	}
	code, err := parseCode(accelerator, codeStr)
	if err != nil {
		return Accelerator{}, err
	}
	return NewAccelerator(mods, code), nil
}

// ParseKeyAcceleratorFor parses a KeyAccelerator string using os for CmdOrCtrl.
func ParseKeyAcceleratorFor(accelerator string, os TargetOS) (KeyAccelerator, error) {
	modsStr, keyStr, err := splitKeyAndModifiers(accelerator)
	if err != nil {
		return KeyAccelerator{}, err
	}
	mods, err := parseModifiers(accelerator, modsStr, os)
	if err != nil {
		return KeyAccelerator{}, err
	}
	key, err := parseKey(keyStr)
	if err != nil {
		return KeyAccelerator{}, err
	}
	return NewKeyAccelerator(mods, key), nil
}

func splitKeyAndModifiers(accelerator string) (string, string, error) {
	trimmed := strings.TrimSpace(accelerator)
	if trimmed == "" {
		return "", "", AcceleratorParseError{Kind: AcceleratorParseErrorInvalidFormat, Value: ""}
	}
	pos := strings.LastIndexByte(trimmed, '+')
	if pos < 0 {
		return "", trimmed, nil
	}
	rawKey := trimmed[pos+1:]
	if strings.TrimSpace(rawKey) == "" {
		rawMods := strings.TrimRight(trimmed[:pos], "+")
		return rawMods, "+", nil
	}
	return trimmed[:pos], strings.TrimSpace(rawKey), nil
}

func parseModifiers(accelerator, modifiersStr string, os TargetOS) (kt.Modifiers, error) {
	var modifiers kt.Modifiers
	if modifiersStr != "" {
		for _, token := range strings.Split(modifiersStr, "+") {
			mod, err := parseModifier(accelerator, token, os)
			if err != nil {
				return 0, err
			}
			modifiers |= mod
		}
	}
	return modifiers, nil
}

func parseModifier(accelerator, token string, os TargetOS) (kt.Modifiers, error) {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return 0, AcceleratorParseError{Kind: AcceleratorParseErrorEmptyToken, Value: accelerator}
	}
	switch rustToUppercase(trimmed) {
	case "OPTION", "ALT":
		return kt.ModifiersAlt, nil
	case "CONTROL", "CTRL":
		return kt.ModifiersControl, nil
	case "COMMAND", "CMD", "SUPER", "META":
		return kt.ModifiersMeta, nil
	case "SHIFT":
		return kt.ModifiersShift, nil
	case "COMMANDORCONTROL", "COMMANDORCTRL", "CMDORCTRL", "CMDORCONTROL":
		return CmdOrCtrlFor(os), nil
	default:
		return 0, AcceleratorParseError{Kind: AcceleratorParseErrorInvalidFormat, Value: accelerator}
	}
}

func parseCode(accelerator, code string) (kt.Code, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return 0, AcceleratorParseError{Kind: AcceleratorParseErrorEmptyToken, Value: accelerator}
	}
	if c, ok := namedCodeMap[rustToUppercase(trimmed)]; ok {
		return c, nil
	}
	if c, err := kt.ParseCode(trimmed); err == nil {
		return c, nil
	}
	return 0, AcceleratorParseError{Kind: AcceleratorParseErrorUnsupportedKey, Value: trimmed}
}

func parseKey(key string) (kt.Key, error) {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return nil, AcceleratorParseError{Kind: AcceleratorParseErrorUnsupportedKey, Value: key}
	}
	if k, ok := namedKeyMap[toASCIIUpper(trimmed)]; ok {
		return k, nil
	}
	if k, err := kt.ParseKey(trimmed); err == nil {
		return k, nil
	}
	return nil, AcceleratorParseError{Kind: AcceleratorParseErrorUnsupportedKey, Value: key}
}

// toASCIIUpper matches Rust str::to_ascii_uppercase (used by parse_named_key).
func toASCIIUpper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - ('a' - 'A')
		}
	}
	return string(b)
}
