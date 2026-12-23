// Copyright (c) Individual contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from toml 1.0.6+spec-1.1.0 (src/ser/) and toml_writer
// 1.0.6+spec-1.1.0 (src/string.rs, src/value.rs).

package toml

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// MarshalTable serializes an ordered *Table matching toml::to_string in
// toml 1.0.6+spec-1.1.0 (with preserve_order).
func MarshalTable(t *Table) (string, error) {
	if t == nil {
		return "", nil
	}
	var b strings.Builder
	var path []string
	if err := writeDocumentTable(&b, &path, t, false); err != nil {
		return "", err
	}
	return b.String(), nil
}

func isArrayOfTables(v Value) bool {
	arr, ok := v.(*ArrayValue)
	if !ok || len(arr.Items) == 0 {
		return false
	}
	for _, it := range arr.Items {
		if _, ok := it.(*Table); !ok {
			return false
		}
	}
	return true
}

func writeDocumentTable(b *strings.Builder, prefix *[]string, t *Table, hasHeader bool) error {
	var children []Entry
	wroteBody := false
	for _, e := range t.entries {
		switch v := e.Value.(type) {
		case *Table:
			children = append(children, e)
		case *ArrayValue:
			if isArrayOfTables(v) {
				children = append(children, e)
			} else {
				writeKey(b, e.Key)
				b.WriteString(" = ")
				if err := writeValue(b, v); err != nil {
					return err
				}
				b.WriteByte('\n')
				wroteBody = true
			}
		default:
			writeKey(b, e.Key)
			b.WriteString(" = ")
			if err := writeValue(b, v); err != nil {
				return err
			}
			b.WriteByte('\n')
			wroteBody = true
		}
	}

	firstChild := true
	for _, e := range children {
		if hasHeader || wroteBody || !firstChild {
			b.WriteByte('\n')
		}
		firstChild = false
		wroteBody = false
		*prefix = append(*prefix, e.Key)
		switch v := e.Value.(type) {
		case *Table:
			// Skip pure-implicit header if it has only subtables/arrays-of-tables
			// matching toml 1.0.6's Table header suppression.
			if tableOnlyHasTables(v) {
				if err := writeDocumentTable(b, prefix, v, false); err != nil {
					*prefix = (*prefix)[:len(*prefix)-1]
					return err
				}
			} else {
				b.WriteByte('[')
				writeDottedKey(b, *prefix)
				b.WriteString("]\n")
				if err := writeDocumentTable(b, prefix, v, false); err != nil {
					*prefix = (*prefix)[:len(*prefix)-1]
					return err
				}
			}
		case *ArrayValue:
			for i, it := range v.Items {
				if i > 0 {
					b.WriteByte('\n')
				}
				b.WriteString("[[")
				writeDottedKey(b, *prefix)
				b.WriteString("]]\n")
				if err := writeDocumentTable(b, prefix, it.(*Table), true); err != nil {
					*prefix = (*prefix)[:len(*prefix)-1]
					return err
				}
			}
		}
		*prefix = (*prefix)[:len(*prefix)-1]
	}
	return nil
}

func tableOnlyHasTables(t *Table) bool {
	if len(t.entries) == 0 {
		return false
	}
	for _, e := range t.entries {
		switch v := e.Value.(type) {
		case *Table:
		case *ArrayValue:
			if !isArrayOfTables(v) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func writeDottedKey(b *strings.Builder, path []string) {
	for i, k := range path {
		if i > 0 {
			b.WriteByte('.')
		}
		writeKey(b, k)
	}
}

func writeKey(b *strings.Builder, key string) {
	if key != "" {
		bare := true
		for i := 0; i < len(key); i++ {
			if !isUnquotedKeyByte(key[i]) {
				bare = false
				break
			}
		}
		if bare {
			b.WriteString(key)
			return
		}
	}
	// TomlKeyBuilder::as_default: unquoted -> basic_pretty -> literal -> basic.
	// Tab (0x09) is allowed unescaped in both literal and basic keys.
	hasEscape := false
	hasEscapeCodes := false
	hasDQ := false
	hasSQ := false
	for i := 0; i < len(key); i++ {
		c := key[i]
		switch c {
		case '"':
			hasDQ = true
		case '\'':
			hasSQ = true
		case '\\':
			hasEscape = true
		case '\t':
			// allowed unescaped
		default:
			if c <= 0x1f || c == 0x7f {
				hasEscapeCodes = true
			}
		}
	}
	if !hasEscapeCodes && !hasEscape && !hasDQ {
		writeBasicString(b, key)
		return
	}
	if !hasEscapeCodes && !hasSQ {
		b.WriteByte('\'')
		b.WriteString(key)
		b.WriteByte('\'')
		return
	}
	writeBasicString(b, key)
}

// writeTomlString matches toml_writer::TomlStringBuilder::as_default:
// as_basic_pretty -> as_literal -> as_ml_basic_pretty -> as_ml_literal ->
// (ml_basic if newline else basic).
func writeTomlString(b *strings.Builder, s string) {
	hasEscapeCodes := false
	hasEscape := false
	hasNewline := false
	seqDQ, maxSeqDQ := 0, 0
	seqSQ, maxSeqSQ := 0, 0
	for _, r := range s {
		switch r {
		case '"':
			seqDQ++
			if seqDQ > maxSeqDQ {
				maxSeqDQ = seqDQ
			}
			seqSQ = 0
		case '\'':
			seqSQ++
			if seqSQ > maxSeqSQ {
				maxSeqSQ = seqSQ
			}
			seqDQ = 0
		case '\\':
			hasEscape = true
			seqDQ, seqSQ = 0, 0
		case '\n':
			hasNewline = true
			seqDQ, seqSQ = 0, 0
		case '\r':
			// toml_writer emits ml_basic for bare CR without a leading newline.
			seqDQ, seqSQ = 0, 0
			hasEscapeCodes = true
			continue
		default:
			seqDQ, seqSQ = 0, 0
			if r == '\t' {
				continue
			}
			if r < 0x20 || r == 0x7f {
				hasEscapeCodes = true
			}
		}
	}
	// Bare CR check (not followed by LF)
	for i := 0; i < len(s); i++ {
		if s[i] == '\r' && (i+1 >= len(s) || s[i+1] != '\n') {
			hasEscapeCodes = true
			break
		}
	}

	switch {
	case !hasEscapeCodes && !hasEscape && maxSeqDQ == 0 && !hasNewline:
		writeBasicString(b, s)
	case !hasEscapeCodes && maxSeqSQ == 0 && !hasNewline:
		b.WriteByte('\'')
		b.WriteString(s)
		b.WriteByte('\'')
	case !hasEscapeCodes && !hasEscape && maxSeqDQ <= 2:
		writeMLBasicString(b, s, hasNewline)
	case !hasEscapeCodes && maxSeqSQ <= 2:
		b.WriteString("'''")
		if hasNewline {
			b.WriteByte('\n')
		}
		b.WriteString(s)
		b.WriteString("'''")
	default:
		if hasNewline {
			writeMLBasicString(b, s, true)
		} else {
			writeBasicString(b, s)
		}
	}
}

// writeMLBasicString matches toml_writer-1.0.6+spec-1.1.0/src/string.rs:240-310.
// Escapes every double quote that would extend a run past 2 consecutive quotes.
func writeMLBasicString(b *strings.Builder, s string, hasNewline bool) {
	b.WriteString(`"""`)
	if hasNewline {
		b.WriteByte('\n')
	}
	stream := s
	for len(stream) > 0 {
		unescapedEnd := 0
		escapedStr := ""
		hasEscaped := false
		seqDQ := 0
		for i := 0; i < len(stream); i++ {
			c := stream[i]
			if c == '"' {
				seqDQ++
				if seqDQ > 2 {
					escapedStr = `\"`
					hasEscaped = true
					break
				}
			} else {
				seqDQ = 0
			}
			switch c {
			case 0x08:
				escapedStr = `\b`
				hasEscaped = true
			case 0x09:
				escapedStr = `\t`
				hasEscaped = true
			case 0x0a:
				// allowed unescaped in ml_basic
			case 0x0c:
				escapedStr = `\f`
				hasEscaped = true
			case 0x0d:
				escapedStr = `\r`
				hasEscaped = true
			case 0x22:
				// double quote handled above
			case 0x5c:
				escapedStr = `\\`
				hasEscaped = true
			default:
				if c <= 0x1f || c == 0x7f {
					escapedStr = ""
					hasEscaped = false
					goto flush
				}
			}
			if hasEscaped {
				break
			}
			unescapedEnd = i + 1
		}
	flush:
		b.WriteString(stream[:unescapedEnd])
		if hasEscaped {
			b.WriteString(escapedStr)
			stream = stream[unescapedEnd+1:]
		} else {
			stream = stream[unescapedEnd:]
			if len(stream) > 0 {
				fmt.Fprintf(b, `\u%04X`, uint32(stream[0]))
				stream = stream[1:]
			}
		}
	}
	b.WriteString(`"""`)
}

func writeValue(b *strings.Builder, v Value) error {
	switch x := v.(type) {
	case StringValue:
		writeTomlString(b, string(x))
	case IntegerValue:
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case FloatValue:
		writeFloat(b, float64(x))
	case BooleanValue:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case DatetimeValue:
		b.WriteString(Datetime(x).String())
	case *ArrayValue:
		b.WriteByte('[')
		for i, it := range x.Items {
			if i > 0 {
				b.WriteString(", ")
			}
			if err := writeValue(b, it); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case *Table:
		if len(x.entries) == 0 {
			b.WriteString("{}")
			return nil
		}
		b.WriteString("{ ")
		for i, e := range x.entries {
			if i > 0 {
				b.WriteString(", ")
			}
			writeKey(b, e.Key)
			b.WriteString(" = ")
			if err := writeValue(b, e.Value); err != nil {
				return err
			}
		}
		b.WriteString(" }")
	default:
		return newCustomError(fmt.Sprintf("unsupported value type %T", v))
	}
	return nil
}

func writeFloat(b *strings.Builder, f float64) {
	switch {
	case math.IsNaN(f):
		// Match toml_writer: normalize all parsed NaN values to "nan".
		b.WriteString("nan")
	case math.IsInf(f, 1):
		b.WriteString("inf")
	case math.IsInf(f, -1):
		b.WriteString("-inf")
	case f == 0:
		if math.Signbit(f) {
			b.WriteString("-0.0")
		} else {
			b.WriteString("0.0")
		}
	default:
		s := formatFloatRustTie(f)
		// Match toml_writer (Display for f64): ensure decimal point is present.
		if !strings.ContainsAny(s, ".eE") {
			s += ".0"
		}
		b.WriteString(s)
	}
}

// formatFloatRustTie formats a finite non-zero float64 using Go's shortest
// decimal representation and breaks exact midpoint ties away from zero to
// match Rust core::num::flt2dec (e.g. 1000000000000000.25 -> .3,
// 123456789012345.125 -> .13).
func formatFloatRustTie(f float64) string {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	neg := strings.HasPrefix(s, "-")
	mag := s
	if neg {
		mag = s[1:]
	}
	dot := strings.IndexByte(mag, '.')
	if dot < 0 || dot == len(mag)-1 {
		return s
	}
	last := mag[len(mag)-1]
	// strconv rounds exact ties to even, so only an even final digit can differ.
	if last != '0' && last != '2' && last != '4' && last != '6' && last != '8' {
		return s
	}
	fracDigits := len(mag) - dot - 1
	rf := new(big.Rat).SetFloat64(math.Abs(f))
	rs, ok := new(big.Rat).SetString(mag)
	if !ok {
		return s
	}
	diff := new(big.Rat).Sub(rf, rs)
	if diff.Sign() <= 0 {
		return s
	}
	// Exact midpoint check: diff == 0.5 * 10^(-fracDigits) == 1 / (2 * 10^fracDigits).
	denom := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(fracDigits)), nil)
	denom.Mul(denom, big.NewInt(2))
	half := new(big.Rat).SetFrac(big.NewInt(1), denom)
	if diff.Cmp(half) != 0 {
		return s
	}
	buf := []byte(mag)
	buf[len(buf)-1]++
	if neg {
		return "-" + string(buf)
	}
	return string(buf)
}

func writeBasicString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}
