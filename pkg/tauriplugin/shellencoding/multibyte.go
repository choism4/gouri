// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package shellencoding

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
)

// A failed lookup in these web indexes does not consume an ASCII trail.
// Big5 includes four entries with two code points, so preserve the entire
// decoded unit, not just its first rune.
func multibyte(name string, enc encoding.Encoding) func([]byte) (string, error) {
	return func(src []byte) (string, error) {
		t := tableReader{decoder: enc.NewDecoder()}
		var out strings.Builder
		out.Grow(len(src))
		for len(src) != 0 {
			lead := src[0]
			if lead < 0x80 {
				out.WriteByte(lead)
				src = src[1:]
				continue
			}
			n := 2
			switch name {
			case "shift_jis":
				switch {
				case lead == 0x80:
					out.WriteRune(0x80)
					src = src[1:]
					continue
				case 0xa1 <= lead && lead <= 0xdf:
					out.WriteRune(0xff61 + rune(lead-0xa1))
					src = src[1:]
					continue
				case 0xf0 <= lead && lead <= 0xf9 && len(src) > 1:
					// The Shift_JIS user-defined range has 188 entries per lead.
					trail := src[1]
					if 0x40 <= trail && trail <= 0xfc && trail != 0x7f {
						index := rune(lead-0xf0)*188 + rune(trail-0x40)
						if trail >= 0x80 {
							index--
						}
						out.WriteRune(0xe000 + index)
						src = src[2:]
						continue
					}
				case lead == 0xa0 || lead > 0xfc:
					n = 1
				}
			case "euc-jp":
				switch {
				case lead == 0x8f && len(src) > 1 && src[1] >= 0xa1 && src[1] <= 0xfe:
					n = 3
				case lead != 0x8f && lead != 0x8e && (lead < 0xa1 || lead == 0xff):
					n = 1
				}
			case "big5":
				if lead == 0x80 || lead == 0xff {
					n = 1
				}
			}
			if len(src) < n {
				out.WriteRune(utf8.RuneError)
				break
			}
			if n == 1 || !t.write(&out, src[:n]) {
				out.WriteRune(utf8.RuneError)
				if src[n-1] < 0x80 {
					n--
				}
			}
			src = src[n:]
		}
		return out.String(), nil
	}
}
