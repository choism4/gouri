// Copyright The rust-url developers.
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0> or the MIT license
// <LICENSE-MIT or http://opensource.org/licenses/MIT>, at your
// option. This file may not be copied, modified, or distributed
// except according to those terms.
//
// Translated from idna 1.1.0 (src/uts46.rs, src/lib.rs) and
// idna_adapter 1.2.2 (src/lib.rs), using Unicode 18.0.0 tables
// generated from icu_normalizer 2.4.0 and icu_properties 2.4.0
// (see idna_table_gen.go and LICENSE-UNICODE).

package url

import (
	"bytes"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	punycodeDecodeMaxInputLen = 2000
	punycodeEncodeMaxInputLen = 1000
)

const (
	hangulSBase  uint32 = 0xAC00
	hangulLBase  uint32 = 0x1100
	hangulVBase  uint32 = 0x1161
	hangulTBase  uint32 = 0x11A7
	hangulLCount uint32 = 19
	hangulVCount uint32 = 21
	hangulTCount uint32 = 28
	hangulNCount uint32 = hangulVCount * hangulTCount
	hangulSCount uint32 = hangulLCount * hangulNCount
)

type asciiDenyList struct {
	lo, hi uint64
}

func (d asciiDenyList) has(b uint8) bool {
	if b < 64 {
		return (d.lo & (1 << b)) != 0
	}
	if b < 128 {
		return (d.hi & (1 << (b - 64))) != 0
	}
	return false
}

func (d asciiDenyList) with(b uint8) asciiDenyList {
	if b < 64 {
		d.lo |= 1 << b
	} else if b < 128 {
		d.hi |= 1 << (b - 64)
	}
	return d
}

func makeASCIIDenyList(denyGlyphless bool, deny string) asciiDenyList {
	var d asciiDenyList
	for b := uint8('A'); b <= 'Z'; b++ {
		d = d.with(b)
	}
	if denyGlyphless {
		for b := uint8(0); b <= ' '; b++ {
			d = d.with(b)
		}
		d = d.with(0x7F)
	}
	for i := 0; i < len(deny); i++ {
		d = d.with(deny[i])
	}
	return d
}

var (
	asciiDenyListEmpty = makeASCIIDenyList(false, "")
	asciiDenyListURL   = makeASCIIDenyList(true, "%#/:<>?@[\\]^|")
	asciiDenyListSTD3  = func() asciiDenyList {
		var d asciiDenyList
		for b := uint8(0); b < 128; b++ {
			if !((b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '-' || b == '.') {
				d = d.with(b)
			}
		}
		return d
	}()
)

// BidiClass masks matching idna_adapter 1.2.2.
const (
	bidiMaskRTL       uint16 = (1 << bidiR) | (1 << bidiAL) | (1 << bidiAN)
	bidiMaskFirst     uint16 = (1 << bidiL) | (1 << bidiR) | (1 << bidiAL)
	bidiMaskLastLTR   uint16 = (1 << bidiL) | (1 << bidiEN)
	bidiMaskLastRTL   uint16 = (1 << bidiR) | (1 << bidiAL) | (1 << bidiEN) | (1 << bidiAN)
	bidiMaskMiddleLTR uint16 = (1 << bidiL) | (1 << bidiEN) | (1 << bidiES) | (1 << bidiCS) | (1 << bidiET) | (1 << bidiON) | (1 << bidiBN) | (1 << bidiNSM)
	bidiMaskMiddleRTL uint16 = (1 << bidiR) | (1 << bidiAL) | (1 << bidiAN) | (1 << bidiEN) | (1 << bidiES) | (1 << bidiCS) | (1 << bidiET) | (1 << bidiON) | (1 << bidiBN) | (1 << bidiNSM)
)

const (
	joinMaskLeftOrDual  uint8 = (1 << joinLeft) | (1 << joinDual)
	joinMaskRightOrDual uint8 = (1 << joinRight) | (1 << joinDual)
)

// HyphensMode corresponds to idna::uts46::Hyphens.
type HyphensMode uint8

const (
	HyphensAllow HyphensMode = iota
	HyphensCheckFirstLast
	HyphensCheck
)

// Table lookup helpers (binary search over sorted generated tables).

func inRuneRanges(ranges []runeRange, cp uint32) bool {
	i := sort.Search(len(ranges), func(i int) bool {
		return ranges[i].hi >= cp
	})
	return i < len(ranges) && ranges[i].lo <= cp
}

func lookupRuneVal(ranges []runeValRange, cp uint32) uint8 {
	i := sort.Search(len(ranges), func(i int) bool {
		return ranges[i].hi >= cp
	})
	if i < len(ranges) && ranges[i].lo <= cp {
		return ranges[i].val
	}
	return 0
}

func lookupDecomp(cp uint32) ([]uint32, bool) {
	if cp >= hangulSBase && cp < hangulSBase+hangulSCount {
		sIdx := cp - hangulSBase
		l := hangulLBase + sIdx/hangulNCount
		v := hangulVBase + (sIdx%hangulNCount)/hangulTCount
		t := hangulTBase + sIdx%hangulTCount
		if t == hangulTBase {
			return []uint32{l, v}, true
		}
		return []uint32{l, v, t}, true
	}
	i := sort.Search(len(decompTable), func(i int) bool {
		return decompTable[i].cp >= cp
	})
	if i < len(decompTable) && decompTable[i].cp == cp {
		e := decompTable[i]
		return decompPool[int(e.off) : int(e.off)+int(e.n)], true
	}
	return nil, false
}

func lookupCompose(a, b uint32) (uint32, bool) {
	// Algorithmic Hangul composition.
	if a >= hangulLBase && a < hangulLBase+hangulLCount && b >= hangulVBase && b < hangulVBase+hangulVCount {
		return hangulSBase + ((a-hangulLBase)*hangulVCount+(b-hangulVBase))*hangulTCount, true
	}
	if a >= hangulSBase && a < hangulSBase+hangulSCount && (a-hangulSBase)%hangulTCount == 0 && b > hangulTBase && b < hangulTBase+hangulTCount {
		return a + (b - hangulTBase), true
	}
	i := sort.Search(len(composeTable), func(i int) bool {
		e := composeTable[i]
		if e.a != a {
			return e.a > a
		}
		return e.b >= b
	})
	if i < len(composeTable) && composeTable[i].a == a && composeTable[i].b == b {
		return composeTable[i].c, true
	}
	return 0, false
}

func lookupUTS46Map(cp uint32) (string, bool) {
	i := sort.Search(len(uts46MapTable), func(i int) bool {
		return uts46MapTable[i].cp >= cp
	})
	if i < len(uts46MapTable) && uts46MapTable[i].cp == cp {
		e := uts46MapTable[i]
		return uts46MapData[e.off : e.off+uint32(e.n)], true
	}
	return "", false
}

func lookupCCC(cp uint32) uint8       { return lookupRuneVal(cccRanges, cp) }
func isVirama(cp uint32) bool         { return inRuneRanges(viramaRanges, cp) }
func isMark(cp uint32) bool           { return inRuneRanges(markRanges, cp) }
func lookupBidiClass(cp uint32) uint8 { return lookupRuneVal(bidiRanges, cp) }
func lookupJoining(cp uint32) uint8   { return lookupRuneVal(joiningRanges, cp) }

// nfcNormalize decomposes, canonically reorders, and canonically composes input.
func nfcNormalize(input []rune) []rune {
	if len(input) == 0 {
		return nil
	}
	// Fast path: pure ASCII needs no normalization.
	allASCII := true
	for _, r := range input {
		if r >= 0x80 {
			allASCII = false
			break
		}
	}
	if allASCII {
		return input
	}

	// Step 1: NFD decompose.
	nfd := make([]rune, 0, len(input))
	for _, r := range input {
		cp := uint32(r)
		if dec, ok := lookupDecomp(cp); ok {
			for _, d := range dec {
				nfd = append(nfd, rune(d))
			}
		} else {
			nfd = append(nfd, r)
		}
	}

	// Step 2: Canonical ordering algorithm (stable sort by CCC between starters).
	for i := 0; i < len(nfd); {
		if lookupCCC(uint32(nfd[i])) == 0 {
			i++
			continue
		}
		j := i + 1
		for j < len(nfd) && lookupCCC(uint32(nfd[j])) != 0 {
			j++
		}
		// Insertion sort (runs are tiny and preserves stability).
		for p := i + 1; p < j; p++ {
			r := nfd[p]
			c := lookupCCC(uint32(r))
			q := p
			for q > i && lookupCCC(uint32(nfd[q-1])) > c {
				nfd[q] = nfd[q-1]
				q--
			}
			nfd[q] = r
		}
		i = j
	}

	// Step 3: Canonical composition (Unicode Standard Section 3.11).
	starterPos := 0
	starter := uint32(nfd[0])
	starterCCC := lookupCCC(starter)
	compLen := 1
	for i := 1; i < len(nfd); i++ {
		ch := uint32(nfd[i])
		chCCC := lookupCCC(ch)
		if starterCCC == 0 {
			if comp, ok := lookupCompose(starter, ch); ok && (compLen == starterPos+1 || lastCCCBefore(nfd, starterPos, compLen) < chCCC) {
				starter = comp
				nfd[starterPos] = rune(comp)
				continue
			}
		}
		if chCCC == 0 {
			starterPos = compLen
			starter = ch
			starterCCC = 0
		}
		nfd[compLen] = rune(ch)
		compLen++
	}
	return nfd[:compLen]
}

// lastCCCBefore returns the CCC of the last character in nfd[starterPos+1:compLen],
// or -1 if empty. Used to implement the blocked check in NFC composition.
func lastCCCBefore(nfd []rune, starterPos, compLen int) uint8 {
	if compLen <= starterPos+1 {
		return 0
	}
	return lookupCCC(uint32(nfd[compLen-1]))
}

// mapAndNormalizeRunes mirrors icu_normalizer Uts46MapperBorrowed::map_normalize (ignore=true)
// and normalize_validate (ignore=false).
func mapAndNormalizeRunes(input []rune, ignoreIgnored bool) []rune {
	mapped := make([]rune, 0, len(input))
	for _, r := range input {
		cp := uint32(r)
		if cp < 0x80 {
			if cp >= 'A' && cp <= 'Z' {
				mapped = append(mapped, rune(cp+0x20))
			} else {
				mapped = append(mapped, r)
			}
			continue
		}
		if inRuneRanges(ignoredRanges, cp) {
			if !ignoreIgnored {
				mapped = append(mapped, utf8.RuneError)
			}
			continue
		}
		if inRuneRanges(disallowedRanges, cp) {
			mapped = append(mapped, utf8.RuneError)
			continue
		}
		if s, ok := lookupUTS46Map(cp); ok {
			for _, mr := range s {
				mapped = append(mapped, mr)
			}
			continue
		}
		mapped = append(mapped, r)
	}
	return nfcNormalize(mapped)
}

func mapAndNormalizeBytes(input []byte, ignoreIgnored bool) []rune {
	runes := make([]rune, 0, len(input))
	for len(input) > 0 {
		r, sz := utf8.DecodeRune(input)
		runes = append(runes, r)
		input = input[sz:]
	}
	return mapAndNormalizeRunes(runes, ignoreIgnored)
}

func hasPunycodePrefixBytes(s []byte) bool {
	if len(s) < 4 {
		return false
	}
	return (s[0]|0x20) == 'x' && (s[1]|0x20) == 'n' && s[2] == '-' && s[3] == '-'
}

func hasPunycodePrefixRunes(s []rune) bool {
	return len(s) >= 4 && s[0] == 'x' && s[1] == 'n' && s[2] == '-' && s[3] == '-'
}

func isPassthroughASCIILabel(label []byte) bool {
	if len(label) >= 4 && label[2] == '-' && label[3] == '-' {
		return false
	}
	if len(label) == 0 {
		return true
	}
	first := label[0]
	if first < 'a' || first > 'z' {
		return false
	}
	for _, b := range label[1:] {
		if (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '-' {
			continue
		}
		return false
	}
	return label[len(label)-1] != '-'
}

func splitASCIIFastPathPrefix(label []byte) ([]byte, []byte) {
	for i, b := range label {
		if b >= 0x80 {
			if i == 0 {
				return nil, label
			}
			return label[:i-1], label[i-1:]
		}
	}
	return label, nil
}

func applyASCIIDenyListToLowerUnicode(r rune, deny asciiDenyList) rune {
	if r >= 0 && r < 128 && deny.has(uint8(r)) {
		return utf8.RuneError
	}
	return r
}

func applyASCIIDenyListToPotentialUpperASCII(b byte, deny asciiDenyList) rune {
	if !deny.has(b) {
		return rune(b)
	}
	if b >= 'A' && b <= 'Z' {
		return rune(b + 0x20)
	}
	return utf8.RuneError
}

func allRunesASCII(s []rune) bool {
	for _, r := range s {
		if r >= 0x80 {
			return false
		}
	}
	return true
}

type alreadyASCIILabelKind uint8

const (
	labelOther alreadyASCIILabelKind = iota
	labelMixedCaseASCII
	labelMixedCasePunycode
)

type alreadyASCIILabel struct {
	kind  alreadyASCIILabelKind
	bytes []byte
}

func uts46CheckHyphens(label []rune, allowThirdFourth, failFast bool, hadErrors *bool) bool {
	if len(label) > 0 && label[0] == '-' {
		if failFast {
			return true
		}
		*hadErrors = true
		label[0] = utf8.RuneError
	}
	if len(label) > 0 && label[len(label)-1] == '-' {
		if failFast {
			return true
		}
		*hadErrors = true
		label[len(label)-1] = utf8.RuneError
	}
	if allowThirdFourth {
		return false
	}
	if len(label) >= 4 && label[2] == '-' && label[3] == '-' {
		if failFast {
			return true
		}
		*hadErrors = true
		label[2] = utf8.RuneError
		label[3] = utf8.RuneError
	}
	return false
}

func uts46HasAppropriatelyJoiningChar(label []rune, start, step int, requiredMask uint8) bool {
	for i := start; i >= 0 && i < len(label); i += step {
		jt := lookupJoining(uint32(label[i]))
		if (1<<jt)&requiredMask != 0 {
			return true
		}
		if jt == joinTransparent {
			continue
		}
		return false
	}
	return false
}

func uts46CheckLabel(hyphens HyphensMode, label []rune, failFast bool, hadErrors *bool, firstNeedsCombiningCheck, needsContextJCheck bool) bool {
	if hyphens != HyphensAllow {
		if uts46CheckHyphens(label, hyphens == HyphensCheckFirstLast, failFast, hadErrors) {
			return true
		}
	}
	if firstNeedsCombiningCheck && len(label) > 0 && isMark(uint32(label[0])) {
		if failFast {
			return true
		}
		*hadErrors = true
		label[0] = utf8.RuneError
	}
	if needsContextJCheck {
		for i := 0; i < len(label); i++ {
			c := label[i]
			if c != 0x200C && c != 0x200D {
				continue
			}
			if i > 0 && isVirama(uint32(label[i-1])) {
				continue
			}
			if i == 0 {
				if failFast {
					return true
				}
				*hadErrors = true
				label[i] = utf8.RuneError
				continue
			}
			if c == 0x200D {
				if failFast {
					return true
				}
				*hadErrors = true
				label[i] = utf8.RuneError
				continue
			}
			// c == 0x200C (ZWNJ)
			if !uts46HasAppropriatelyJoiningChar(label, i-1, -1, joinMaskLeftOrDual) ||
				!uts46HasAppropriatelyJoiningChar(label, i+1, 1, joinMaskRightOrDual) {
				if failFast {
					return true
				}
				*hadErrors = true
				label[i] = utf8.RuneError
			}
		}
	}
	if !allRunesASCII(label) && len(label) > punycodeEncodeMaxInputLen {
		if failFast {
			return true
		}
		*hadErrors = true
		label[punycodeEncodeMaxInputLen] = utf8.RuneError
	}
	return false
}

func uts46IsBidi(buf []rune) bool {
	for _, c := range buf {
		if c < 0x0590 {
			continue
		}
		if c >= 0x0900 && c <= 0xFB1C {
			continue
		}
		if c >= 0x1F000 && c <= 0x3FFFF {
			continue
		}
		if c >= 0xFF00 && c <= 0x107FF {
			continue
		}
		if c >= 0x11000 && c <= 0x1E7FF {
			continue
		}
		bc := lookupBidiClass(uint32(c))
		if (uint16(1)<<bc)&bidiMaskRTL != 0 {
			return true
		}
	}
	return false
}

func uts46AfterPunycodeDecode(domainBuf []rune, labelBuffer []rune, denyDot asciiDenyList, failFast bool, hadErrors *bool) ([]rune, bool) {
	normalized := mapAndNormalizeRunes(labelBuffer, false)
	for i, r := range normalized {
		r = applyASCIIDenyListToLowerUnicode(r, denyDot)
		if r == utf8.RuneError {
			if failFast {
				return domainBuf, true
			}
			*hadErrors = true
		}
		normalized[i] = r
	}
	n := len(normalized)
	if len(labelBuffer) < n {
		n = len(labelBuffer)
	}
	for i := 0; i < n; i++ {
		if normalized[i] != labelBuffer[i] {
			normalized[i] = utf8.RuneError
			if failFast {
				return append(domainBuf, normalized...), true
			}
			*hadErrors = true
			break
		}
	}
	if len(normalized) != len(labelBuffer) {
		if failFast {
			return append(domainBuf, normalized...), true
		}
		*hadErrors = true
	}
	return append(domainBuf, normalized...), false
}

func uts46Process(domainName []byte, deny asciiDenyList, hyphens HyphensMode, failFast bool, toUnicode bool) (string, bool) {
	// Fastest path: lowercase ASCII letters and dots.
	mostRecentLabelStart := 0
	allFast := true
	for i, b := range domainName {
		if b >= 'a' && b <= 'z' {
			continue
		}
		if b == '.' {
			mostRecentLabelStart = i + 1
			continue
		}
		allFast = false
		break
	}
	if allFast {
		return string(domainName), true
	}

	denyDot := deny.with('.')
	hadErrors := false
	passthroughUpTo := mostRecentLabelStart
	var domainBuf []rune
	var alreadyPunycode []alreadyASCIILabel
	seenLabel := false
	inPrefix := true

	labels := bytes.Split(domainName[mostRecentLabelStart:], []byte{'.'})
	for _, label := range labels {
		if inPrefix && isPassthroughASCIILabel(label) {
			if seenLabel {
				passthroughUpTo++
			}
			seenLabel = true
			passthroughUpTo += len(label)
			continue
		}
		if seenLabel {
			if inPrefix {
				passthroughUpTo++
			} else {
				domainBuf = append(domainBuf, '.')
			}
		}
		seenLabel = true
		inPrefix = false
		currentLabelStart := len(domainBuf)

		if len(label) == 0 {
			alreadyPunycode = append(alreadyPunycode, alreadyASCIILabel{kind: labelMixedCaseASCII, bytes: label})
			continue
		}

		asciiPart, nonASCIIPart := splitASCIIFastPathPrefix(label)
		nonPunycodeASCIILabel := false
		if len(nonASCIIPart) == 0 {
			if hasPunycodePrefixBytes(asciiPart) {
				if asciiPart[len(asciiPart)-1] != '-' && len(asciiPart)-4 <= punycodeDecodeMaxInputLen {
					decoded, ok := punyDecodeBytesInternal(asciiPart[4:])
					if ok {
						var failed bool
						domainBuf, failed = uts46AfterPunycodeDecode(domainBuf, decoded, denyDot, failFast, &hadErrors)
						if failed {
							return "", false
						}
						if uts46CheckLabel(hyphens, domainBuf[currentLabelStart:], failFast, &hadErrors, true, true) {
							return "", false
						}
					} else {
						if failFast {
							return "", false
						}
						hadErrors = true
						domainBuf = append(domainBuf, utf8.RuneError)
						for _, c := range asciiPart[1:] {
							r := applyASCIIDenyListToPotentialUpperASCII(c, deny)
							if r == utf8.RuneError {
								hadErrors = true
							}
							domainBuf = append(domainBuf, r)
						}
					}
					alreadyPunycode = append(alreadyPunycode, alreadyASCIILabel{kind: labelMixedCasePunycode, bytes: label})
					continue
				} else if failFast {
					return "", false
				}
			} else {
				nonPunycodeASCIILabel = true
			}
		}

		for _, c := range asciiPart {
			r := applyASCIIDenyListToPotentialUpperASCII(c, deny)
			if r == utf8.RuneError {
				if failFast {
					return "", false
				}
				hadErrors = true
			}
			domainBuf = append(domainBuf, r)
		}

		if nonPunycodeASCIILabel {
			if hyphens != HyphensAllow {
				if uts46CheckHyphens(domainBuf[currentLabelStart:], hyphens == HyphensCheckFirstLast, failFast, &hadErrors) {
					return "", false
				}
			}
			kind := labelMixedCaseASCII
			if hadErrors {
				kind = labelOther
			}
			alreadyPunycode = append(alreadyPunycode, alreadyASCIILabel{kind: kind, bytes: label})
			continue
		}

		alreadyPunycode = append(alreadyPunycode, alreadyASCIILabel{kind: labelOther})
		firstNeedsCombiningCheck := len(asciiPart) == 0
		needsContextJCheck := len(nonASCIIPart) > 0

		mapped := mapAndNormalizeBytes(nonASCIIPart, true)
		for i := 0; i <= len(mapped); i++ {
			var isEnd, isDot bool
			var ch rune
			if i == len(mapped) {
				isEnd = true
			} else {
				ch = applyASCIIDenyListToLowerUnicode(mapped[i], deny)
				if ch == '.' {
					isDot = true
				}
			}
			if isEnd || isDot {
				if hasPunycodePrefixRunes(domainBuf[currentLabelStart:]) {
					punyPreFailed := false
					for j := currentLabelStart + 4; j < len(domainBuf); j++ {
						if domainBuf[j] >= 0x80 {
							if failFast {
								return "", false
							}
							hadErrors = true
							domainBuf[j] = utf8.RuneError
							punyPreFailed = true
						}
					}
					if domainBuf[len(domainBuf)-1] == '-' {
						if failFast {
							return "", false
						}
						hadErrors = true
						domainBuf[len(domainBuf)-1] = utf8.RuneError
						punyPreFailed = true
					}
					if len(domainBuf)-currentLabelStart-4 > punycodeDecodeMaxInputLen {
						if failFast {
							return "", false
						}
						hadErrors = true
						domainBuf[currentLabelStart+4+punycodeDecodeMaxInputLen] = utf8.RuneError
						punyPreFailed = true
					}
					if !punyPreFailed {
						decoded, ok := punyDecodeRunesInternal(domainBuf[currentLabelStart+4:])
						if ok {
							firstNeedsCombiningCheck = true
							needsContextJCheck = true
							domainBuf = domainBuf[:currentLabelStart]
							var failed bool
							domainBuf, failed = uts46AfterPunycodeDecode(domainBuf, decoded, denyDot, failFast, &hadErrors)
							if failed {
								return "", false
							}
						} else {
							if failFast {
								return "", false
							}
							hadErrors = true
							domainBuf[currentLabelStart] = utf8.RuneError
							needsContextJCheck = false
							firstNeedsCombiningCheck = false
						}
					} else {
						firstNeedsCombiningCheck = false
						needsContextJCheck = false
					}
				}
				if uts46CheckLabel(hyphens, domainBuf[currentLabelStart:], failFast, &hadErrors, firstNeedsCombiningCheck, needsContextJCheck) {
					return "", false
				}
				if isEnd {
					break
				}
				domainBuf = append(domainBuf, '.')
				currentLabelStart = len(domainBuf)
				firstNeedsCombiningCheck = true
				needsContextJCheck = true
				alreadyPunycode = append(alreadyPunycode, alreadyASCIILabel{kind: labelOther})
				continue
			}
			if ch == utf8.RuneError {
				if failFast {
					return "", false
				}
				hadErrors = true
			}
			domainBuf = append(domainBuf, ch)
		}
	}

	if passthroughUpTo == len(domainName) {
		return string(domainName), true
	}

	// Bidi rule.
	if uts46IsBidi(domainBuf) {
		start := 0
		for start <= len(domainBuf) {
			end := start
			for end < len(domainBuf) && domainBuf[end] != '.' {
				end++
			}
			label := domainBuf[start:end]
			if len(label) > 0 {
				firstBC := lookupBidiClass(uint32(label[0]))
				if (uint16(1)<<firstBC)&bidiMaskFirst == 0 {
					if failFast {
						return "", false
					}
					hadErrors = true
					label[0] = utf8.RuneError
				} else {
					isLTR := firstBC == bidiL
					midEnd := len(label)
					for midEnd > 1 && lookupBidiClass(uint32(label[midEnd-1])) == bidiNSM {
						midEnd--
					}
					if midEnd > 1 {
						lastIdx := midEnd - 1
						lastBC := lookupBidiClass(uint32(label[lastIdx]))
						lastMask := bidiMaskLastRTL
						if isLTR {
							lastMask = bidiMaskLastLTR
						}
						if (uint16(1)<<lastBC)&lastMask == 0 {
							if failFast {
								return "", false
							}
							hadErrors = true
							label[lastIdx] = utf8.RuneError
						}
						if isLTR {
							for k := 1; k < lastIdx; k++ {
								bc := lookupBidiClass(uint32(label[k]))
								if (uint16(1)<<bc)&bidiMaskMiddleLTR == 0 {
									if failFast {
										return "", false
									}
									hadErrors = true
									label[k] = utf8.RuneError
								}
							}
						} else {
							numState := uint8(0) // 0=undecided, 1=EN, 2=AN
							for k := 1; k < lastIdx; k++ {
								bc := lookupBidiClass(uint32(label[k]))
								if (uint16(1)<<bc)&bidiMaskMiddleRTL == 0 {
									if failFast {
										return "", false
									}
									hadErrors = true
									label[k] = utf8.RuneError
								} else if numState == 0 {
									if bc == bidiEN {
										numState = 1
									} else if bc == bidiAN {
										numState = 2
									}
								} else if (numState == 1 && bc == bidiAN) || (numState == 2 && bc == bidiEN) {
									if failFast {
										return "", false
									}
									hadErrors = true
									label[k] = utf8.RuneError
								}
							}
							if (numState == 1 && lastBC == bidiAN) || (numState == 2 && lastBC == bidiEN) {
								if failFast {
									return "", false
								}
								hadErrors = true
								label[lastIdx] = utf8.RuneError
							}
						}
					}
				}
			}
			if end == len(domainBuf) {
				break
			}
			start = end + 1
		}
	}

	if failFast && hadErrors {
		return "", false
	}

	// Build output.
	var out strings.Builder
	out.Write(domainName[:passthroughUpTo])
	labelIdx := 0
	start := 0
	for start <= len(domainBuf) {
		end := start
		for end < len(domainBuf) && domainBuf[end] != '.' {
			end++
		}
		if labelIdx > 0 {
			out.WriteByte('.')
		}
		label := domainBuf[start:end]
		meta := alreadyPunycode[labelIdx]
		labelIdx++

		if meta.kind == labelMixedCaseASCII {
			for _, b := range meta.bytes {
				if b >= 'A' && b <= 'Z' {
					b += 0x20
				}
				out.WriteByte(b)
			}
		} else {
			isPotentiallyPunycode := false
			if failFast {
				isPotentiallyPunycode = !allRunesASCII(label)
			} else {
				hasNonASCII := false
				hasFFFD := false
				for _, r := range label {
					if r >= 0x80 {
						hasNonASCII = true
					}
					if r == utf8.RuneError {
						hasFFFD = true
					}
				}
				isPotentiallyPunycode = hasNonASCII && !hasFFFD
			}
			if !isPotentiallyPunycode || toUnicode {
				for _, r := range label {
					out.WriteRune(r)
				}
			} else if meta.kind == labelMixedCasePunycode {
				for _, b := range meta.bytes {
					if b >= 'A' && b <= 'Z' {
						b += 0x20
					}
					out.WriteByte(b)
				}
			} else {
				out.WriteString("xn--")
				if !punyEncodeInternal(label, &out) {
					return "", false
				}
			}
		}

		if end == len(domainBuf) {
			break
		}
		start = end + 1
	}

	return out.String(), !hadErrors
}

// domainToASCIIBytes implements idna::domain_to_ascii_cow with Hyphens::Allow and DnsLength::Ignore.
func domainToASCIIBytes(domain []byte, deny asciiDenyList) (string, bool) {
	return uts46Process(domain, deny, HyphensAllow, true, false)
}

// DomainToASCII implements idna::domain_to_ascii (AsciiDenyList::EMPTY).
func DomainToASCII(domain string) (string, bool) {
	return domainToASCIIBytes([]byte(domain), asciiDenyListEmpty)
}

// DomainToASCIIURL implements idna::domain_to_ascii_cow with AsciiDenyList::URL.
func DomainToASCIIURL(domain string) (string, bool) {
	return domainToASCIIBytes([]byte(domain), asciiDenyListURL)
}

// DomainToUnicode implements idna::domain_to_unicode (AsciiDenyList::EMPTY, Hyphens::Allow).
// Returns (output, ok). When ok is false, output contains U+FFFD replacement characters.
func DomainToUnicode(domain string) (string, bool) {
	return uts46Process([]byte(domain), asciiDenyListEmpty, HyphensAllow, false, true)
}

// DomainToASCIIStrict implements idna::domain_to_ascii_strict (STD3, Hyphens::Check, DnsLength::Verify).
func DomainToASCIIStrict(domain string) (string, bool) {
	s, ok := uts46Process([]byte(domain), asciiDenyListSTD3, HyphensCheck, true, false)
	if !ok {
		return "", false
	}
	if !verifyDNSLength(s, false) {
		return "", false
	}
	return s, true
}

func verifyDNSLength(domainName string, allowTrailingDot bool) bool {
	if strings.HasSuffix(domainName, ".") {
		if !allowTrailingDot {
			return false
		}
		domainName = domainName[:len(domainName)-1]
	}
	if len(domainName) > 253 {
		return false
	}
	for _, label := range strings.Split(domainName, ".") {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
	}
	return true
}
