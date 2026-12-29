// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package shellencoding

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
)

// ISO-2022-JP switches indexes with a three-byte escape. The web decoder
// recognizes Roman and half-width Katakana and rejects consecutive escapes
// without text between them. JIS X 0208 uses the same table as EUC-JP.
func decodeISO2022JP(src []byte) (string, error) {
	const (
		ascii = iota
		roman
		katakana
		jis
	)
	var out strings.Builder
	out.Grow(len(src))
	t := tableReader{decoder: japanese.EUCJP.NewDecoder()}
	mode := ascii
	shifted := false
	for len(src) > 0 {
		c := src[0]
		src = src[1:]
		if c == 0x1b {
			next := -1
			if len(src) >= 2 {
				switch string(src[:2]) {
				case "(B":
					next = ascii
				case "(J":
					next = roman
				case "(I":
					next = katakana
				case "$@", "$B":
					next = jis
				}
			}
			if next < 0 {
				out.WriteRune(utf8.RuneError)
				shifted = false
				continue
			}
			if shifted {
				out.WriteRune(utf8.RuneError)
			}
			shifted = true
			mode = next
			src = src[2:]
			continue
		}
		shifted = false
		switch mode {
		case ascii, roman:
			switch {
			case c > 0x7f || c == 14 || c == 15:
				out.WriteRune(utf8.RuneError)
			case mode == roman && c == '\\':
				out.WriteRune('¥')
			case mode == roman && c == '~':
				out.WriteRune('‾')
			default:
				out.WriteByte(c)
			}
		case katakana:
			if c >= 0x21 && c <= 0x5f {
				out.WriteRune(0xff61 + rune(c-0x21))
			} else {
				out.WriteRune(utf8.RuneError)
			}
		case jis:
			if c < 0x21 || c > 0x7e || len(src) == 0 || src[0] == 0x1b {
				out.WriteRune(utf8.RuneError)
				continue
			}
			trail := src[0]
			src = src[1:]
			if trail < 0x21 || trail > 0x7e || !t.write(&out, []byte{c + 0x80, trail + 0x80}) {
				out.WriteRune(utf8.RuneError)
			}
		}
	}
	return out.String(), nil
}
