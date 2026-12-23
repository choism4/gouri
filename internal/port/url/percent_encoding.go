// Copyright 2013-2016 The rust-url developers.
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0> or the MIT license
// <LICENSE-MIT or http://opensource.org/licenses/MIT>, at your
// option. This file may not be copied, modified, or distributed
// except according to those terms.
//
// Translated from percent-encoding 2.3.2 (src/lib.rs, src/ascii_set.rs)
// and percent-encode sets from url 2.5.9 (src/parser.rs).

package url

import "strings"

const bitsPerChunk = 32
const asciiRangeLen = 0x80
const chunksCount = asciiRangeLen / bitsPerChunk

// AsciiSet represents a set of ASCII characters (0x00..=0x7F) that should be
// percent-encoded. Non-ASCII bytes (>= 0x80) are always percent-encoded.
type AsciiSet struct {
	mask [chunksCount]uint32
}

// Add returns a new AsciiSet containing all bytes in s plus b.
func (s AsciiSet) Add(b byte) AsciiSet {
	mask := s.mask
	mask[b/bitsPerChunk] |= 1 << (b % bitsPerChunk)
	return AsciiSet{mask: mask}
}

// Remove returns a new AsciiSet containing all bytes in s except b.
func (s AsciiSet) Remove(b byte) AsciiSet {
	mask := s.mask
	mask[b/bitsPerChunk] &^= 1 << (b % bitsPerChunk)
	return AsciiSet{mask: mask}
}

// Contains reports whether b is in s.
func (s AsciiSet) Contains(b byte) bool {
	return (s.mask[b/bitsPerChunk] & (1 << (b % bitsPerChunk))) != 0
}

// ShouldPercentEncode reports whether b should be percent-encoded under s.
// Non-ASCII bytes (>= 0x80) are always percent-encoded.
func (s AsciiSet) ShouldPercentEncode(b byte) bool {
	return b >= 0x80 || s.Contains(b)
}

func makeControlsSet() AsciiSet {
	var s AsciiSet
	for b := 0; b <= 0x1F; b++ {
		s = s.Add(byte(b))
	}
	return s.Add(0x7F)
}

// Percent-encode sets matching percent-encoding 2.3.2 and url 2.5.9.
var (
	// Controls is C0 controls (0x00..=0x1F) and 0x7F DEL.
	Controls = makeControlsSet()

	// FragmentSet: https://url.spec.whatwg.org/#fragment-percent-encode-set
	FragmentSet = Controls.Add(' ').Add('"').Add('<').Add('>').Add('`')

	// QuerySet: https://url.spec.whatwg.org/#query-percent-encode-set
	QuerySet = Controls.Add(' ').Add('"').Add('#').Add('<').Add('>')

	// SpecialQuerySet is QuerySet plus '\''.
	SpecialQuerySet = QuerySet.Add('\'')

	// PathSet: https://url.spec.whatwg.org/#path-percent-encode-set
	PathSet = QuerySet.Add('?').Add('^').Add('`').Add('{').Add('}')

	// UserinfoSet: https://url.spec.whatwg.org/#userinfo-percent-encode-set
	UserinfoSet = PathSet.Add('/').Add(':').Add(';').Add('=').Add('@').Add('[').Add('\\').Add(']').Add('|')

	// PathSegmentSet is PathSet plus '/' and '%'.
	PathSegmentSet = PathSet.Add('/').Add('%')

	// SpecialPathSegmentSet is PathSegmentSet plus '\\'.
	SpecialPathSegmentSet = PathSegmentSet.Add('\\')
)

const hexUpper = "0123456789ABCDEF"

// PercentEncodeByte returns the uppercase percent-encoding of b (e.g. "%20").
func PercentEncodeByte(b byte) string {
	return string([]byte{'%', hexUpper[b>>4], hexUpper[b&0x0F]})
}

// PercentEncodeBytes percent-encodes raw bytes according to set.
func PercentEncodeBytes(input []byte, set AsciiSet) string {
	var b strings.Builder
	unchangedStart := 0
	for i, c := range input {
		if set.ShouldPercentEncode(c) {
			if b.Cap() == 0 {
				b.Grow(len(input) + 2)
			}
			if i > unchangedStart {
				b.Write(input[unchangedStart:i])
			}
			b.WriteByte('%')
			b.WriteByte(hexUpper[c>>4])
			b.WriteByte(hexUpper[c&0x0F])
			unchangedStart = i + 1
		}
	}
	if unchangedStart == 0 {
		return string(input)
	}
	if unchangedStart < len(input) {
		b.Write(input[unchangedStart:])
	}
	return b.String()
}

// UTF8PercentEncode percent-encodes the UTF-8 bytes of input according to set.
func UTF8PercentEncode(input string, set AsciiSet) string {
	var b strings.Builder
	unchangedStart := 0
	for i := 0; i < len(input); i++ {
		c := input[i]
		if set.ShouldPercentEncode(c) {
			if b.Cap() == 0 {
				b.Grow(len(input) + 2)
			}
			if i > unchangedStart {
				b.WriteString(input[unchangedStart:i])
			}
			b.WriteByte('%')
			b.WriteByte(hexUpper[c>>4])
			b.WriteByte(hexUpper[c&0x0F])
			unchangedStart = i + 1
		}
	}
	if unchangedStart == 0 {
		return input
	}
	if unchangedStart < len(input) {
		b.WriteString(input[unchangedStart:])
	}
	return b.String()
}

func fromHexDigit(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	default:
		return 0, false
	}
}

// PercentDecode decodes every %XX sequence (two ASCII hex digits) into its raw byte.
// https://url.spec.whatwg.org/#percent-decode
func PercentDecode(input []byte) []byte {
	var out []byte
	unchangedStart := 0
	for i := 0; i < len(input); i++ {
		if input[i] == '%' && i+2 < len(input) {
			hi, ok1 := fromHexDigit(input[i+1])
			lo, ok2 := fromHexDigit(input[i+2])
			if ok1 && ok2 {
				if out == nil {
					out = make([]byte, 0, len(input)-2)
				}
				out = append(out, input[unchangedStart:i]...)
				out = append(out, (hi<<4)|lo)
				i += 2
				unchangedStart = i + 1
			}
		}
	}
	if out == nil {
		return input
	}
	out = append(out, input[unchangedStart:]...)
	return out
}

// PercentDecodeStr decodes every %XX sequence in input into raw bytes.
func PercentDecodeStr(input string) []byte {
	return PercentDecode([]byte(input))
}
