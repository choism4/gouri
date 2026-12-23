// Copyright heck contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Tests for multi-character Unicode SpecialCasing mappings and Other_Lowercase.

package heck

import "testing"

func TestSpecialCasingAndOtherLowercase(t *testing.T) {
	cases := []struct {
		in    string
		snake string
		kebab string
		title string
	}{
		{"ß", "ß", "ß", "SS"},
		{"İ", "i\u0307", "i\u0307", "İ"},
		{"ﬁ", "ﬁ", "ﬁ", "FI"},
		{"ŉ", "ŉ", "ŉ", "ʼN"},
		{"ΐ", "ΐ", "ΐ", "Ι\u0308\u0301"},
		// Other_Lowercase: U+00AA 'ª' before 'A' causes word boundary in Rust.
		{"ªA", "ª_a", "ª-a", "ª A"},
	}
	for _, tc := range cases {
		if got := ToSnakeCase(tc.in); got != tc.snake {
			t.Errorf("ToSnakeCase(%q) = %q, want %q", tc.in, got, tc.snake)
		}
		if got := ToKebabCase(tc.in); got != tc.kebab {
			t.Errorf("ToKebabCase(%q) = %q, want %q", tc.in, got, tc.kebab)
		}
		if got := ToTitleCase(tc.in); got != tc.title {
			t.Errorf("ToTitleCase(%q) = %q, want %q", tc.in, got, tc.title)
		}
	}
}
