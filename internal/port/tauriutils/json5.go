// Copyright 2018 Callum Oakley
// SPDX-License-Identifier: MIT
//
// Translated from json5 0.4.1 src/json5.pest, src/de.rs, and src/error.rs.

package tauriutils

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// JSON5Location is a 1-based line and column where a JSON5 error occurred.
type JSON5Location struct {
	Line   int
	Column int
}

// JSON5Error represents an error returned by ParseJSON5Any.
type JSON5Error struct {
	Msg      string
	Location *JSON5Location
}

// Error implements error.
func (e *JSON5Error) Error() string {
	return e.Msg
}

func json5LineCol(input string, pos int) (int, int) {
	line, col := 1, 1
	i := 0
	for i < pos && i < len(input) {
		r, size := utf8.DecodeRuneInString(input[i:])
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
		i += size
	}
	return line, col
}

func json5ErrAt(input string, pos int, msg string) *JSON5Error {
	line, col := json5LineCol(input, pos)
	return &JSON5Error{
		Msg:      fmt.Sprintf(" --> %d:%d\n  |\n  = %s", line, col, msg),
		Location: &JSON5Location{Line: line, Column: col},
	}
}

func json5MsgErr(input string, pos int, msg string) *JSON5Error {
	line, col := json5LineCol(input, pos)
	return &JSON5Error{
		Msg:      msg,
		Location: &JSON5Location{Line: line, Column: col},
	}
}

// ParseJSON5Any parses a JSON5 string into a Go representation mirroring
// json5::from_str::<serde_json::Value>:
//   - null   -> nil
//   - bool   -> bool
//   - number -> int64 (for json5::de::is_int) or float64 (non-finite becomes nil, matching serde_json::Value)
//   - string -> string
//   - array  -> []any
//   - object -> map[string]any (last key wins)
func ParseJSON5Any(input string) (any, error) {
	raw, err := ParseJSON5Raw(input)
	if err != nil {
		return nil, err
	}
	return rawToGenericValue(raw), nil
}

// ParseJSON5Raw parses a JSON5 string preserving source order, duplicate keys
// (*rawObject), and json5Float tokens for typed serde deserialization.
func ParseJSON5Raw(input string) (any, error) {
	p := &json5Parser{s: input}
	p.skipWSAndComments()
	val, err := p.parseValue()
	if err != nil {
		return nil, err
	}
	p.skipWSAndComments()
	if p.pos != len(p.s) {
		return nil, json5ErrAt(p.s, p.pos, "expected EOI")
	}
	return val, nil
}

type json5Parser struct {
	s   string
	pos int
}

func (p *json5Parser) eof() bool { return p.pos >= len(p.s) }

func (p *json5Parser) peekRune() (rune, int) {
	if p.eof() {
		return 0, 0
	}
	return utf8.DecodeRuneInString(p.s[p.pos:])
}

func isJSON5LineTerminator(r rune) bool {
	return r == '\n' || r == '\r' || r == '\u2028' || r == '\u2029'
}

func isJSON5Whitespace(r rune) bool {
	return r == '\t' || r == '\v' || r == '\f' || r == ' ' || r == '\u00A0' || r == '\uFEFF' ||
		unicode.Is(unicode.Zs, r) || isJSON5LineTerminator(r)
}

func (p *json5Parser) skipWSAndComments() {
	for !p.eof() {
		r, sz := p.peekRune()
		if isJSON5Whitespace(r) {
			p.pos += sz
			continue
		}
		if r == '/' && p.pos+1 < len(p.s) {
			next := p.s[p.pos+1]
			if next == '/' {
				p.pos += 2
				for !p.eof() {
					cr, csz := p.peekRune()
					if isJSON5LineTerminator(cr) {
						break
					}
					p.pos += csz
				}
				continue
			}
			if next == '*' {
				start := p.pos
				p.pos += 2
				closed := false
				for p.pos+1 < len(p.s) {
					if p.s[p.pos] == '*' && p.s[p.pos+1] == '/' {
						p.pos += 2
						closed = true
						break
					}
					_, csz := p.peekRune()
					p.pos += csz
				}
				if !closed {
					// Leave position at unclosed comment start so caller errors out.
					p.pos = start
					return
				}
				continue
			}
		}
		return
	}
}

func (p *json5Parser) parseValue() (any, error) {
	if p.eof() {
		return nil, json5ErrAt(p.s, p.pos, "expected value")
	}
	ch := p.s[p.pos]
	switch {
	case ch == '{':
		return p.parseObject()
	case ch == '[':
		return p.parseArray()
	case ch == '"' || ch == '\'':
		return p.parseString()
	case strings.HasPrefix(p.s[p.pos:], "null"):
		p.pos += 4
		return nil, nil
	case strings.HasPrefix(p.s[p.pos:], "true"):
		p.pos += 4
		return true, nil
	case strings.HasPrefix(p.s[p.pos:], "false"):
		p.pos += 5
		return false, nil
	case ch == '+' || ch == '-' || ch == '.' || (ch >= '0' && ch <= '9') ||
		strings.HasPrefix(p.s[p.pos:], "Infinity") || strings.HasPrefix(p.s[p.pos:], "NaN"):
		return p.parseNumber()
	default:
		return nil, json5ErrAt(p.s, p.pos, "expected value")
	}
}

func (p *json5Parser) parseObject() (*rawObject, error) {
	p.pos++ // '{'
	p.skipWSAndComments()
	obj := &rawObject{}
	if !p.eof() && p.s[p.pos] == '}' {
		p.pos++
		return obj, nil
	}
	for {
		p.skipWSAndComments()
		key, err := p.parseKey()
		if err != nil {
			return nil, err
		}
		p.skipWSAndComments()
		if p.eof() || p.s[p.pos] != ':' {
			return nil, json5ErrAt(p.s, p.pos, "expected ':'")
		}
		p.pos++
		p.skipWSAndComments()
		val, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		obj.pairs = append(obj.pairs, rawKV{Key: key, Val: val})
		p.skipWSAndComments()
		if p.eof() {
			return nil, json5ErrAt(p.s, p.pos, "expected ',' or '}'")
		}
		if p.s[p.pos] == ',' {
			p.pos++
			p.skipWSAndComments()
			if !p.eof() && p.s[p.pos] == '}' {
				p.pos++
				return obj, nil
			}
			continue
		}
		if p.s[p.pos] == '}' {
			p.pos++
			return obj, nil
		}
		return nil, json5ErrAt(p.s, p.pos, "expected ',' or '}'")
	}
}

func (p *json5Parser) parseArray() ([]any, error) {
	p.pos++ // '['
	p.skipWSAndComments()
	arr := make([]any, 0)
	if !p.eof() && p.s[p.pos] == ']' {
		p.pos++
		return arr, nil
	}
	for {
		p.skipWSAndComments()
		val, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		arr = append(arr, val)
		p.skipWSAndComments()
		if p.eof() {
			return nil, json5ErrAt(p.s, p.pos, "expected ',' or ']'")
		}
		if p.s[p.pos] == ',' {
			p.pos++
			p.skipWSAndComments()
			if !p.eof() && p.s[p.pos] == ']' {
				p.pos++
				return arr, nil
			}
			continue
		}
		if p.s[p.pos] == ']' {
			p.pos++
			return arr, nil
		}
		return nil, json5ErrAt(p.s, p.pos, "expected ',' or ']'")
	}
}

func (p *json5Parser) parseKey() (string, error) {
	if p.eof() {
		return "", json5ErrAt(p.s, p.pos, "expected key")
	}
	if p.s[p.pos] == '"' || p.s[p.pos] == '\'' {
		return p.parseString()
	}
	return p.parseIdentifier()
}

func isJSON5UnicodeLetter(r rune) bool {
	return unicode.Is(unicode.Lu, r) || unicode.Is(unicode.Ll, r) ||
		unicode.Is(unicode.Lt, r) || unicode.Is(unicode.Lm, r) ||
		unicode.Is(unicode.Lo, r) || unicode.Is(unicode.Nl, r)
}

func isJSON5IdentStartChar(r rune) bool {
	return isJSON5UnicodeLetter(r) || r == '$' || r == '_'
}

func isJSON5IdentPartChar(r rune) bool {
	return isJSON5IdentStartChar(r) ||
		unicode.Is(unicode.Mn, r) ||
		unicode.Is(unicode.Mc, r) ||
		unicode.Is(unicode.Nd, r) ||
		unicode.Is(unicode.Pc, r) ||
		r == '\u200C' || r == '\u200D'
}

func (p *json5Parser) parseIdentifier() (string, error) {
	start := p.pos
	var b strings.Builder
	// First: identifier_start
	if err := p.consumeIdentStart(&b); err != nil {
		return "", json5ErrAt(p.s, start, "expected key")
	}
	for !p.eof() {
		r, sz := p.peekRune()
		if r == '\\' && p.pos+1 < len(p.s) && p.s[p.pos+1] == 'u' {
			ch, err := p.parseUnicodeEscapeSequence(start)
			if err != nil {
				return "", err
			}
			b.WriteRune(ch)
			continue
		}
		if isJSON5IdentPartChar(r) && !isJSON5LineTerminator(r) && r != '\\' {
			b.WriteRune(r)
			p.pos += sz
			continue
		}
		break
	}
	return b.String(), nil
}

func (p *json5Parser) consumeIdentStart(b *strings.Builder) error {
	start := p.pos
	r, sz := p.peekRune()
	if r == '\\' && p.pos+1 < len(p.s) && p.s[p.pos+1] == 'u' {
		ch, err := p.parseUnicodeEscapeSequence(start)
		if err != nil {
			return err
		}
		b.WriteRune(ch)
		return nil
	}
	if isJSON5IdentStartChar(r) && !isJSON5LineTerminator(r) && r != '\\' {
		b.WriteRune(r)
		p.pos += sz
		return nil
	}
	return fmt.Errorf("not identifier_start")
}

func isASCIIHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isJSON5SingleEscapeChar(r rune) bool {
	switch r {
	case '\'', '"', '\\', 'b', 'f', 'n', 'r', 't', 'v':
		return true
	}
	return false
}

func json5SingleEscapeValue(r rune) string {
	switch r {
	case 'b':
		return "\u0008"
	case 'f':
		return "\u000C"
	case 'n':
		return "\n"
	case 'r':
		return "\r"
	case 't':
		return "\t"
	case 'v':
		return "\u000B"
	default:
		return string(r)
	}
}

func (p *json5Parser) parseString() (string, error) {
	start := p.pos
	quote := p.s[p.pos]
	p.pos++
	var b strings.Builder
	for !p.eof() {
		if p.s[p.pos] == quote {
			p.pos++
			return b.String(), nil
		}
		r, sz := p.peekRune()
		if r == '\\' {
			p.pos++
			if p.eof() {
				return "", json5ErrAt(p.s, start, "unterminated string")
			}
			er, esz := p.peekRune()
			// line_continuation: "\\" ~ line_terminator_sequence
			if er == '\r' {
				p.pos += esz
				if !p.eof() && p.s[p.pos] == '\n' {
					p.pos++
				}
				continue
			}
			if isJSON5LineTerminator(er) {
				p.pos += esz
				continue
			}
			// escape_sequence
			if isJSON5SingleEscapeChar(er) {
				p.pos += esz
				b.WriteString(json5SingleEscapeValue(er))
				continue
			}
			if er == '0' {
				p.pos += esz
				b.WriteByte(0)
				continue
			}
			if er == 'x' {
				p.pos += esz
				if p.pos+2 > len(p.s) || !isASCIIHexDigit(p.s[p.pos]) || !isASCIIHexDigit(p.s[p.pos+1]) {
					return "", json5ErrAt(p.s, p.pos, "expected hex_escape_sequence")
				}
				v, err := strconv.ParseUint(p.s[p.pos:p.pos+2], 16, 32)
				if err != nil {
					return "", json5MsgErr(p.s, start, "error parsing hex")
				}
				p.pos += 2
				b.WriteRune(rune(v))
				continue
			}
			if er == 'u' {
				p.pos -= 1 // rewind to '\\'
				ch, err := p.parseUnicodeEscapeSequence(start)
				if err != nil {
					return "", err
				}
				b.WriteRune(ch)
				continue
			}
			// non_escape_char: !(escape_char | line_terminator) ~ ANY
			if er >= '0' && er <= '9' {
				return "", json5ErrAt(p.s, p.pos, "unexpected escape digit")
			}
			p.pos += esz
			b.WriteRune(er)
			continue
		}
		if isJSON5LineTerminator(r) {
			return "", json5ErrAt(p.s, p.pos, "unescaped line terminator in string")
		}
		p.pos += sz
		b.WriteRune(r)
	}
	return "", json5ErrAt(p.s, start, "unterminated string")
}

// parseUnicodeEscapeSequence parses `\uXXXX` (and optional trailing `\uYYYY`
// surrogate pair). Mirrors parse_string_component in json5-0.4.1/src/de.rs:254-301.
func (p *json5Parser) parseUnicodeEscapeSequence(strStart int) (rune, error) {
	if p.pos+6 > len(p.s) || p.s[p.pos] != '\\' || p.s[p.pos+1] != 'u' {
		return 0, json5ErrAt(p.s, p.pos, "expected unicode_escape_sequence")
	}
	hex1 := p.s[p.pos+2 : p.pos+6]
	for i := 0; i < 4; i++ {
		if !isASCIIHexDigit(hex1[i]) {
			return 0, json5ErrAt(p.s, p.pos+2, "expected unicode_escape_sequence")
		}
	}
	v1, err := strconv.ParseUint(hex1, 16, 32)
	if err != nil {
		return 0, json5MsgErr(p.s, strStart, "error parsing hex")
	}
	p.pos += 6
	rc1 := uint32(v1)
	if rc1 >= 0xDC00 && rc1 <= 0xDFFF {
		return 0, json5MsgErr(p.s, strStart, "unexpected unicode trail surrogate")
	}
	if rc1 >= 0xD800 && rc1 <= 0xDBFF {
		if p.pos+6 > len(p.s) || p.s[p.pos] != '\\' || p.s[p.pos+1] != 'u' {
			return 0, json5MsgErr(p.s, strStart, "missing unicode trail surrogate")
		}
		hex2 := p.s[p.pos+2 : p.pos+6]
		for i := 0; i < 4; i++ {
			if !isASCIIHexDigit(hex2[i]) {
				return 0, json5MsgErr(p.s, strStart, "missing unicode trail surrogate")
			}
		}
		v2, err := strconv.ParseUint(hex2, 16, 32)
		if err != nil {
			return 0, json5MsgErr(p.s, strStart, "error parsing hex")
		}
		p.pos += 6
		rc2 := uint32(v2)
		if rc2 < 0xDC00 || rc2 > 0xDFFF {
			return 0, json5MsgErr(p.s, strStart, "expecting unicode trail surrogate")
		}
		// Match json5-0.4.1/src/de.rs:278 precedence:
		// ((rc1 - 0xD800) << 10) | (rc2 - 0xDC00) + 0x1_0000
		rc := ((rc1 - 0xD800) << 10) | ((rc2 - 0xDC00) + 0x10000)
		r := rune(rc)
		if !utf8.ValidRune(r) {
			return 0, json5MsgErr(p.s, strStart, "invalid non-BMP unicode sequence")
		}
		return r, nil
	}
	r := rune(rc1)
	if !utf8.ValidRune(r) {
		return 0, json5MsgErr(p.s, strStart, "invalid unicode character")
	}
	return r, nil
}

func (p *json5Parser) parseNumber() (any, error) {
	start := p.pos
	if !p.eof() && (p.s[p.pos] == '+' || p.s[p.pos] == '-') {
		p.pos++
	}
	if strings.HasPrefix(p.s[p.pos:], "Infinity") {
		p.pos += len("Infinity")
	} else if strings.HasPrefix(p.s[p.pos:], "NaN") {
		p.pos += len("NaN")
	} else if p.pos+2 <= len(p.s) && p.s[p.pos] == '0' && (p.s[p.pos+1] == 'x' || p.s[p.pos+1] == 'X') {
		p.pos += 2
		hexStart := p.pos
		for !p.eof() && isASCIIHexDigit(p.s[p.pos]) {
			p.pos++
		}
		if p.pos == hexStart {
			return nil, json5ErrAt(p.s, start, "expected hex_integer_literal")
		}
	} else {
		hasInt := false
		if !p.eof() && p.s[p.pos] == '0' {
			p.pos++
			hasInt = true
		} else if !p.eof() && p.s[p.pos] >= '1' && p.s[p.pos] <= '9' {
			p.pos++
			for !p.eof() && isASCIIDigit(p.s[p.pos]) {
				p.pos++
			}
			hasInt = true
		}
		if !p.eof() && p.s[p.pos] == '.' {
			p.pos++
			fracStart := p.pos
			for !p.eof() && isASCIIDigit(p.s[p.pos]) {
				p.pos++
			}
			if !hasInt && p.pos == fracStart {
				return nil, json5ErrAt(p.s, start, "expected decimal_literal")
			}
		} else if !hasInt {
			return nil, json5ErrAt(p.s, start, "expected decimal_literal")
		}
		if !p.eof() && (p.s[p.pos] == 'e' || p.s[p.pos] == 'E') {
			p.pos++
			if !p.eof() && (p.s[p.pos] == '+' || p.s[p.pos] == '-') {
				p.pos++
			}
			expStart := p.pos
			for !p.eof() && isASCIIDigit(p.s[p.pos]) {
				p.pos++
			}
			if p.pos == expStart {
				return nil, json5ErrAt(p.s, start, "expected exponent_part")
			}
		}
	}

	raw := p.s[start:p.pos]
	if isJSON5Int(raw) {
		if isJSON5HexLiteral(raw) {
			v, err := strconv.ParseUint(raw[2:], 16, 32)
			if err != nil {
				return nil, json5MsgErr(p.s, start, "error parsing hex")
			}
			return int64(v), nil
		}
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, json5MsgErr(p.s, start, "error parsing integer")
		}
		return v, nil
	}
	f, err := parseJSON5Number(raw)
	if err != nil {
		return nil, json5MsgErr(p.s, start, err.Error())
	}
	return json5Float(f), nil
}

func isJSON5HexLiteral(s string) bool {
	return len(s) > 2 && (s[:2] == "0x" || s[:2] == "0X")
}

func isJSON5Infinite(s string) bool {
	return s == "Infinity" || s == "-Infinity"
}

func isJSON5NaN(s string) bool {
	return s == "NaN" || s == "-NaN"
}

func isJSON5Int(s string) bool {
	return !strings.ContainsRune(s, '.') &&
		(isJSON5HexLiteral(s) || (!strings.ContainsRune(s, 'e') && !strings.ContainsRune(s, 'E'))) &&
		!isJSON5Infinite(s) && !isJSON5NaN(s)
}

func parseJSON5Number(s string) (float64, error) {
	switch s {
	case "Infinity":
		return math.Inf(1), nil
	case "-Infinity":
		return math.Inf(-1), nil
	case "NaN", "-NaN":
		return math.NaN(), nil
	}
	if isJSON5HexLiteral(s) {
		v, err := strconv.ParseUint(s[2:], 16, 32)
		if err != nil {
			return 0, fmt.Errorf("error parsing hex")
		}
		return float64(v), nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		if numErr, ok := err.(*strconv.NumError); ok && numErr.Err == strconv.ErrRange {
			// Match Rust's str::parse::<f64>: underflow to 0.0 is ok, overflow to Inf is an error.
			if math.IsInf(f, 0) {
				return 0, fmt.Errorf("error parsing number: too large")
			}
			return f, nil
		}
		return 0, fmt.Errorf("error parsing number")
	}
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, fmt.Errorf("error parsing number: too large")
	}
	return f, nil
}
