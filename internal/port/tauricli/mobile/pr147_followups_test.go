// Copyright Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package mobile

import (
	"testing"
)

// TestRustDebugExtraEsc covers the extra code-point ranges outside Unicode
// Mn/Me that rustc's str::escape_debug escapes as \u{...} (PR #147 follow-up).
func TestRustDebugExtraEsc(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"a\u09beb", `"a\u{9be}b"`},
		{"a\u115fb", `"a\u{115f}b"`},
		{"a\u3164b", `"a\u{3164}b"`},
		{"a\uff9eb", `"a\u{ff9e}b"`},
		{"a\U0001d165b", `"a\u{1d165}b"`},
		{"a\U00016ff0b", `"a\u{16ff0}b"`},
	}
	for _, tc := range cases {
		if got := rustDebugQuote(tc.in); got != tc.want {
			t.Errorf("rustDebugQuote(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
}
