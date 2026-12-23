// Copyright heck contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from heck 0.5.0, src/lib.rs.

package heck

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// wordMode tracks the case of the last cased character of the current word.
type wordMode int

const (
	// boundary means no lowercase or uppercase characters since the previous word boundary.
	boundary wordMode = iota
	// lowercaseMode means the previous cased character in the current word is lowercase.
	lowercaseMode
	// uppercaseMode means the previous cased character in the current word is uppercase.
	uppercaseMode
)

// isAlphanumeric mirrors Rust's char::is_alphanumeric (Unicode Alphabetic | Numeric):
// Alphabetic = L | Nl | Other_Alphabetic; Numeric = N.
func isAlphanumeric(r rune) bool {
	return unicode.In(r, unicode.L, unicode.N, unicode.Other_Alphabetic)
}

func isLower(r rune) bool {
	return unicode.In(r, unicode.Ll, unicode.Other_Lowercase)
}

func isUpper(r rune) bool {
	return unicode.In(r, unicode.Lu, unicode.Other_Uppercase)
}

func transform(s string, withWord func(string, *strings.Builder), writeBoundary func(*strings.Builder)) string {
	var b strings.Builder
	firstWord := true

	for _, word := range splitNonAlphanumeric(s) {
		if word == "" {
			continue
		}
		initIdx := 0
		mode := boundary

		for i := 0; i < len(word); {
			r, size := utf8.DecodeRuneInString(word[i:])
			nextI := i + size
			if nextI < len(word) {
				next, _ := utf8.DecodeRuneInString(word[nextI:])
				nextMode := mode
				if isLower(r) {
					nextMode = lowercaseMode
				} else if isUpper(r) {
					nextMode = uppercaseMode
				}

				// Word boundary after if current is not uppercase and next is uppercase.
				if nextMode == lowercaseMode && isUpper(next) {
					if !firstWord {
						writeBoundary(&b)
					}
					withWord(word[initIdx:nextI], &b)
					firstWord = false
					initIdx = nextI
					mode = boundary
					// Otherwise if current and previous are uppercase and next is lowercase, word boundary before.
				} else if mode == uppercaseMode && isUpper(r) && isLower(next) {
					if !firstWord {
						writeBoundary(&b)
					} else {
						firstWord = false
					}
					withWord(word[initIdx:i], &b)
					initIdx = i
					mode = boundary
					// Otherwise no word boundary, just update the mode.
				} else {
					mode = nextMode
				}
			} else {
				// Collect trailing characters as a word.
				if !firstWord {
					writeBoundary(&b)
				} else {
					firstWord = false
				}
				withWord(word[initIdx:], &b)
				break
			}
			i = nextI
		}
	}

	return b.String()
}

func splitNonAlphanumeric(s string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !isAlphanumeric(r) {
			parts = append(parts, s[start:i])
			start = i + size
		}
		i += size
	}
	parts = append(parts, s[start:])
	return parts
}

func lowercase(s string, b *strings.Builder) {
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		nextI := i + size
		if r == 'Σ' && nextI == len(s) {
			b.WriteRune('ς')
		} else if mapped, ok := specialLower[r]; ok {
			b.WriteString(mapped)
		} else {
			b.WriteRune(unicode.ToLower(r))
		}
		i = nextI
	}
}

func uppercase(s string, b *strings.Builder) {
	for _, r := range s {
		if mapped, ok := specialUpper[r]; ok {
			b.WriteString(mapped)
		} else {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
}

func capitalize(s string, b *strings.Builder) {
	if s == "" {
		return
	}
	r, size := utf8.DecodeRuneInString(s)
	if mapped, ok := specialUpper[r]; ok {
		b.WriteString(mapped)
	} else {
		b.WriteRune(unicode.ToUpper(r))
	}
	if size < len(s) {
		lowercase(s[size:], b)
	}
}
