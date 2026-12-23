// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/app/identifier.rs (tests).

package app

import "testing"

func TestCheckIdentifierSyntaxCorrect(t *testing.T) {
	inputs := []string{
		"com.example",
		"t2900.e1.s709.t1000",
		"kotlin.com",
		"java.test",
		"synchronized2.com",
		"com.tauri-apps.dev",
		"com-tauri.apps_demo.core",
	}
	for _, input := range inputs {
		if err := CheckIdentifierSyntax(input); err != nil {
			t.Errorf("CheckIdentifierSyntax(%q) returned unexpected error: %v", input, err)
		}
	}
}

func TestCheckIdentifierSyntaxError(t *testing.T) {
	cases := []struct {
		input string
		want  IdentifierError
	}{
		{"ラスト.テスト", IdentifierError{Kind: IdentifierErrNotASCIIAlphanumeric, BadChars: []rune{'ラ', 'ス', 'ト'}}},
		{"test.digits.87", IdentifierError{Kind: IdentifierErrStartsWithDigit, Label: "87"}},
		{"", IdentifierError{Kind: IdentifierErrEmpty}},
		{".bad.dot.syntax", IdentifierError{Kind: IdentifierErrStartsOrEndsWithADot}},
		{"com.kotlin", IdentifierError{Kind: IdentifierErrReservedPackageName, PackageName: "kotlin"}},
		{"some.identifier.catch.com", IdentifierError{Kind: IdentifierErrReservedKeyword, Keyword: "catch"}},
		{"com..empty.label", IdentifierError{Kind: IdentifierErrEmptyLabel}},
	}
	for _, tc := range cases {
		err := CheckIdentifierSyntax(tc.input)
		if err == nil {
			t.Errorf("CheckIdentifierSyntax(%q) = nil, want %q", tc.input, tc.want.Error())
			continue
		}
		if err.Error() != tc.want.Error() {
			t.Errorf("CheckIdentifierSyntax(%q) = %q, want %q", tc.input, err.Error(), tc.want.Error())
		}
	}
}
