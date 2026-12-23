// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/accelerator/macos.rs.
//
// It is here and not in package muda because only this package uses it, and it needs no private field.

package macos

import (
	"unicode/utf8"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/muda"
)

// nsEventModifierFlags is NSEventModifierFlags.
type nsEventModifierFlags uint64

const (
	flagShift      nsEventModifierFlags = 1 << 17
	flagControl    nsEventModifierFlags = 1 << 18
	flagOption     nsEventModifierFlags = 1 << 19
	flagCommand    nsEventModifierFlags = 1 << 20
	flagNumericPad nsEventModifierFlags = 1 << 21
)

// keyEquivalent is MenuAccelerator::key_equivalent: the key, without modifiers.
func keyEquivalent(a *muda.MenuAccelerator) (string, error) {
	if a.Physical != nil {
		return codeKeyEquivalent(a.Physical.Key())
	}
	return keyKeyEquivalent(a.Logical.Key())
}

// modifierMask is MenuAccelerator::modifier_mask.
func modifierMask(a *muda.MenuAccelerator) nsEventModifierFlags {
	if a.Physical == nil {
		return modifiersToMask(a.Logical.Modifiers())
	}
	flags := modifiersToMask(a.Physical.Modifiers())
	if codeIsNumpad(a.Physical.Key()) {
		flags |= flagNumericPad
	}
	return flags
}

func modifiersToMask(modifiers kt.Modifiers) (flags nsEventModifierFlags) {
	if modifiers.Contains(kt.ModifiersShift) {
		flags |= flagShift
	}
	if modifiers.Contains(kt.ModifiersAlt) {
		flags |= flagOption
	}
	if modifiers.Contains(kt.ModifiersControl) {
		flags |= flagControl
	}
	if modifiers.Contains(kt.ModifiersMeta) || modifiers.Contains(kt.ModifiersSuper) {
		flags |= flagCommand
	}
	return flags
}

func unsupportedKey(key string) error {
	return muda.AcceleratorParseError{Kind: muda.AcceleratorParseErrorUnsupportedKey, Value: key}
}

func codeKeyEquivalent(code kt.Code) (string, error) {
	if key, ok := codeKeyEquivalents[code]; ok {
		return key, nil
	}
	return "", unsupportedKey(code.String())
}

// keyKeyEquivalent also takes nil, which Rust has no counterpart for.
func keyKeyEquivalent(key kt.Key) (string, error) {
	switch key := key.(type) {
	case kt.KeyCharacter:
		return characterKeyEquivalent(key.Value)
	case kt.KeyNamed:
		return namedKeyKeyEquivalent(key.Value)
	default:
		return "", unsupportedKey("")
	}
}

func namedKeyKeyEquivalent(key kt.NamedKey) (string, error) {
	if equivalent, ok := namedKeyEquivalents[key]; ok {
		return equivalent, nil
	}
	return "", unsupportedKey(key.String())
}

func characterKeyEquivalent(character string) (string, error) {
	if utf8.RuneCountInString(character) == 1 {
		return character, nil
	}
	return "", unsupportedKey(character)
}

var codeKeyEquivalents = map[kt.Code]string{
	kt.CodeBackquote:        "`",
	kt.CodeBackslash:        "\\",
	kt.CodeBracketLeft:      "[",
	kt.CodeBracketRight:     "]",
	kt.CodeComma:            ",",
	kt.CodeDigit0:           "0",
	kt.CodeNumpad0:          "0",
	kt.CodeDigit1:           "1",
	kt.CodeNumpad1:          "1",
	kt.CodeDigit2:           "2",
	kt.CodeNumpad2:          "2",
	kt.CodeDigit3:           "3",
	kt.CodeNumpad3:          "3",
	kt.CodeDigit4:           "4",
	kt.CodeNumpad4:          "4",
	kt.CodeDigit5:           "5",
	kt.CodeNumpad5:          "5",
	kt.CodeDigit6:           "6",
	kt.CodeNumpad6:          "6",
	kt.CodeDigit7:           "7",
	kt.CodeNumpad7:          "7",
	kt.CodeDigit8:           "8",
	kt.CodeNumpad8:          "8",
	kt.CodeDigit9:           "9",
	kt.CodeNumpad9:          "9",
	kt.CodeEqual:            "=",
	kt.CodeNumpadEqual:      "=",
	kt.CodeIntlYen:          "\u00a5",
	kt.CodeKeyA:             "a",
	kt.CodeKeyB:             "b",
	kt.CodeKeyC:             "c",
	kt.CodeKeyD:             "d",
	kt.CodeKeyE:             "e",
	kt.CodeKeyF:             "f",
	kt.CodeKeyG:             "g",
	kt.CodeKeyH:             "h",
	kt.CodeKeyI:             "i",
	kt.CodeKeyJ:             "j",
	kt.CodeKeyK:             "k",
	kt.CodeKeyL:             "l",
	kt.CodeKeyM:             "m",
	kt.CodeKeyN:             "n",
	kt.CodeKeyO:             "o",
	kt.CodeKeyP:             "p",
	kt.CodeKeyQ:             "q",
	kt.CodeKeyR:             "r",
	kt.CodeKeyS:             "s",
	kt.CodeKeyT:             "t",
	kt.CodeKeyU:             "u",
	kt.CodeKeyV:             "v",
	kt.CodeKeyW:             "w",
	kt.CodeKeyX:             "x",
	kt.CodeKeyY:             "y",
	kt.CodeKeyZ:             "z",
	kt.CodeMinus:            "-",
	kt.CodeNumpadSubtract:   "-",
	kt.CodePeriod:           ".",
	kt.CodeNumpadDecimal:    ".",
	kt.CodeQuote:            "'",
	kt.CodeSemicolon:        ";",
	kt.CodeSlash:            "/",
	kt.CodeNumpadDivide:     "/",
	kt.CodeSpace:            " ",
	kt.CodeTab:              "\u0009",
	kt.CodeBackspace:        "\u0008",
	kt.CodeNumpadBackspace:  "\u0008",
	kt.CodeEnter:            "\u000d",
	kt.CodeNumpadEnter:      "\u0003",
	kt.CodeDelete:           "\u007f",
	kt.CodeInsert:           "\uf727",
	kt.CodeHome:             "\uf729",
	kt.CodeEnd:              "\uf72b",
	kt.CodePageDown:         "\uf72d",
	kt.CodePageUp:           "\uf72c",
	kt.CodePrintScreen:      "\uf72e",
	kt.CodeScrollLock:       "\uf72f",
	kt.CodeArrowDown:        "\uf701",
	kt.CodeArrowLeft:        "\uf702",
	kt.CodeArrowRight:       "\uf703",
	kt.CodeArrowUp:          "\uf700",
	kt.CodeEscape:           "\u001b",
	kt.CodePause:            "\uf730",
	kt.CodeContextMenu:      "\uf735",
	kt.CodeNumpadAdd:        "+",
	kt.CodeNumpadComma:      ",",
	kt.CodeNumpadMultiply:   "*",
	kt.CodeNumpadStar:       "*",
	kt.CodeNumpadHash:       "#",
	kt.CodeNumpadParenLeft:  "(",
	kt.CodeNumpadParenRight: ")",
	kt.CodeHelp:             "\uf746",
	kt.CodeFind:             "\uf745",
	kt.CodeSelect:           "\uf741",
	kt.CodeUndo:             "\uf743",
	kt.CodeF1:               "\uf704",
	kt.CodeF2:               "\uf705",
	kt.CodeF3:               "\uf706",
	kt.CodeF4:               "\uf707",
	kt.CodeF5:               "\uf708",
	kt.CodeF6:               "\uf709",
	kt.CodeF7:               "\uf70a",
	kt.CodeF8:               "\uf70b",
	kt.CodeF9:               "\uf70c",
	kt.CodeF10:              "\uf70d",
	kt.CodeF11:              "\uf70e",
	kt.CodeF12:              "\uf70f",
	kt.CodeF13:              "\uf710",
	kt.CodeF14:              "\uf711",
	kt.CodeF15:              "\uf712",
	kt.CodeF16:              "\uf713",
	kt.CodeF17:              "\uf714",
	kt.CodeF18:              "\uf715",
	kt.CodeF19:              "\uf716",
	kt.CodeF20:              "\uf717",
	kt.CodeF21:              "\uf718",
	kt.CodeF22:              "\uf719",
	kt.CodeF23:              "\uf71a",
	kt.CodeF24:              "\uf71b",
	kt.CodeF25:              "\uf71c",
	kt.CodeF26:              "\uf71d",
	kt.CodeF27:              "\uf71e",
	kt.CodeF28:              "\uf71f",
	kt.CodeF29:              "\uf720",
	kt.CodeF30:              "\uf721",
	kt.CodeF31:              "\uf722",
	kt.CodeF32:              "\uf723",
	kt.CodeF33:              "\uf724",
	kt.CodeF34:              "\uf725",
	kt.CodeF35:              "\uf726",
}

var namedKeyEquivalents = map[kt.NamedKey]string{
	kt.NamedKeyEnter:       "\u000d",
	kt.NamedKeyTab:         "\u0009",
	kt.NamedKeyArrowDown:   "\uf701",
	kt.NamedKeyArrowLeft:   "\uf702",
	kt.NamedKeyArrowRight:  "\uf703",
	kt.NamedKeyArrowUp:     "\uf700",
	kt.NamedKeyEnd:         "\uf72b",
	kt.NamedKeyHome:        "\uf729",
	kt.NamedKeyPageDown:    "\uf72d",
	kt.NamedKeyPageUp:      "\uf72c",
	kt.NamedKeyBackspace:   "\u0008",
	kt.NamedKeyDelete:      "\u007f",
	kt.NamedKeyInsert:      "\uf727",
	kt.NamedKeyRedo:        "\uf744",
	kt.NamedKeyUndo:        "\uf743",
	kt.NamedKeyContextMenu: "\uf735",
	kt.NamedKeyEscape:      "\u001b",
	kt.NamedKeyFind:        "\uf745",
	kt.NamedKeyHelp:        "\uf746",
	kt.NamedKeyPause:       "\uf730",
	kt.NamedKeySelect:      "\uf741",
	kt.NamedKeyPrintScreen: "\uf72e",
	kt.NamedKeyScrollLock:  "\uf72f",
	kt.NamedKeyF1:          "\uf704",
	kt.NamedKeyF2:          "\uf705",
	kt.NamedKeyF3:          "\uf706",
	kt.NamedKeyF4:          "\uf707",
	kt.NamedKeyF5:          "\uf708",
	kt.NamedKeyF6:          "\uf709",
	kt.NamedKeyF7:          "\uf70a",
	kt.NamedKeyF8:          "\uf70b",
	kt.NamedKeyF9:          "\uf70c",
	kt.NamedKeyF10:         "\uf70d",
	kt.NamedKeyF11:         "\uf70e",
	kt.NamedKeyF12:         "\uf70f",
	kt.NamedKeyF13:         "\uf710",
	kt.NamedKeyF14:         "\uf711",
	kt.NamedKeyF15:         "\uf712",
	kt.NamedKeyF16:         "\uf713",
	kt.NamedKeyF17:         "\uf714",
	kt.NamedKeyF18:         "\uf715",
	kt.NamedKeyF19:         "\uf716",
	kt.NamedKeyF20:         "\uf717",
	kt.NamedKeyF21:         "\uf718",
	kt.NamedKeyF22:         "\uf719",
	kt.NamedKeyF23:         "\uf71a",
	kt.NamedKeyF24:         "\uf71b",
	kt.NamedKeyF25:         "\uf71c",
	kt.NamedKeyF26:         "\uf71d",
	kt.NamedKeyF27:         "\uf71e",
	kt.NamedKeyF28:         "\uf71f",
	kt.NamedKeyF29:         "\uf720",
	kt.NamedKeyF30:         "\uf721",
	kt.NamedKeyF31:         "\uf722",
	kt.NamedKeyF32:         "\uf723",
	kt.NamedKeyF33:         "\uf724",
	kt.NamedKeyF34:         "\uf725",
	kt.NamedKeyF35:         "\uf726",
}

func codeIsNumpad(code kt.Code) bool {
	switch code {
	case kt.CodeNumpad0,
		kt.CodeNumpad1,
		kt.CodeNumpad2,
		kt.CodeNumpad3,
		kt.CodeNumpad4,
		kt.CodeNumpad5,
		kt.CodeNumpad6,
		kt.CodeNumpad7,
		kt.CodeNumpad8,
		kt.CodeNumpad9,
		kt.CodeNumpadAdd,
		kt.CodeNumpadBackspace,
		kt.CodeNumpadClear,
		kt.CodeNumpadClearEntry,
		kt.CodeNumpadComma,
		kt.CodeNumpadDecimal,
		kt.CodeNumpadDivide,
		kt.CodeNumpadEnter,
		kt.CodeNumpadEqual,
		kt.CodeNumpadHash,
		kt.CodeNumpadMemoryAdd,
		kt.CodeNumpadMemoryClear,
		kt.CodeNumpadMemoryRecall,
		kt.CodeNumpadMemoryStore,
		kt.CodeNumpadMemorySubtract,
		kt.CodeNumpadMultiply,
		kt.CodeNumpadParenLeft,
		kt.CodeNumpadParenRight,
		kt.CodeNumpadStar,
		kt.CodeNumpadSubtract:
		return true
	}
	return false
}
