// Copyright 2012-2014 The Rust Project Developers. See the COPYRIGHT
// file at the top-level directory of this distribution and at
// http://rust-lang.org/COPYRIGHT.
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from unicode-segmentation 1.13.3, src/grapheme.rs
// (grapheme cluster boundary logic only; word, sentence, and chunked cursor
// APIs are omitted).
//
// Package unicodeseg translates the grapheme cluster boundary logic and tables
// from unicode-segmentation 1.13.3 (src/grapheme.rs and src/tables.rs, Unicode 17.0.0)
// with zero external Go dependencies.
package unicodeseg

import "unicode/utf8"

// GraphemeCat mirrors unicode_segmentation::tables::grapheme::GraphemeCat.
type GraphemeCat uint8

const (
	GC_Any GraphemeCat = iota
	GC_CR
	GC_Control
	GC_Extend
	GC_Extended_Pictographic
	GC_InCB_Consonant
	GC_L
	GC_LF
	GC_LV
	GC_LVT
	GC_Prepend
	GC_Regional_Indicator
	GC_SpacingMark
	GC_T
	GC_V
	GC_ZWJ
)

// IsInCBExtend reports whether r has Indic_Conjunct_Break=Extend.
func IsInCBExtend(r rune) bool {
	return bsearchRangeTable(r, incbExtendTable)
}

func bsearchRangeTable(r rune, table [][2]rune) bool {
	lo, hi := 0, len(table)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		entry := table[mid]
		if entry[1] < r {
			lo = mid + 1
		} else if r < entry[0] {
			hi = mid
		} else {
			return true
		}
	}
	return false
}

// GraphemeCategory mirrors unicode_segmentation::tables::grapheme::grapheme_category.
func GraphemeCategory(r rune) (uint32, uint32, GraphemeCat) {
	idx := int(uint32(r) / graphemeCatLookupInterval)
	var start, end int
	if idx+2 <= len(graphemeCatLookup) {
		start = int(graphemeCatLookup[idx])
		end = int(graphemeCatLookup[idx+1]) + 1
	} else {
		start = graphemeCatFallbackLo
		end = graphemeCatFallbackHi
	}
	lower := uint32(idx) * graphemeCatLookupInterval
	upper := lower + graphemeCatLookupInterval - 1
	return bsearchRangeValueTable(r, graphemeCatTable[start:end], lower, upper)
}

func bsearchRangeValueTable(r rune, table []graphemeCatEntry, defaultLower, defaultUpper uint32) (uint32, uint32, GraphemeCat) {
	lo, hi := 0, len(table)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		entry := table[mid]
		if entry.hi < r {
			lo = mid + 1
		} else if r < entry.lo {
			hi = mid
		} else {
			return uint32(entry.lo), uint32(entry.hi), entry.cat
		}
	}
	// lo is the insertion index.
	retLo := defaultLower
	if lo > 0 {
		retLo = uint32(table[lo-1].hi) + 1
	}
	retHi := defaultUpper
	if lo < len(table) {
		retHi = uint32(table[lo].lo) - 1
	}
	return retLo, retHi, GC_Any
}

type pairResult uint8

const (
	pairNotBreak pairResult = iota
	pairBreak
	pairExtended
	pairInCBConsonant
	pairRegional
	pairEmoji
)

func checkPair(before, after GraphemeCat) pairResult {
	switch before {
	case GC_CR:
		if after == GC_LF {
			return pairNotBreak // GB3
		}
		return pairBreak // GB4
	case GC_Control, GC_LF:
		return pairBreak // GB4
	}
	switch after {
	case GC_Control, GC_CR, GC_LF:
		return pairBreak // GB5
	}
	switch {
	case before == GC_L && (after == GC_L || after == GC_V || after == GC_LV || after == GC_LVT):
		return pairNotBreak // GB6
	case (before == GC_LV || before == GC_V) && (after == GC_V || after == GC_T):
		return pairNotBreak // GB7
	case (before == GC_LVT || before == GC_T) && after == GC_T:
		return pairNotBreak // GB8
	case after == GC_Extend || after == GC_ZWJ:
		return pairNotBreak // GB9
	case after == GC_SpacingMark:
		return pairExtended // GB9a
	case before == GC_Prepend:
		return pairExtended // GB9b
	case after == GC_InCB_Consonant:
		return pairInCBConsonant // GB9c
	case before == GC_ZWJ && after == GC_Extended_Pictographic:
		return pairEmoji // GB11
	case before == GC_Regional_Indicator && after == GC_Regional_Indicator:
		return pairRegional // GB12, GB13
	default:
		return pairBreak // GB999
	}
}

type catCache struct {
	lo, hi uint32
	cat    GraphemeCat
}

func (c *catCache) category(r rune) GraphemeCat {
	if r <= 0x7E {
		if r >= 0x20 {
			return GC_Any
		}
		if r == '\n' {
			return GC_LF
		}
		if r == '\r' {
			return GC_CR
		}
		return GC_Control
	}
	u := uint32(r)
	if u < c.lo || u > c.hi {
		c.lo, c.hi, c.cat = GraphemeCategory(r)
	}
	return c.cat
}

// GraphemeIndex mirrors the item yielded by str::grapheme_indices.
type GraphemeIndex struct {
	Index int
	Str   string
}

// Graphemes splits s into grapheme clusters matching unicode_segmentation::UnicodeSegmentation::graphemes.
func Graphemes(s string, isExtended bool) []string {
	if s == "" {
		return nil
	}
	var out []string
	iterGraphemes(s, isExtended, func(_ int, cluster string) {
		out = append(out, cluster)
	})
	return out
}

// GraphemeIndices returns byte-indexed grapheme clusters matching str::grapheme_indices.
func GraphemeIndices(s string, isExtended bool) []GraphemeIndex {
	if s == "" {
		return nil
	}
	var out []GraphemeIndex
	iterGraphemes(s, isExtended, func(idx int, cluster string) {
		out = append(out, GraphemeIndex{Index: idx, Str: cluster})
	})
	return out
}

// GraphemeCount counts grapheme clusters in s matching graphemes(isExtended).count().
func GraphemeCount(s string, isExtended bool) int {
	if s == "" {
		return 0
	}
	n := 0
	iterGraphemes(s, isExtended, func(_ int, _ string) {
		n++
	})
	return n
}

func iterGraphemes(s string, isExtended bool, yield func(idx int, cluster string)) {
	var cache catCache
	cache.cat = GC_Control

	start := 0
	r, size := utf8.DecodeRuneInString(s)
	pos := size
	catBefore := cache.category(r)

	risCount := 0
	if catBefore == GC_Regional_Indicator {
		risCount = 1
	}

	for pos < len(s) {
		nextR, nextSize := utf8.DecodeRuneInString(s[pos:])
		catAfter := cache.category(nextR)

		var isBreak bool
		switch checkPair(catBefore, catAfter) {
		case pairNotBreak:
			isBreak = false
		case pairBreak:
			isBreak = true
		case pairExtended:
			isBreak = !isExtended
		case pairInCBConsonant:
			if !isExtended {
				isBreak = true
			} else {
				isBreak = handleInCBConsonant(s[:pos], &cache)
			}
		case pairRegional:
			isBreak = (risCount % 2) == 0
		case pairEmoji:
			isBreak = handleEmoji(s[:pos], &cache)
		}

		if isBreak {
			yield(start, s[start:pos])
			start = pos
		}

		pos += nextSize
		catBefore = catAfter
		if catBefore == GC_Regional_Indicator {
			risCount++
		} else {
			risCount = 0
		}
	}
	yield(start, s[start:])
}

// handleInCBConsonant implements GraphemeCursor::handle_incb_consonant on prefix s[:pos].
// Returns true for a break, false for no break.
func handleInCBConsonant(prefix string, cache *catCache) bool {
	linkerCount := 0
	for i := len(prefix); i > 0; {
		r, size := utf8.DecodeLastRuneInString(prefix[:i])
		i -= size
		if IsInCBLinker(r) {
			linkerCount++
		} else if IsInCBExtend(r) {
			// ignore InCB=Extend
		} else {
			return !(linkerCount > 0 && cache.category(r) == GC_InCB_Consonant)
		}
	}
	return true
}

// handleEmoji implements GraphemeCursor::handle_emoji on prefix s[:pos] for GB11.
// Returns true for a break, false for no break.
func handleEmoji(prefix string, cache *catCache) bool {
	i := len(prefix)
	if i == 0 {
		return true
	}
	r, size := utf8.DecodeLastRuneInString(prefix[:i])
	i -= size
	if cache.category(r) != GC_ZWJ {
		return true
	}
	for i > 0 {
		r, size = utf8.DecodeLastRuneInString(prefix[:i])
		i -= size
		switch cache.category(r) {
		case GC_Extend:
			continue
		case GC_Extended_Pictographic:
			return false
		default:
			return true
		}
	}
	return true
}
