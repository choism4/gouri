// Copyright sublime_fuzzy contributors
// SPDX-License-Identifier: Apache-2.0
// Translated from sublime_fuzzy 0.7.0, src/parsing.rs. Case-insensitive mode only.
package sublimefuzzy

import "unicode"

type occurrence struct {
	original, lower rune
	start           bool
}

// Rust zips the original string with its lowercased representation.
func chars(s string, query bool) []occurrence {
	orig := []rune(s)
	lower := make([]rune, 0, len(orig))
	for i, r := range orig {
		l := unicode.ToLower(r)
		if r == 'Σ' && cased(orig, i, -1) && !cased(orig, i, 1) {
			l = 'ς'
		}
		lower = append(lower, l)
		if r == 'İ' {
			lower = append(lower, '\u0307')
		}
	}
	var out []occurrence
	sep, upper, start := true, false, false
	for i, r := range orig {
		if query && unicode.IsSpace(r) {
			continue
		}
		word := unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.In(r, unicode.Other_Alphabetic)
		up := unicode.IsUpper(r) || unicode.In(r, unicode.Other_Uppercase)
		start = word && (sep || (!start && upper != up))
		sep, upper = !word, up
		out = append(out, occurrence{r, lower[i], start})
	}
	return out
}

func cased(s []rune, i, step int) bool {
	for i += step; i >= 0 && i < len(s); i += step {
		r := s[i]
		if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk) || r == '\'' || r == '’' {
			continue
		}
		return unicode.In(r, unicode.Lu, unicode.Ll, unicode.Lt, unicode.Other_Uppercase, unicode.Other_Lowercase)
	}
	return false
}
