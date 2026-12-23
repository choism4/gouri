// Copyright 2013 The rust-url developers.
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0> or the MIT license
// <LICENSE-MIT or http://opensource.org/licenses/MIT>, at your
// option. This file may not be copied, modified, or distributed
// except according to those terms.
//
// Translated from idna 1.1.0, src/punycode.rs (RFC 3492).

package url

import (
	"math"
	"sort"
	"strings"
)

const (
	punyBase        uint32 = 36
	punyTMin        uint32 = 1
	punyTMax        uint32 = 26
	punySkew        uint32 = 38
	punyDamp        uint32 = 700
	punyInitialBias uint32 = 72
	punyInitialN    uint32 = 0x80
	maxUnicodeChar  uint32 = 0x10FFFF
)

func punyAdapt(delta, numPoints uint32, firstTime bool) uint32 {
	if firstTime {
		delta /= punyDamp
	} else {
		delta /= 2
	}
	delta += delta / numPoints
	var k uint32
	for delta > ((punyBase-punyTMin)*punyTMax)/2 {
		delta /= punyBase - punyTMin
		k += punyBase
	}
	return k + (((punyBase - punyTMin + 1) * delta) / (delta + punySkew))
}

func punyDigitByte(b byte) (uint32, bool) {
	switch {
	case b >= '0' && b <= '9':
		return uint32(b - '0' + 26), true
	case b >= 'A' && b <= 'Z':
		return uint32(b - 'A'), true
	case b >= 'a' && b <= 'z':
		return uint32(b - 'a'), true
	default:
		return 0, false
	}
}

func punyDigitRune(r rune) (uint32, bool) {
	switch {
	case r >= '0' && r <= '9':
		return uint32(r-'0') + 26, true
	case r >= 'a' && r <= 'z':
		return uint32(r - 'a'), true
	default:
		return 0, false
	}
}

func checkedMulU32(a, b uint32) (uint32, bool) {
	if a == 0 || b == 0 {
		return 0, true
	}
	if a > math.MaxUint32/b {
		return 0, false
	}
	return a * b, true
}

func checkedAddU32(a, b uint32) (uint32, bool) {
	if a > math.MaxUint32-b {
		return 0, false
	}
	return a + b, true
}

func isValidScalarValue(cp uint32) bool {
	return cp <= maxUnicodeChar && (cp < 0xD800 || cp > 0xDFFF)
}

type punyInsertion struct {
	pos int
	ch  rune
}

// punyDecodeBytesInternal mirrors idna 1.1.0 Decoder::decode::<u8, InternalCaller>.
func punyDecodeBytesInternal(input []byte) ([]rune, bool) {
	pos := -1
	for i := len(input) - 1; i >= 0; i-- {
		if input[i] == '-' {
			pos = i
			break
		}
	}
	var base, rest []byte
	if pos >= 0 {
		base = input[:pos]
		if pos > 0 {
			rest = input[pos+1:]
		} else {
			rest = input
		}
	} else {
		rest = input
	}

	return punyDecodeCore(len(base), func(idx int) rune {
		b := base[idx]
		if b >= 'A' && b <= 'Z' {
			b += 0x20
		}
		return rune(b)
	}, len(rest), func(idx int) (uint32, bool) {
		return punyDigitByte(rest[idx])
	})
}

// punyDecodeRunesInternal mirrors idna 1.1.0 Decoder::decode::<char, InternalCaller>.
func punyDecodeRunesInternal(input []rune) ([]rune, bool) {
	pos := -1
	for i := len(input) - 1; i >= 0; i-- {
		if input[i] == '-' {
			pos = i
			break
		}
	}
	var base, rest []rune
	if pos >= 0 {
		base = input[:pos]
		if pos > 0 {
			rest = input[pos+1:]
		} else {
			rest = input
		}
	} else {
		rest = input
	}

	return punyDecodeCore(len(base), func(idx int) rune {
		return base[idx]
	}, len(rest), func(idx int) (uint32, bool) {
		return punyDigitRune(rest[idx])
	})
}

func punyDecodeCore(baseLen int, baseAt func(int) rune, restLen int, digitAt func(int) (uint32, bool)) ([]rune, bool) {
	length := uint32(baseLen)
	codePoint := punyInitialN
	bias := punyInitialBias
	var i uint32
	ri := 0
	var insertions []punyInsertion

	for ri < restLen {
		prevI := i
		var weight uint32 = 1
		k := punyBase
		for {
			if ri >= restLen {
				return nil, false
			}
			digit, ok := digitAt(ri)
			ri++
			if !ok {
				return nil, false
			}
			product, ok := checkedMulU32(digit, weight)
			if !ok {
				return nil, false
			}
			i, ok = checkedAddU32(i, product)
			if !ok {
				return nil, false
			}
			var t uint32
			if k <= bias {
				t = punyTMin
			} else if k >= bias+punyTMax {
				t = punyTMax
			} else {
				t = k - bias
			}
			if digit < t {
				break
			}
			weight, ok = checkedMulU32(weight, punyBase-t)
			if !ok {
				return nil, false
			}
			k += punyBase
		}

		bias = punyAdapt(i-prevI, length+1, prevI == 0)
		var ok bool
		codePoint, ok = checkedAddU32(codePoint, i/(length+1))
		if !ok || !isValidScalarValue(codePoint) {
			return nil, false
		}
		i %= length + 1

		for j := range insertions {
			if insertions[j].pos >= int(i) {
				insertions[j].pos++
			}
		}
		insertions = append(insertions, punyInsertion{pos: int(i), ch: rune(codePoint)})
		length++
		i++
	}
	return punyDecodeAssemble(baseLen, baseAt, insertions), true
}

func punyValueToDigit(v uint32) byte {
	if v < 26 {
		return byte(v) + 'a'
	}
	return byte(v-26) + '0'
}

// punyEncodeInternal mirrors idna 1.1.0 encode_into::<_, _, InternalCaller>.
func punyEncodeInternal(input []rune, out *strings.Builder) bool {
	var inputLen, basicLen uint32
	for _, c := range input {
		var ok bool
		inputLen, ok = checkedAddU32(inputLen, 1)
		if !ok {
			return false
		}
		if c < 0x80 {
			out.WriteByte(byte(c))
			basicLen++
		}
	}
	lenPlusOne, ok := checkedAddU32(inputLen, 1)
	if !ok {
		return false
	}
	if _, ok := checkedMulU32(lenPlusOne, maxUnicodeChar-punyInitialN); !ok {
		return false
	}
	if basicLen > 0 {
		out.WriteByte('-')
	}
	codePoint := punyInitialN
	var delta uint32
	bias := punyInitialBias
	processed := basicLen
	for processed < inputLen {
		minCP := uint32(math.MaxUint32)
		for _, c := range input {
			u := uint32(c)
			if u >= codePoint && u < minCP {
				minCP = u
			}
		}
		delta += (minCP - codePoint) * (processed + 1)
		codePoint = minCP
		for _, c := range input {
			u := uint32(c)
			if u < codePoint {
				delta++
			}
			if u == codePoint {
				q := delta
				k := punyBase
				for {
					var t uint32
					if k <= bias {
						t = punyTMin
					} else if k >= bias+punyTMax {
						t = punyTMax
					} else {
						t = k - bias
					}
					if q < t {
						break
					}
					val := t + ((q - t) % (punyBase - t))
					out.WriteByte(punyValueToDigit(val))
					q = (q - t) / (punyBase - t)
					k += punyBase
				}
				out.WriteByte(punyValueToDigit(q))
				bias = punyAdapt(delta, processed+1, processed == basicLen)
				delta = 0
				processed++
			}
		}
		delta++
		codePoint++
	}
	return true
}

func punyDecodeAssemble(baseLen int, baseAt func(int) rune, insertions []punyInsertion) []rune {
	sort.Slice(insertions, func(i, j int) bool {
		return insertions[i].pos < insertions[j].pos
	})
	total := baseLen + len(insertions)
	out := make([]rune, 0, total)
	insIdx := 0
	baseIdx := 0
	for pos := 0; pos < total; pos++ {
		if insIdx < len(insertions) && insertions[insIdx].pos == pos {
			out = append(out, insertions[insIdx].ch)
			insIdx++
		} else {
			out = append(out, baseAt(baseIdx))
			baseIdx++
		}
	}
	return out
}
