// Copyright 2019 The keyboard-types contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from keyboard-types 0.8.3, src/code.rs and src/lib.rs (Default).
// Variant constants and string tables are generated into code_tables.go by
// gen_tables.py.

package keyboardtypes

import "fmt"

// Code represents a physical key code (W3C UI Events KeyboardEvent.code).
type Code uint16

// DefaultCode returns Code::default() (CodeUnidentified).
func DefaultCode() Code { return CodeUnidentified }

// UnrecognizedCodeError is returned when parsing an unknown Code string.
type UnrecognizedCodeError struct{}

func (UnrecognizedCodeError) Error() string { return "Unrecognized code" }

// String implements Display for Code.
func (c Code) String() string {
	if int(c) < len(codeNames) {
		return codeNames[c]
	}
	return fmt.Sprintf("Code(%d)", c)
}

// ParseCode implements case-sensitive FromStr for Code.
func ParseCode(s string) (Code, error) {
	if c, ok := codeFromStr[s]; ok {
		return c, nil
	}
	return 0, UnrecognizedCodeError{}
}
