// Copyright Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Shared Rust `{:?}` string formatter (str::escape_debug), moved from
// internal/port/tauricli/mobile/init.go so both tauricli and cargomobile2 reuse
// a single implementation without import cycles.

package util

import (
	"strconv"
	"strings"
	"unicode"
)

// rustDebugExtraEsc contains the 44 code-point ranges outside Unicode Mn/Me
// that rustc 1.98.1's str::escape_debug escapes as \u{...} (Grapheme_Extend
// marks in Mc/Cf/Lo/Sk plus Hangul filler / halfwidth marks).
var rustDebugExtraEsc = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x09be, 0x09be, 1}, {0x09d7, 0x09d7, 1},
		{0x0b3e, 0x0b3e, 1}, {0x0b57, 0x0b57, 1},
		{0x0bbe, 0x0bbe, 1}, {0x0bd7, 0x0bd7, 1},
		{0x0cc0, 0x0cc0, 1}, {0x0cc2, 0x0cc2, 1},
		{0x0cc7, 0x0cc8, 1}, {0x0cca, 0x0ccb, 1},
		{0x0cd5, 0x0cd6, 1}, {0x0d3e, 0x0d3e, 1},
		{0x0d57, 0x0d57, 1}, {0x0dcf, 0x0dcf, 1},
		{0x0ddf, 0x0ddf, 1}, {0x115f, 0x1160, 1},
		{0x1715, 0x1715, 1}, {0x1734, 0x1734, 1},
		{0x1b35, 0x1b35, 1}, {0x1b3b, 0x1b3b, 1},
		{0x1b3d, 0x1b3d, 1}, {0x1b43, 0x1b44, 1},
		{0x1baa, 0x1baa, 1}, {0x1bf2, 0x1bf3, 1},
		{0x302e, 0x302f, 1}, {0x3164, 0x3164, 1},
		{0xa953, 0xa953, 1}, {0xa9c0, 0xa9c0, 1},
		{0xff9e, 0xffa0, 1},
	},
	R32: []unicode.Range32{
		{0x111c0, 0x111c0, 1}, {0x11235, 0x11235, 1},
		{0x1133e, 0x1133e, 1}, {0x1134d, 0x1134d, 1},
		{0x11357, 0x11357, 1}, {0x114b0, 0x114b0, 1},
		{0x114bd, 0x114bd, 1}, {0x115af, 0x115af, 1},
		{0x116b6, 0x116b6, 1}, {0x11930, 0x11930, 1},
		{0x1193d, 0x1193d, 1}, {0x11f41, 0x11f41, 1},
		{0x16ff0, 0x16ff1, 1}, {0x1d165, 0x1d166, 1},
		{0x1d16d, 0x1d172, 1},
	},
}

// RustDebugQuote mirrors Rust's `format!("{s:?}")` for &str, matching
// rustc 1.98.1's str::escape_debug including combining marks (Unicode Mn/Me
// and rustDebugExtraEsc). Code points added after Go's Unicode tables
// still follow Go's unicode package.
func RustDebugQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case 0:
			b.WriteString(`\0`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		default:
			if r >= 0x20 && r <= 0x7e {
				b.WriteRune(r)
			} else if unicode.IsPrint(r) && !unicode.In(r, unicode.Mn, unicode.Me, rustDebugExtraEsc) {
				b.WriteRune(r)
			} else {
				b.WriteString(`\u{`)
				b.WriteString(strconv.FormatInt(int64(r), 16))
				b.WriteByte('}')
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
