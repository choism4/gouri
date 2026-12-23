// Copyright sublime_fuzzy contributors
// SPDX-License-Identifier: Apache-2.0
// Translated from sublime_fuzzy 0.7.0, src/matching.rs. Match indices omitted.
package sublimefuzzy

type match struct {
	first, run, score int
	found             bool
}

func (m *match) extend(next match) {
	if !next.found {
		m.found = false
		return
	}
	m.score += next.score
	if gap := next.first - m.first - 1; gap == 0 {
		m.run += next.run + 1
		m.score += m.run * 8
	} else {
		m.run = 0
		m.score -= gap * 4
	}
}
