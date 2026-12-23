// Copyright heck contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from heck 0.5.0, src/kebab.rs (tests).

package heck

import "testing"

func TestToKebabCase(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"test1", "CamelCase", "camel-case"},
		{"test2", "This is Human case.", "this-is-human-case"},
		{"test3", "MixedUP CamelCase, with some Spaces", "mixed-up-camel-case-with-some-spaces"},
		{"test4", "mixed_up_ snake_case with some _spaces", "mixed-up-snake-case-with-some-spaces"},
		{"test5", "kebab-case", "kebab-case"},
		{"test6", "SHOUTY_SNAKE_CASE", "shouty-snake-case"},
		{"test7", "snake_case", "snake-case"},
		{"test8", "this-contains_ ALLKinds OfWord_Boundaries", "this-contains-all-kinds-of-word-boundaries"},
		{"test9", "XΣXΣ baﬄe", "xσxς-baﬄe"},
		{"test10", "XMLHttpRequest", "xml-http-request"},
		{"test11", "لِنَذْهَبْ إِلَى السِّيْنَمَا", "لِنَذْهَبْ-إِلَى-السِّيْنَمَا"},
		{"test12", "ファイルを読み込み", "ファイルを読み込み"},
		{"test13", "祝你一天过得愉快", "祝你一天过得愉快"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ToKebabCase(tc.in); got != tc.want {
				t.Errorf("ToKebabCase(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
