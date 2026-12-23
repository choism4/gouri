// Copyright sublime_fuzzy contributors
// SPDX-License-Identifier: Apache-2.0
// Translated from sublime_fuzzy 0.7.0, src/search.rs. Default scores only.
package sublimefuzzy

// BestMatchScore keeps only the score and presence needed by device selection.
func BestMatchScore(query, target string) (int, bool) {
	q, t := chars(query, true), chars(target, false)
	if len(q) == 0 || len(q) > len(t) {
		return 0, false
	}
	type key struct{ i, j, run int }
	memo := make(map[key]match)
	var best func(int, int, int) match
	best = func(i, from, run int) match {
		var winner match
		for j := from; j <= len(t)-(len(q)-i); j++ {
			if q[i].lower != t[j].lower {
				continue
			}
			n := 0
			if j == from && i > 0 {
				n = run + 1
			}
			k := key{i, j, n}
			m, ok := memo[k]
			if !ok {
				m = match{first: j, run: n, score: n * 8, found: true}
				if t[j].start {
					m.score += 72
				}
				if t[j].original == q[i].original {
					m.score += 8
				}
				// Rust selects the best suffix before applying the distance penalty.
				if i+1 < len(q) {
					m.extend(best(i+1, j+1, n))
				}
				memo[k] = m
			}
			if m.found && (!winner.found || m.score >= winner.score) {
				winner = m
			}
		}
		return winner
	}
	m := best(0, 0, 0)
	return m.score, m.found
}
