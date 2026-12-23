// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in muda: the parts of the Rust standard library whose results show in what muda returns.
// Checked against compiled Rust in reference_test.go. The Unicode data is in unicode_tables.go.

package muda

import (
	"encoding/binary"
	"fmt"
	"math/bits"
	"sort"
	"strings"
)

// defaultHasherString returns the hash of a str with std::collections::hash_map::DefaultHasher::new:
// SipHash-1-3 with both keys 0 over the bytes of the string and a final 0xff.
func defaultHasherString(s string) uint64 {
	v0, v1 := uint64(0x736f6d6570736575), uint64(0x646f72616e646f6d)
	v2, v3 := uint64(0x6c7967656e657261), uint64(0x7465646279746573)
	round := func() {
		v0 += v1
		v1 = bits.RotateLeft64(v1, 13) ^ v0
		v0 = bits.RotateLeft64(v0, 32)
		v2 += v3
		v3 = bits.RotateLeft64(v3, 16) ^ v2
		v0 += v3
		v3 = bits.RotateLeft64(v3, 21) ^ v0
		v2 += v1
		v1 = bits.RotateLeft64(v1, 17) ^ v2
		v2 = bits.RotateLeft64(v2, 32)
	}
	block := func(m uint64) {
		v3 ^= m
		round()
		v0 ^= m
	}
	data := append([]byte(s), 0xff)
	length := uint64(len(data))
	for ; len(data) >= 8; data = data[8:] {
		block(binary.LittleEndian.Uint64(data))
	}
	var last [8]byte
	copy(last[:], data)
	block(binary.LittleEndian.Uint64(last[:]) | length<<56)
	v2 ^= 0xff
	round()
	round()
	round()
	return v0 ^ v1 ^ v2 ^ v3
}

// rustDebugString formats s like {:?}.
func rustDebugString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case 0:
			b.WriteString(`\0`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			i := sort.Search(len(rustDebugEscaped), func(i int) bool { return rustDebugEscaped[i][1] >= r })
			if i < len(rustDebugEscaped) && rustDebugEscaped[i][0] <= r {
				fmt.Fprintf(&b, `\u{%x}`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// RustToUppercase is rustToUppercase for the platform packages, whose menu labels need it.
func RustToUppercase(s string) string { return rustToUppercase(s) }

// rustToUppercase is str::to_uppercase, which unlike strings.ToUpper turns "ﬁ" into "FI".
func rustToUppercase(s string) string {
	var b strings.Builder
	for _, r := range s {
		if multi, ok := rustUpperMulti[r]; ok {
			b.WriteString(multi)
			continue
		}
		i := sort.Search(len(rustUpperRanges), func(i int) bool { return rustUpperRanges[i].last >= r })
		if i < len(rustUpperRanges) {
			if u := rustUpperRanges[i]; u.first <= r && (r-u.first)%u.stride == 0 {
				r += u.delta
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}
