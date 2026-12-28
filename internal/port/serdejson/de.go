// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/config/parse.rs.
// Shared strict JSON reader only. Format discovery stays in tauriutils.

package serdejson

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Parse parses RFC 8259 JSON matching serde_json's rules:
//   - preserves duplicate object keys in *Object for typed struct checks
//   - rejects lone UTF-16 surrogates in \uXXXX escapes
//   - enforces serde_json's recursion limit of 128 nested containers
//   - rejects BOM, unescaped control chars, trailing commas, and trailing tokens
//   - parses "-0" as -0.0 and falls back to float64 for out-of-range integers
//
// The values are nil, bool, string, int64, uint64, float64, []any or *Object.
func Parse(data []byte) (any, error) { return newParser(data).parse(nil) }

// ParseCommand matches from_slice::<Value> with serde_json's default
// features. Parse is for round-trip conversion, including serialized
// responses and commands compiled with float_roundtrip.
func ParseCommand(data []byte) (any, error) {
	p := newParser(data)
	p.defaultFloats = true
	return p.parse(nil)
}

// Validate checks a complete JSON value with the same errors as Parse.
// It discards the decoded values while retaining all syntax, Unicode,
// number range and nesting checks.
func Validate(data []byte) error { return newParser(data).validate() }

// ValidateIgnoreOverflow validates the entire document including strings,
// but does not convert number tokens. Callers must still check the types
// and ranges of any values they consume.
func ValidateIgnoreOverflow(data []byte) error {
	p := newParser(data)
	p.ignoreOverflow = true
	return p.validate()
}

func (p *strictJSONParser) validate() error {
	p.validateOnly = true
	_, err := p.parse(nil)
	return err
}

func newParser(data []byte) *strictJSONParser {
	return &strictJSONParser{data: data, line: 1, col: 1, depth: recursionLimit}
}

// Selection describes which members a typed visitor consumes. A non-nil
// Fields slice marks a derived struct, including an empty one. Unknown keys
// are skipped as IgnoredAny. Member takes the canonical field name (or map
// key), Element the sequence index. Nil callbacks buffer children in full.
// Type validation and required field checks still belong to the visitor.
type Selection struct {
	Fields  []Field
	Member  func(string) *Selection
	Element func(int) *Selection

	// Visit checks a typed value before reading the next member or element.
	// With Visit set, Member or Fields admits a map and Element admits a
	// sequence. Other containers are reported to Visit as empty, at the
	// opening delimiter, as in peek_invalid_type.
	Visit func(any) error
	// An untagged enum buffers its input first and returns errors without
	// a position. The enclosing visitor supplies their position.
	Untagged bool
	// A positive limit ends a fixed tuple or positional struct visitor.
	MaxElements int
}

// ParseSelected preserves IgnoredAny semantics inside typed containers.
func ParseSelected(data []byte, selection *Selection) (any, error) {
	return newParser(data).parse(selection)
}

func (p *strictJSONParser) parse(selection *Selection) (any, error) {
	p.skipWS()
	v, err := p.parseValue(selection)
	if err != nil {
		return nil, err
	}
	if err := p.finish(); err != nil {
		return nil, err
	}
	return v, nil
}

func (p *strictJSONParser) finish() error {
	p.skipWS()
	if p.pos < len(p.data) {
		return p.errf("trailing characters")
	}
	return nil
}

const recursionLimit = 128

type strictJSONParser struct {
	defaultFloats  bool
	features       Features
	validateOnly   bool
	ignoreOverflow bool
	ignoring       bool
	data           []byte
	pos            int
	line           int
	col            int
	depth          int
}

// A peek points at the next byte. At EOF serde_json uses the position
// after consuming the last byte, including column zero following a newline.
func (p *strictJSONParser) errf(message string) error {
	if p.pos == len(p.data) {
		return p.consumed(message)
	}
	return fmt.Errorf("%s at line %d column %d", message, p.line, p.col)
}

func (p *strictJSONParser) consumed(message string) error {
	return fmt.Errorf("%s at line %d column %d", message, p.line, p.col-1)
}

func (p *strictJSONParser) advance() byte {
	b := p.data[p.pos]
	p.pos++
	if b == '\n' {
		p.line++
		p.col = 1
	} else {
		p.col++
	}
	return b
}

func (p *strictJSONParser) skipWS() {
	for p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ' ', '\t', '\r', '\n':
			p.advance()
		default:
			return
		}
	}
}

func (p *strictJSONParser) parseValue(selection *Selection) (any, error) {
	return p.selectedValue(selection, 0)
}

func (p *strictJSONParser) selectedValue(s *Selection, end byte) (any, error) {
	if s == nil || s.Visit == nil {
		return p.value(s)
	}
	if !s.Untagged && p.pos < len(p.data) {
		var unexpected any
		switch b := p.data[p.pos]; {
		case b == '{' && s.Member == nil && s.Fields == nil:
			unexpected = &Object{}
		case b == '[' && s.Element == nil:
			unexpected = []any{}
		}
		if unexpected != nil {
			if err := s.Visit(unexpected); err != nil {
				return nil, p.consumed(err.Error())
			}
			return nil, p.consumed("unexpected container for typed value")
		}
	}
	v, err := p.value(s)
	if err != nil {
		return nil, err
	}
	if err := s.Visit(v); err != nil {
		if s.Untagged && end != 0 {
			// end_map or end_seq still runs when an element failed.
			p.skipWS()
			if !p.consume(end) && end == ']' && p.consume(',') {
				p.skipWS()
			}
		}
		return nil, p.consumed(err.Error())
	}
	return v, nil
}

func (p *strictJSONParser) value(selection *Selection) (any, error) {
	if p.pos >= len(p.data) {
		return nil, p.errf("EOF while parsing a value")
	}
	switch p.data[p.pos] {
	case '{':
		return p.parseObject(selection)
	case '[':
		return p.parseArray(selection)
	case '"':
		return p.parseString()
	case 't':
		return p.parseLiteral("true", true)
	case 'f':
		return p.parseLiteral("false", false)
	case 'n':
		return p.parseLiteral("null", nil)
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return p.parseNumber()
	default:
		p.advance()
		return nil, fmt.Errorf("expected value at line %d column %d", p.line, p.col-1)
	}
}

func (p *strictJSONParser) parseLiteral(lit string, val any) (any, error) {
	for i := range lit {
		if p.pos == len(p.data) {
			return nil, p.consumed("EOF while parsing a value")
		}
		if p.advance() != lit[i] {
			return nil, p.consumed("expected ident")
		}
	}
	return val, nil
}

func (p *strictJSONParser) parseObject(selection *Selection) (*Object, error) {
	p.advance() // '{'
	p.depth--
	if p.depth == 0 {
		return nil, p.consumed("recursion limit exceeded")
	}
	defer func() { p.depth++ }()

	var obj *Object
	if !p.validateOnly {
		obj = &Object{arbitraryPrecision: p.features.ArbitraryPrecision}
	}
	var seen map[string]bool
	var names map[string]string
	if selection != nil && selection.Fields != nil {
		var err error
		names, err = fieldNames(selection.Fields)
		if err != nil {
			return nil, err
		}
		seen = make(map[string]bool)
	}
	p.skipWS()
	if p.pos < len(p.data) && p.data[p.pos] == '}' {
		p.advance()
		return obj, nil
	}
	for {
		p.skipWS()
		if p.pos >= len(p.data) {
			return nil, p.errf("EOF while parsing an object")
		}
		if p.data[p.pos] == '}' {
			return nil, p.errf("trailing comma")
		}
		if p.data[p.pos] != '"' {
			return nil, p.errf("key must be a string")
		}
		k, err := p.parseString()
		if err != nil {
			return nil, err
		}
		p.skipWS()
		canonical, known := names[k]
		if seen != nil && known {
			if seen[canonical] {
				return nil, p.consumed(fmt.Sprintf("duplicate field `%s`", canonical))
			}
			seen[canonical] = true
		}
		if p.pos >= len(p.data) {
			return nil, p.errf("EOF while parsing an object")
		}
		if p.data[p.pos] != ':' {
			return nil, p.errf("expected `:`")
		}
		p.advance()
		p.skipWS()
		if seen != nil && !known {
			if err := p.skipIgnored(); err != nil {
				return nil, err
			}
		} else {
			var child *Selection
			if selection != nil && selection.Member != nil {
				if names == nil {
					canonical = k
				}
				child = selection.Member(canonical)
			}
			v, err := p.selectedValue(child, '}')
			if err != nil {
				return nil, err
			}
			if obj != nil {
				obj.Pairs = append(obj.Pairs, Pair{Key: k, Val: v})
			}
		}
		p.skipWS()
		if p.pos >= len(p.data) {
			return nil, p.errf("EOF while parsing an object")
		}
		switch p.data[p.pos] {
		case ',':
			p.advance()
			p.skipWS()
			if p.pos == len(p.data) {
				return nil, p.consumed("EOF while parsing a value")
			}
		case '}':
			p.advance()
			return obj, nil
		default:
			return nil, p.errf("expected `,` or `}`")
		}
	}
}

func (p *strictJSONParser) parseArray(selection *Selection) ([]any, error) {
	p.advance() // '['
	p.depth--
	if p.depth == 0 {
		return nil, p.consumed("recursion limit exceeded")
	}
	defer func() { p.depth++ }()

	arr := make([]any, 0)
	p.skipWS()
	if p.pos == len(p.data) {
		return nil, p.consumed("EOF while parsing a list")
	}
	if p.pos < len(p.data) && p.data[p.pos] == ']' {
		p.advance()
		return arr, nil
	}
	for {
		p.skipWS()
		if p.pos < len(p.data) && p.data[p.pos] == ']' {
			return nil, p.errf("trailing comma")
		}
		var child *Selection
		if selection != nil && selection.Element != nil {
			child = selection.Element(len(arr))
		}
		v, err := p.selectedValue(child, ']')
		if err != nil {
			return nil, err
		}
		if !p.validateOnly {
			arr = append(arr, v)
		}
		p.skipWS()
		if p.pos >= len(p.data) {
			return nil, p.errf("EOF while parsing a list")
		}
		if selection != nil && selection.MaxElements > 0 && len(arr) == selection.MaxElements && p.data[p.pos] != ']' {
			if p.consume(',') {
				p.skipWS()
				if p.pos < len(p.data) && p.data[p.pos] == ']' {
					return nil, p.errf("trailing comma")
				}
			}
			return nil, p.errf("trailing characters")
		}
		switch p.data[p.pos] {
		case ',':
			p.advance()
		case ']':
			p.advance()
			return arr, nil
		default:
			return nil, p.errf("expected `,` or `]`")
		}
	}
}

func (p *strictJSONParser) parseHex4() (uint16, error) {
	// serde_json's slice reader consumes the entire four-byte escape
	// before checking it, including any bytes left at a premature EOF.
	if p.pos+4 > len(p.data) {
		for p.pos < len(p.data) {
			p.advance()
		}
		return 0, p.consumed("EOF while parsing a string")
	}
	var val uint16
	for i := 0; i < 4; i++ {
		b := p.advance()
		val <<= 4
		switch {
		case b >= '0' && b <= '9':
			val |= uint16(b - '0')
		case b >= 'a' && b <= 'f':
			val |= uint16(b-'a') + 10
		case b >= 'A' && b <= 'F':
			val |= uint16(b-'A') + 10
		default:
			for j := i + 1; j < 4; j++ {
				p.advance()
			}
			return 0, p.consumed("invalid escape")
		}
	}
	return val, nil
}

// plainStringWord recognizes eight unescaped ASCII bytes at once. A
// high bit means non-ASCII. For ASCII, subtraction sets a high bit for
// any byte below space, or zero after XOR with a quote or backslash.
// Any borrow across bytes already implies a match in the preceding byte.
// The scalar path handles each special byte and reports its exact position.
func plainStringWord(w uint64) bool {
	const ones uint64 = 0x0101010101010101
	const high = 0x80 * ones
	return (w|(w-0x20*ones)|((w^'"'*ones)-ones)|((w^'\\'*ones)-ones))&high == 0
}

func (p *strictJSONParser) parseString() (string, error) {
	p.advance() // '"'
	var out strings.Builder
	keep := !p.validateOnly && !p.ignoring
	first := p.pos
	for {
		// Copy unescaped runs as a whole. The column counts bytes even for
		// multibyte characters. A newline terminates the run as a control.
		start := p.pos
		end := start
		// Scan only the initial run. Retrying the word scan after every
		// escape costs more than the scalar loop on frequently escaped text.
		if start == first {
			for len(p.data)-end >= 8 && plainStringWord(binary.NativeEndian.Uint64(p.data[end:])) {
				end += 8
			}
		}
		for end < len(p.data) {
			c := p.data[end]
			if c == '"' || c == '\\' || c < 0x20 {
				break
			}
			if c >= utf8.RuneSelf && !p.ignoring {
				_, size := utf8.DecodeRune(p.data[end:])
				if size == 1 {
					p.pos = end
					p.col += end - start
					return "", p.errf("invalid unicode code point")
				}
				end += size
			} else {
				end++
			}
		}
		p.pos = end
		p.col += end - start
		if end == len(p.data) {
			return "", p.errf("EOF while parsing a string")
		}
		b := p.data[end]
		if b == '"' {
			p.advance()
			if !keep {
				return "", nil
			}
			if out.Len() == 0 {
				return string(p.data[start:end]), nil
			}
			out.Write(p.data[start:end])
			return out.String(), nil
		}
		if keep {
			// A long escaped value needs a buffer. Bound the initial size
			// by the next quote, so a short key cannot retain the rest of
			// its document. An escaped quote is a safe underestimate.
			if start == first && len(p.data)-start >= 4096 {
				if n := bytes.IndexByte(p.data[start:], '"'); n >= 4096 {
					out.Grow(n)
				}
			} else if out.Len() >= 4096 && out.Cap()-out.Len() < end-start+utf8.UTFMax {
				out.Grow(end - start + utf8.UTFMax)
			}
			out.Write(p.data[start:end])
		}
		if b < 0x20 {
			return "", p.errf("control character (\\u0000-\\u001F) found while parsing a string")
		}
		// The run ended at an escape.
		p.advance()
		if p.pos >= len(p.data) {
			return "", p.errf("EOF while parsing a string")
		}
		esc := p.advance()
		var decoded byte
		switch esc {
		case '"', '\\', '/':
			decoded = esc
		case 'b':
			decoded = '\b'
		case 'f':
			decoded = '\f'
		case 'n':
			decoded = '\n'
		case 'r':
			decoded = '\r'
		case 't':
			decoded = '\t'
		case 'u':
			u1, err := p.parseHex4()
			if err != nil {
				return "", err
			}
			if p.ignoring {
				continue
			}
			if u1 >= 0xD800 && u1 <= 0xDBFF {
				// Must be followed by \uDC00..\uDFFF.
				for _, want := range []byte{'\\', 'u'} {
					if p.pos == len(p.data) {
						return "", p.consumed("EOF while parsing a string")
					}
					if p.advance() != want {
						return "", p.consumed("unexpected end of hex escape")
					}
				}
				u2, err := p.parseHex4()
				if err != nil {
					return "", err
				}
				if u2 < 0xDC00 || u2 > 0xDFFF {
					return "", p.consumed("lone leading surrogate in hex escape")
				}
				r := 0x10000 + ((rune(u1) - 0xD800) << 10) + (rune(u2) - 0xDC00)
				if keep {
					out.WriteRune(r)
				}
			} else if u1 >= 0xDC00 && u1 <= 0xDFFF {
				// Matches serde_json's wording on standalone trailing surrogate.
				return "", p.consumed("lone leading surrogate in hex escape")
			} else {
				if keep {
					out.WriteRune(rune(u1))
				}
			}
			continue
		default:
			return "", p.consumed("invalid escape")
		}
		if keep {
			out.WriteByte(decoded)
		}
	}
}

var errNumericKey = errors.New("invalid value: expected key to be a number in quotes")

// NumericKeyError retains the visitor error until the application selects
// the float formatter of its serde_json release. A number cannot span lines.
type NumericKeyError struct {
	Err    error
	Column int
}

func (e *NumericKeyError) Error() string {
	return fmt.Sprintf("%s at line 1 column %d", e.Err, e.Column)
}
func (e *NumericKeyError) Unwrap() error { return e.Err }

// VisitNumericKey follows serde_json's MapKeyDeserializer for a Value.
// It deserializes a single number inside the key, retaining the inner
// column on a range/type error. Whitespace is not consumed on either side.
func VisitNumericKey(key string, visit func(any) error) error {
	if len(key) == 0 || (key[0] != '-' && (key[0] < '0' || key[0] > '9')) {
		return errNumericKey
	}
	p := newParser([]byte(key))
	v, err := p.parseNumber()
	if err != nil {
		return err
	}
	if err := visit(v); err != nil {
		return &NumericKeyError{Err: err, Column: p.col - 1}
	}
	if p.pos != len(key) {
		return errNumericKey
	}
	return nil
}

func (p *strictJSONParser) parseNumber() (any, error) {
	start := p.pos
	if p.data[p.pos] == '-' {
		p.advance()
	}
	if p.pos >= len(p.data) {
		return nil, p.errf("EOF while parsing a value")
	}
	if p.data[p.pos] == '0' {
		p.advance()
		if p.pos < len(p.data) && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
			return nil, p.errf("invalid number")
		}
	} else if p.data[p.pos] >= '1' && p.data[p.pos] <= '9' {
		for p.pos < len(p.data) && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
			p.advance()
		}
	} else {
		return nil, p.errf("invalid number")
	}
	isFloat := false
	if p.pos < len(p.data) && p.data[p.pos] == '.' {
		isFloat = true
		p.advance()
		if p.pos == len(p.data) {
			return nil, p.consumed("EOF while parsing a value")
		}
		if p.data[p.pos] < '0' || p.data[p.pos] > '9' {
			return nil, p.errf("invalid number")
		}
		for p.pos < len(p.data) && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
			p.advance()
		}
	}
	if p.pos < len(p.data) && (p.data[p.pos] == 'e' || p.data[p.pos] == 'E') {
		isFloat = true
		p.advance()
		if p.pos < len(p.data) && (p.data[p.pos] == '+' || p.data[p.pos] == '-') {
			p.advance()
		}
		if p.pos == len(p.data) {
			return nil, p.consumed("EOF while parsing a value")
		}
		if p.data[p.pos] < '0' || p.data[p.pos] > '9' {
			return nil, p.errf("invalid number")
		}
		for p.pos < len(p.data) && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
			p.advance()
		}
	}
	if p.ignoreOverflow || p.ignoring {
		return nil, nil
	}
	s := string(p.data[start:p.pos])
	if p.features.ArbitraryPrecision {
		return p.features.number(s), nil
	}
	if !isFloat {
		if s == "-0" {
			return math.Copysign(0, -1), nil
		}
		if !strings.HasPrefix(s, "-") {
			if u, err := strconv.ParseUint(s, 10, 64); err == nil {
				if u <= math.MaxInt64 {
					return int64(u), nil
				}
				return u, nil
			}
		} else {
			if i, err := strconv.ParseInt(s, 10, 64); err == nil {
				return i, nil
			}
		}
	}
	if p.defaultFloats {
		f := defaultFloat(s)
		if math.IsInf(f, 0) {
			return nil, p.numberOutOfRange(s)
		}
		return f, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		if numErr, ok := err.(*strconv.NumError); ok && numErr.Err == strconv.ErrRange {
			// Match serde_json: underflow to 0.0 is ok, overflow to Inf is an error.
			if !math.IsInf(f, 0) {
				return f, nil
			}
		}
		return nil, p.numberOutOfRange(s)
	}
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return nil, p.numberOutOfRange(s)
	}
	return f, nil
}

// skipIgnored mirrors deserialize_ignored_any. It checks JSON syntax but never
// converts numbers or combines surrogate pairs. Its explicit stack does not
// consume the recursion budget of the enclosing typed deserializer.
func (p *strictJSONParser) skipIgnored() error {
	p.ignoring = true
	defer func() { p.ignoring = false }()
	var stack []byte
	for {
		if p.pos == len(p.data) {
			return p.errf("EOF while parsing a value")
		}
		switch p.data[p.pos] {
		case '{', '[':
			end := byte(']')
			if p.advance() == '{' {
				end = '}'
			}
			p.skipWS()
			if !p.consume(end) {
				stack = append(stack, end)
				if end == '}' {
					if err := p.skipKey(); err != nil {
						return err
					}
				}
				continue
			}
		default:
			if _, err := p.parseValue(nil); err != nil {
				return err
			}
		}
		// A scalar or a complete container can finish several parent containers.
		for {
			if len(stack) == 0 {
				return nil
			}
			end := stack[len(stack)-1]
			p.skipWS()
			if p.consume(end) {
				stack = stack[:len(stack)-1]
				continue
			}
			if !p.consume(',') {
				if end == ']' {
					return p.errf("expected `,` or `]`")
				}
				return p.errf("expected `,` or `}`")
			}
			p.skipWS()
			if end == '}' {
				if err := p.skipKey(); err != nil {
					return err
				}
			}
			break
		}
	}
}

func (p *strictJSONParser) consume(c byte) bool {
	if p.pos == len(p.data) || p.data[p.pos] != c {
		return false
	}
	p.advance()
	return true
}

func (p *strictJSONParser) skipKey() error {
	if p.pos == len(p.data) || p.data[p.pos] != '"' {
		return p.errf("key must be a string")
	}
	if _, err := p.parseString(); err != nil {
		return err
	}
	p.skipWS()
	if !p.consume(':') {
		return p.errf("expected `:`")
	}
	p.skipWS()
	return nil
}
