// Copyright heck contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from heck 0.5.0, src/title.rs (tests).

package heck

import "testing"

func TestToTitleCase(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"test1", "CamelCase", "Camel Case"},
		{"test2", "This is Human case.", "This Is Human Case"},
		{"test3", "MixedUP CamelCase, with some Spaces", "Mixed Up Camel Case With Some Spaces"},
		{"test4", "mixed_up_ snake_case, with some _spaces", "Mixed Up Snake Case With Some Spaces"},
		{"test5", "kebab-case", "Kebab Case"},
		{"test6", "SHOUTY_SNAKE_CASE", "Shouty Snake Case"},
		{"test7", "snake_case", "Snake Case"},
		{"test8", "this-contains_ ALLKinds OfWord_Boundaries", "This Contains All Kinds Of Word Boundaries"},
		{"test9", "XΣXΣ baﬄe", "Xσxς Baﬄe"},
		{"test10", "XMLHttpRequest", "Xml Http Request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ToTitleCase(tc.in); got != tc.want {
				t.Errorf("ToTitleCase(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
