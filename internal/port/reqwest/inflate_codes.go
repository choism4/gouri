// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package reqwest

import (
	"errors"
	"math/bits"
)

// DEFLATE uses least-significant bits first except for Huffman codes.
// The caller commits the bit position only for a complete token. Even
// a length/distance pair split between packets needs at most 48 bits.
type deflateBits struct {
	data []byte
	pos  int
	err  error
}

var (
	moreBits     = errors.New("incomplete deflate token")
	invalidBlock = errors.New("invalid deflate block")
)

// Up to 16 bits can straddle three bytes.
func (b *deflateBits) peek() uint16 {
	i := b.pos >> 3
	var v uint32
	if i+2 < len(b.data) {
		v = uint32(b.data[i]) | uint32(b.data[i+1])<<8 | uint32(b.data[i+2])<<16
	} else if i < len(b.data) {
		v = uint32(b.data[i])
		if i+1 < len(b.data) {
			v |= uint32(b.data[i+1]) << 8
		}
	}
	return uint16(v >> (b.pos & 7))
}

func (b *deflateBits) take(width int) int {
	if width == 0 {
		return 0
	}
	if b.pos+width > len(b.data)*8 {
		b.err = moreBits
		return 0
	}
	v := int(b.peek()) & (1<<width - 1)
	b.pos += width
	return v
}

// RFC 1951 section 3.2.2. The common case is a single lookup. For
// longer codes, symbols are ordered by length and then character.
type deflateCodes struct {
	short              [512]uint16
	first, limit, base [16]int
	symbols            [288]uint16
	longest            int
}

func (t *deflateCodes) build(lens []byte, empty bool) bool {
	*t = deflateCodes{}
	var counts [16]int
	for _, n := range lens {
		if n != 0 {
			counts[n]++
			t.longest = max(t.longest, int(n))
		}
	}
	if t.longest == 0 {
		return empty
	}
	var next [16]int
	code, slot := 0, 0
	for n := 1; n <= t.longest; n++ {
		code <<= 1
		next[n], t.first[n], t.base[n] = code, code, slot
		code += counts[n]
		if code > 1<<n {
			return false
		}
		t.limit[n] = code
		slot += counts[n]
	}
	if code != 1<<t.longest && t.longest != 1 {
		return false
	}
	for symbol, n := range lens {
		if n == 0 {
			continue
		}
		c := next[n]
		next[n]++
		if n <= 9 {
			for i := int(bits.Reverse16(uint16(c)) >> (16 - n)); i < len(t.short); i += 1 << n {
				t.short[i] = uint16(symbol<<4) | uint16(n)
			}
		} else {
			t.symbols[t.base[n]+c-t.first[n]] = uint16(symbol)
		}
	}
	return true
}

func (t *deflateCodes) read(b *deflateBits) int {
	v := b.peek()
	e := t.short[v&511]
	if e != 0 {
		if b.pos+int(e&15) > 8*len(b.data) {
			b.err = moreBits
			return 0
		}
		b.pos += int(e & 15)
		return int(e >> 4)
	}
	value := int(bits.Reverse16(v))
	for n := 10; n <= t.longest; n++ {
		code := value >> (16 - n)
		if code >= t.first[n] && code < t.limit[n] {
			if b.pos+n > 8*len(b.data) {
				b.err = moreBits
				return 0
			}
			b.pos += n
			return int(t.symbols[t.base[n]+code-t.first[n]])
		}
	}
	if b.pos+t.longest > 8*len(b.data) {
		b.err = moreBits
	} else {
		b.err = invalidBlock
	}
	return 0
}

// RFC 1951 sections 3.2.6 and 3.2.7.
type deflateTrees struct{ literal, distance deflateCodes }

var fixedTrees = func() deflateTrees {
	var t deflateTrees
	var lens [288 + 32]byte
	for i := range lens {
		switch {
		case i < 144:
			lens[i] = 8
		case i < 256:
			lens[i] = 9
		case i < 280:
			lens[i] = 7
		case i < 288:
			lens[i] = 8
		default:
			lens[i] = 5
		}
	}
	t.literal.build(lens[:288], false)
	t.distance.build(lens[288:], false)
	return t
}()

func (t *deflateTrees) readDynamic(b *deflateBits) error {
	nl, nd, nc := 257+b.take(5), 1+b.take(5), 4+b.take(4)
	if b.err != nil {
		return b.err
	}
	if nl > 286 || nd > 32 {
		return invalidBlock
	}
	order := [...]int{16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15}
	var lengths [19]byte
	for _, i := range order[:nc] {
		lengths[i] = byte(b.take(3))
	}
	if b.err != nil {
		return b.err
	}
	var codes deflateCodes
	if !codes.build(lengths[:], false) {
		return invalidBlock
	}
	var all [286 + 32]byte
	for i := 0; i < nl+nd; {
		c := codes.read(b)
		if b.err != nil {
			return b.err
		}
		value, n := byte(c), 1
		switch c {
		case 16:
			if i == 0 {
				return invalidBlock
			}
			value, n = all[i-1], 3+b.take(2)
		case 17:
			value, n = 0, 3+b.take(3)
		case 18:
			value, n = 0, 11+b.take(7)
		}
		if b.err != nil {
			return b.err
		}
		if i+n > nl+nd {
			return invalidBlock
		}
		for range n {
			all[i] = value
			i++
		}
	}
	if all[256] == 0 || !t.literal.build(all[:nl], false) || !t.distance.build(all[nl:nl+nd], true) {
		return invalidBlock
	}
	return nil
}
