package tauricmd

import (
	"cmp"
	"unicode/utf16"
)

const osFamily = "Windows"

type osUnit = uint16

// Rust orders OsStr by WTF-8 bytes. Compare code points, combining
// surrogate pairs and leaving isolated surrogates in their own range.
func compareOSStrings(a, b OSString) int {
	next := func(s OSString) (rune, OSString) {
		if len(s) >= 2 && s[0] >= 0xd800 && s[0] <= 0xdbff && s[1] >= 0xdc00 && s[1] <= 0xdfff {
			return utf16.DecodeRune(rune(s[0]), rune(s[1])), s[2:]
		}
		return rune(s[0]), s[1:]
	}
	for len(a) > 0 && len(b) > 0 {
		x, tail := next(a)
		y, rest := next(b)
		if x != y {
			return cmp.Compare(x, y)
		}
		a, b = tail, rest
	}
	return cmp.Compare(len(a), len(b))
}
