// Copyright heck contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from heck 0.5.0, src/snake.rs (tests).

package heck

import "testing"

func TestToSnakeCase(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"test1", "CamelCase", "camel_case"},
		{"test2", "This is Human case.", "this_is_human_case"},
		{"test3", "MixedUP CamelCase, with some Spaces", "mixed_up_camel_case_with_some_spaces"},
		{"test4", "mixed_up_ snake_case with some _spaces", "mixed_up_snake_case_with_some_spaces"},
		{"test5", "kebab-case", "kebab_case"},
		{"test6", "SHOUTY_SNAKE_CASE", "shouty_snake_case"},
		{"test7", "snake_case", "snake_case"},
		{"test8", "this-contains_ ALLKinds OfWord_Boundaries", "this_contains_all_kinds_of_word_boundaries"},
		{"test9", "XΣXΣ baﬄe", "xσxς_baﬄe"},
		{"test10", "XMLHttpRequest", "xml_http_request"},
		{"test11", "FIELD_NAME11", "field_name11"},
		{"test12", "99BOTTLES", "99bottles"},
		{"test13", "FieldNamE11", "field_nam_e11"},
		{"test14", "abc123def456", "abc123def456"},
		{"test16", "abc123DEF456", "abc123_def456"},
		{"test17", "abc123Def456", "abc123_def456"},
		{"test18", "abc123DEf456", "abc123_d_ef456"},
		{"test19", "ABC123def456", "abc123def456"},
		{"test20", "ABC123DEF456", "abc123def456"},
		{"test21", "ABC123Def456", "abc123_def456"},
		{"test22", "ABC123DEf456", "abc123d_ef456"},
		{"test23", "ABC123dEEf456FOO", "abc123d_e_ef456_foo"},
		{"test24", "abcDEF", "abc_def"},
		{"test25", "ABcDE", "a_bc_de"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ToSnakeCase(tc.in); got != tc.want {
				t.Errorf("ToSnakeCase(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if got := ToSnekCase(tc.in); got != tc.want {
				t.Errorf("ToSnekCase(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
