// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// serde_json/src/{number,de,value/de}.rs: 128-bit integers operate on
// decimal tokens. A Value read without arbitrary_precision may already
// contain an f64, in which case the typed visitor must reject that float.

package serdejson

import (
	"cmp"
	"encoding/json"
	"errors"
	"strings"
)

// Int128 and Uint128 retain canonical decimal representations without a
// float conversion. Both are comparable map keys. Zero has a single
// representation, including after parsing a signed -0.
type Int128 struct{ decimal string }
type Uint128 struct{ decimal string }

const (
	maxU128          = "340282366920938463463374607431768211455"
	maxI128          = "170141183460469231731687303715884105727"
	minI128Magnitude = "170141183460469231731687303715884105728"
)

func fits128(digits string, negative, signed bool) bool {
	limit := maxU128
	if signed {
		limit = maxI128
		if negative {
			limit = minI128Magnitude
		}
	} else if negative {
		return false
	}
	return len(digits) < len(limit) || len(digits) == len(limit) && digits <= limit
}

// parse128 takes an entire integer token, as in a typed Number visitor.
func parse128(text string, signed bool) (string, error) {
	digits, negative := strings.CutPrefix(text, "-")
	if !fits128(digits, negative, signed) || digits == "" || len(digits) > 1 && digits[0] == '0' {
		return "", errors.New("invalid number")
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return "", errors.New("invalid number")
		}
	}
	if digits == "0" {
		return "", nil
	}
	return text, nil
}

func ParseInt128(text string) (Int128, error) {
	v, err := parse128(text, true)
	return Int128{v}, err
}

func ParseUint128(text string) (Uint128, error) {
	v, err := parse128(text, false)
	return Uint128{v}, err
}

func decimal128(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

func (n Int128) String() string  { return decimal128(n.decimal) }
func (n Uint128) String() string { return decimal128(n.decimal) }

func compare128(a, b string) int {
	negA, negB := strings.HasPrefix(a, "-"), strings.HasPrefix(b, "-")
	if negA != negB {
		if negA {
			return -1
		}
		return 1
	}
	if negA {
		a, b = b, a
	}
	if len(a) != len(b) {
		return cmp.Compare(len(a), len(b))
	}
	return strings.Compare(a, b)
}

func (n Int128) Cmp(other Int128) int   { return compare128(n.decimal, other.decimal) }
func (n Uint128) Cmp(other Uint128) int { return compare128(n.decimal, other.decimal) }

func (n Int128) MarshalJSON() ([]byte, error)  { return []byte(n.String()), nil }
func (n Uint128) MarshalJSON() ([]byte, error) { return []byte(n.String()), nil }
func (n Int128) MarshalText() ([]byte, error)  { return n.MarshalJSON() }
func (n Uint128) MarshalText() ([]byte, error) { return n.MarshalJSON() }
func (n *Int128) UnmarshalText(b []byte) error {
	value, err := ParseInt128(string(b))
	if err == nil {
		*n = value
	}
	return err
}

func (n *Uint128) UnmarshalText(b []byte) error {
	value, err := ParseUint128(string(b))
	if err == nil {
		*n = value
	}
	return err
}

// encoding/json calls UnmarshalJSON even for a quoted map key after
// checking for UnmarshalText. Command arguments do not pass through this
// path: the typed Value visitor rejects a string where it expects a number.
func unmarshal128(data []byte, parse func([]byte) error) error {
	if len(data) > 0 && data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		return parse([]byte(s))
	}
	return parse(data)
}

func (n *Int128) UnmarshalJSON(b []byte) error  { return unmarshal128(b, n.UnmarshalText) }
func (n *Uint128) UnmarshalJSON(b []byte) error { return unmarshal128(b, n.UnmarshalText) }

// VisitInteger128Key follows do_deserialize_{i,u}128 for MapKeyDeserializer.
// A key is read as its own JSON document. Unlike Value numbers, a key
// reaches this scanner even when arbitrary_precision is disabled.
func VisitInteger128Key(key string, signed bool, visit func(string) error) error {
	if len(key) == 0 || (key[0] != '-' && (key[0] < '0' || key[0] > '9')) {
		return errNumericKey
	}
	p := newParser([]byte(key))
	if key[0] == '-' {
		if !signed {
			return p.errf("number out of range")
		}
		p.advance()
	}
	start := p.pos
	if p.pos >= len(key) || key[p.pos] < '0' || key[p.pos] > '9' {
		if p.pos < len(key) {
			p.advance()
		}
		return p.consumed("invalid number")
	}
	p.advance()
	for p.pos < len(key) && key[p.pos] >= '0' && key[p.pos] <= '9' {
		if key[start] == '0' {
			return p.errf("invalid number")
		}
		p.advance()
	}
	if !fits128(key[start:p.pos], start != 0, signed) {
		return p.consumed("number out of range")
	}
	if err := visit(key[:p.pos]); err != nil {
		return p.consumed(err.Error())
	}
	if p.pos != len(key) {
		return errNumericKey
	}
	return nil
}
