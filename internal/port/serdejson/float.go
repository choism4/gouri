// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// serde_json src/de.rs, parse_decimal, parse_long_integer and
// f64_from_parts without the float_roundtrip feature.

package serdejson

import (
	"math"
	"strconv"
	"strings"
)

// The Rust table has correctly rounded literals for each power. Repeated
// multiplication and math.Pow10 can differ by one bit for large powers.
var decimalPowers = func() [309]float64 {
	var a [309]float64
	for i := range a {
		a[i], _ = strconv.ParseFloat("1e"+strconv.Itoa(i), 64)
	}
	return a
}()

// defaultFloat receives an already validated JSON number. Keep decimal
// digits up to the first u64 overflow. Further integer positions increase
// the exponent, while remaining fractional digits are discarded.
func defaultFloat(s string) float64 {
	negative := s[0] == '-'
	if negative {
		s = s[1:]
	}
	var n uint64
	var exponent int64
	fraction, full := false, false
	i := 0
	for ; i < len(s); i++ {
		c := s[i]
		if c == 'e' || c == 'E' {
			break
		}
		if c == '.' {
			fraction = true
			continue
		}
		d := uint64(c - '0')
		if full || n > (math.MaxUint64-d)/10 {
			full = true
			if !fraction {
				exponent++
			}
			continue
		}
		n = n*10 + d
		if fraction {
			exponent--
		}
	}
	if i < len(s) {
		// ParseInt saturates on overflow, even for a very long exponent.
		exp, _ := strconv.ParseInt(s[i+1:], 10, 32)
		exponent += exp
	}
	f := float64(n)
	if negative {
		f = -f
	}
	if n == 0 {
		return f
	}
	if exponent >= int64(len(decimalPowers)) {
		return math.Copysign(math.Inf(1), f)
	}
	for exponent < -308 && f != 0 {
		f /= 1e308
		exponent += 308
	}
	if f == 0 {
		return f
	}
	if exponent < 0 {
		return f / decimalPowers[-exponent]
	}
	return f * decimalPowers[exponent]
}

// serde_json reports a positive exponent that overflows i32 at the first
// overflowing digit, even if more digits follow it. The number scanner
// already consumed them, so move only the error column back.
func (p *strictJSONParser) numberOutOfRange(s string) error {
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		i++
		if s[i] == '-' {
			return p.consumed("number out of range")
		}
		if s[i] == '+' {
			i++
		}
		var exp int64
		for ; i < len(s); i++ {
			exp = exp*10 + int64(s[i]-'0')
			if exp > math.MaxInt32 {
				at := *p
				at.col -= len(s) - i - 1
				return at.consumed("number out of range")
			}
		}
	}
	return p.consumed("number out of range")
}
