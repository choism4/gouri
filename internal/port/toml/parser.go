// Copyright (c) Individual contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from toml 1.0.6+spec-1.1.0 (src/de/parser/document.rs,
// inline_table.rs, array.rs, value.rs, key.rs, mod.rs) and toml_parser
// 1.0.9+spec-1.1.0 (src/lexer/mod.rs, src/decoder/string.rs,
// src/decoder/scalar.rs).

package toml

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const utf8BOM = "\xef\xbb\xbf"

// Parse parses a TOML document into an ordered *Table matching
// toml::from_str::<toml::Table> in toml 1.0.6+spec-1.1.0.
func Parse(input string) (*Table, error) {
	if !utf8.ValidString(input) {
		return nil, newCustomError("invalid UTF-8")
	}
	p := &parser{
		src: input,
		pos: 0,
	}
	if strings.HasPrefix(p.src, utf8BOM) {
		p.pos = len(utf8BOM)
	}
	return p.parseDocument()
}

type keyPart struct {
	name string
	span Span
}

type tableHeader struct {
	path    []keyPart
	key     keyPart
	hasKey  bool
	span    Span
	isArray bool
}

// recursionLimit mirrors LIMIT in toml-1.0.6+spec-1.1.0/src/de/parser/mod.rs:71.
const recursionLimit = 80

type parser struct {
	src   string
	pos   int
	depth int
}

func (p *parser) eof() bool {
	return p.pos >= len(p.src)
}

func (p *parser) peek() byte {
	return p.src[p.pos]
}

func (p *parser) skipWS() {
	for !p.eof() {
		c := p.src[p.pos]
		if c == ' ' || c == '\t' {
			p.pos++
		} else {
			break
		}
	}
}

func (p *parser) skipComment() error {
	if p.eof() || p.src[p.pos] != '#' {
		return nil
	}
	p.pos++ // skip '#'
	for !p.eof() {
		c := p.src[p.pos]
		if c == '\n' {
			break
		}
		if c == '\r' {
			break
		}
		if (c <= 0x08) || (c >= 0x0A && c <= 0x1F) || c == 0x7F {
			return p.errAt("invalid comment character", p.pos, p.pos+1)
		}
		p.pos++
	}
	return nil
}

func (p *parser) consumeNewline() (bool, error) {
	if p.eof() {
		return false, nil
	}
	if p.src[p.pos] == '\n' {
		p.pos++
		return true, nil
	}
	if p.src[p.pos] == '\r' {
		if p.pos+1 < len(p.src) && p.src[p.pos+1] == '\n' {
			p.pos += 2
			return true, nil
		}
		return false, p.errAt("carriage return must be followed by newline", p.pos+1, p.pos+1)
	}
	return false, nil
}

func (p *parser) skipWSCommentsNewlines() error {
	for !p.eof() {
		p.skipWS()
		if p.eof() {
			return nil
		}
		if p.src[p.pos] == '#' {
			if err := p.skipComment(); err != nil {
				return err
			}
			continue
		}
		ok, err := p.consumeNewline()
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
	}
	return nil
}

func (p *parser) errAt(msg string, start, end int) *Error {
	return newParseError(p.src, msg, start, end)
}

func (p *parser) parseDocument() (*Table, error) {
	root := NewTable()
	root.input = p.src
	current := root
	var currentHeader *tableHeader

	finishTable := func() error {
		if currentHeader == nil {
			return nil
		}
		hdr := currentHeader
		currentHeader = nil
		if !hdr.hasKey {
			return nil
		}
		parent, err := p.descendPath(root, hdr.path, false)
		if err != nil {
			return err
		}
		if hdr.isArray {
			existing, ok := parent.Get(hdr.key.name)
			if !ok {
				arr := &ArrayValue{arrayOfTables: true}
				parent.Set(hdr.key.name, arr)
				parent.setKeySpan(hdr.key.name, hdr.key.span)
				parent.setValSpan(hdr.key.name, hdr.span)
				arr.Items = append(arr.Items, current)
				return nil
			}
			arr, ok := existing.(*ArrayValue)
			if !ok || !arr.arrayOfTables {
				return p.errAt("duplicate key", hdr.key.span.Start, hdr.key.span.End)
			}
			arr.Items = append(arr.Items, current)
			return nil
		}
		if _, exists := parent.Get(hdr.key.name); exists {
			return p.errAt("duplicate key", hdr.key.span.Start, hdr.key.span.End)
		}
		parent.Set(hdr.key.name, current)
		parent.setKeySpan(hdr.key.name, hdr.key.span)
		parent.setValSpan(hdr.key.name, hdr.span)
		return nil
	}

	for !p.eof() {
		p.skipWS()
		if p.eof() {
			break
		}
		c := p.src[p.pos]
		if c == '#' {
			if err := p.skipComment(); err != nil {
				return nil, err
			}
			if !p.eof() {
				if _, err := p.consumeNewline(); err != nil {
					return nil, err
				}
			}
			continue
		}
		if c == '\n' || c == '\r' {
			if _, err := p.consumeNewline(); err != nil {
				return nil, err
			}
			continue
		}
		if c == '[' {
			if err := finishTable(); err != nil {
				return nil, err
			}
			hdr, err := p.parseTableHeader()
			if err != nil {
				return nil, err
			}
			p.skipWS()
			if !p.eof() && p.src[p.pos] == '#' {
				if err := p.skipComment(); err != nil {
					return nil, err
				}
			}
			if !p.eof() {
				ok, err := p.consumeNewline()
				if err != nil {
					return nil, err
				}
				if !ok {
					return nil, p.errAt("invalid table header, expected newline or `#`", p.pos, p.pos+1)
				}
			}
			// Start new table (check duplicate & preserve implicit children)
			next := NewTable()
			next.span = hdr.span
			next.input = p.src
			if !hdr.isArray {
				parent, err := p.descendPath(root, hdr.path, false)
				if err != nil {
					return nil, err
				}
				if existing, ok := parent.Get(hdr.key.name); ok {
					t, isTable := existing.(*Table)
					if isTable && t.implicit && !t.dotted && !t.inline {
						parent.Delete(hdr.key.name)
						next = t
						next.implicit = false
						next.dotted = false
						next.span = hdr.span
					} else {
						return nil, p.errAt("duplicate key", hdr.key.span.Start, hdr.key.span.End)
					}
				}
			} else {
				// Validate target path for array of tables immediately so
				// errors point to the header line (matching toml 1.0.6).
				parent, err := p.descendPath(root, hdr.path, false)
				if err != nil {
					return nil, err
				}
				if existing, ok := parent.Get(hdr.key.name); ok {
					arr, ok := existing.(*ArrayValue)
					if !ok || !arr.arrayOfTables {
						return nil, p.errAt("duplicate key", hdr.key.span.Start, hdr.key.span.End)
					}
				}
			}
			current = next
			currentHeader = &hdr
			continue
		}

		path, key, err := p.parseDottedKey()
		if err != nil {
			return nil, err
		}
		p.skipWS()
		if p.eof() || p.src[p.pos] != '=' {
			return nil, p.errAt("key with no value, expected `=`", p.pos, p.pos)
		}
		p.pos++ // skip '='
		p.skipWS()
		val, valSpan, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		p.skipWS()
		if !p.eof() && p.src[p.pos] == '#' {
			if err := p.skipComment(); err != nil {
				return nil, err
			}
		}
		if !p.eof() {
			ok, err := p.consumeNewline()
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, p.errAt("invalid key-value pair, expected newline or `#`", p.pos, p.pos+1)
			}
		}

		dotted := len(path) > 0
		parent, err := p.descendPath(current, path, dotted)
		if err != nil {
			return nil, err
		}
		if dotted && !parent.implicit {
			return nil, p.errAt("duplicate key", key.span.Start, key.span.End)
		}
		if _, exists := parent.Get(key.name); exists {
			return nil, p.errAt("duplicate key", key.span.Start, key.span.End)
		}
		parent.Set(key.name, val)
		parent.setKeySpan(key.name, key.span)
		parent.setValSpan(key.name, valSpan)
	}

	if err := finishTable(); err != nil {
		return nil, err
	}
	return root, nil
}

func (p *parser) descendPath(table *Table, path []keyPart, dotted bool) (*Table, error) {
	cur := table
	for _, k := range path {
		existing, ok := cur.Get(k.name)
		if !ok {
			nt := NewTable()
			nt.implicit = true
			nt.dotted = dotted
			nt.span = k.span
			nt.input = p.src
			cur.Set(k.name, nt)
			cur.setKeySpan(k.name, k.span)
			cur.setValSpan(k.name, k.span)
			cur = nt
			continue
		}
		switch ex := existing.(type) {
		case *ArrayValue:
			if !ex.arrayOfTables || len(ex.Items) == 0 {
				return nil, p.errAt("cannot extend value of type array with a dotted key", k.span.Start, k.span.End)
			}
			last, ok := ex.Items[len(ex.Items)-1].(*Table)
			if !ok {
				return nil, p.errAt(fmt.Sprintf("cannot extend value of type %s with a dotted key", ex.Items[len(ex.Items)-1].TypeName()), k.span.Start, k.span.End)
			}
			cur = last
		case *Table:
			if ex.inline {
				return nil, p.errAt("cannot extend value of type inline table with a dotted key", k.span.Start, k.span.End)
			}
			if dotted && ex.implicit {
				ex.dotted = true
			}
			if dotted && !ex.implicit {
				return nil, p.errAt("duplicate key", k.span.Start, k.span.End)
			}
			cur = ex
		default:
			return nil, p.errAt(fmt.Sprintf("cannot extend value of type %s with a dotted key", ex.TypeName()), k.span.Start, k.span.End)
		}
	}
	return cur, nil
}

func (p *parser) parseTableHeader() (tableHeader, error) {
	start := p.pos
	isArray := false
	p.pos++ // skip first '['
	if !p.eof() && p.src[p.pos] == '[' {
		isArray = true
		p.pos++
	}
	p.skipWS()
	if p.eof() || p.src[p.pos] == ']' {
		return tableHeader{}, p.errAt("invalid table header, expected key", p.pos, p.pos)
	}
	path, key, err := p.parseDottedKey()
	if err != nil {
		return tableHeader{}, err
	}
	p.skipWS()
	if isArray {
		if p.pos+1 >= len(p.src) || p.src[p.pos] != ']' || p.src[p.pos+1] != ']' {
			return tableHeader{}, p.errAt("unclosed array table, expected `]]`", p.pos, p.pos)
		}
		p.pos += 2
	} else {
		if p.eof() || p.src[p.pos] != ']' {
			return tableHeader{}, p.errAt("unclosed table, expected `]`", p.pos, p.pos)
		}
		p.pos++
	}
	return tableHeader{
		path:    path,
		key:     key,
		hasKey:  true,
		span:    Span{Start: start, End: p.pos},
		isArray: isArray,
	}, nil
}

func (p *parser) parseDottedKey() ([]keyPart, keyPart, error) {
	var parts []keyPart
	for {
		p.skipWS()
		part, err := p.parseSimpleKey()
		if err != nil {
			return nil, keyPart{}, err
		}
		parts = append(parts, part)
		p.skipWS()
		if !p.eof() && p.src[p.pos] == '.' {
			p.pos++
			continue
		}
		break
	}
	if recursionLimit <= len(parts)-1 {
		return nil, keyPart{}, p.errAt("recursion limit", parts[0].span.Start, parts[len(parts)-1].span.End)
	}
	last := parts[len(parts)-1]
	return parts[:len(parts)-1], last, nil
}

func isUnquotedKeyByte(b byte) bool {
	return (b >= 'A' && b <= 'Z') ||
		(b >= 'a' && b <= 'z') ||
		(b >= '0' && b <= '9') ||
		b == '_' || b == '-'
}

func (p *parser) parseSimpleKey() (keyPart, error) {
	if p.eof() {
		return keyPart{}, p.errAt("expected key", p.pos, p.pos)
	}
	start := p.pos
	c := p.src[p.pos]
	if c == '"' {
		if strings.HasPrefix(p.src[p.pos:], `"""`) {
			return keyPart{}, p.errAt("invalid key, multiline strings cannot be keys", start, start+3)
		}
		s, err := p.parseBasicString()
		if err != nil {
			return keyPart{}, err
		}
		return keyPart{name: s, span: Span{Start: start, End: p.pos}}, nil
	}
	if c == '\'' {
		if strings.HasPrefix(p.src[p.pos:], `'''`) {
			return keyPart{}, p.errAt("invalid key, multiline strings cannot be keys", start, start+3)
		}
		s, err := p.parseLiteralString()
		if err != nil {
			return keyPart{}, err
		}
		return keyPart{name: s, span: Span{Start: start, End: p.pos}}, nil
	}
	for !p.eof() && isUnquotedKeyByte(p.src[p.pos]) {
		p.pos++
	}
	if p.pos == start {
		return keyPart{}, p.errAt("invalid unquoted key, expected letters, numbers, `-`, `_`", start, start+1)
	}
	return keyPart{name: p.src[start:p.pos], span: Span{Start: start, End: p.pos}}, nil
}

func (p *parser) parseValue() (Value, Span, error) {
	if p.eof() {
		return nil, Span{}, p.errAt("missing value for key, expected value", p.pos, p.pos)
	}
	start := p.pos
	c := p.src[p.pos]
	switch c {
	case '"':
		if strings.HasPrefix(p.src[p.pos:], `"""`) {
			s, err := p.parseMLBasicString()
			if err != nil {
				return nil, Span{}, err
			}
			return StringValue(s), Span{Start: start, End: p.pos}, nil
		}
		s, err := p.parseBasicString()
		if err != nil {
			return nil, Span{}, err
		}
		return StringValue(s), Span{Start: start, End: p.pos}, nil
	case '\'':
		if strings.HasPrefix(p.src[p.pos:], `'''`) {
			s, err := p.parseMLLiteralString()
			if err != nil {
				return nil, Span{}, err
			}
			return StringValue(s), Span{Start: start, End: p.pos}, nil
		}
		s, err := p.parseLiteralString()
		if err != nil {
			return nil, Span{}, err
		}
		return StringValue(s), Span{Start: start, End: p.pos}, nil
	case '[':
		arr, err := p.parseArray()
		if err != nil {
			return nil, Span{}, err
		}
		return arr, Span{Start: start, End: p.pos}, nil
	case '{':
		tbl, err := p.parseInlineTable()
		if err != nil {
			return nil, Span{}, err
		}
		return tbl, Span{Start: start, End: p.pos}, nil
	default:
		v, err := p.parseScalar()
		if err != nil {
			return nil, Span{}, err
		}
		return v, Span{Start: start, End: p.pos}, nil
	}
}

func (p *parser) parseBasicString() (string, error) {
	start := p.pos
	p.pos++ // skip opening '"'
	var b strings.Builder
	for !p.eof() {
		c := p.src[p.pos]
		if c == '"' {
			p.pos++
			return b.String(), nil
		}
		if c == '\\' {
			p.pos++
			r, err := p.parseEscape(start)
			if err != nil {
				return "", err
			}
			b.WriteRune(r)
			continue
		}
		if c == '\n' || c == '\r' {
			return "", p.errAt("unclosed basic string, expected `\"`", p.pos, p.pos)
		}
		if (c <= 0x08) || (c >= 0x0A && c <= 0x1F) || c == 0x7F {
			return "", p.errAt("invalid basic string", p.pos, p.pos+1)
		}
		b.WriteByte(c)
		p.pos++
	}
	return "", p.errAt("unclosed basic string, expected `\"`", p.pos, p.pos)
}

func (p *parser) parseMLBasicString() (string, error) {
	start := p.pos
	p.pos += 3 // skip opening '"""'
	if !p.eof() {
		if p.src[p.pos] == '\n' {
			p.pos++
		} else if p.src[p.pos] == '\r' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '\n' {
			p.pos += 2
		}
	}
	var b strings.Builder
	for !p.eof() {
		if strings.HasPrefix(p.src[p.pos:], `"""`) {
			q := 0
			for p.pos+q < len(p.src) && p.src[p.pos+q] == '"' {
				q++
			}
			if q > 5 {
				return "", p.errAt("invalid multi-line basic string", p.pos, p.pos+q)
			}
			// Up to 2 extra quotes before closing delimiter
			extra := q - 3
			for i := 0; i < extra; i++ {
				b.WriteByte('"')
			}
			p.pos += q
			return b.String(), nil
		}
		c := p.src[p.pos]
		if c == '\\' {
			p.pos++
			if !p.eof() && isLineEndingEscapeStart(p.src[p.pos:]) {
				// Skip whitespace and newlines until next non-ws char
				for !p.eof() {
					wc := p.src[p.pos]
					if wc == ' ' || wc == '\t' || wc == '\n' {
						p.pos++
						continue
					}
					if wc == '\r' {
						if p.pos+1 < len(p.src) && p.src[p.pos+1] == '\n' {
							p.pos += 2
							continue
						}
						return "", p.errAt("carriage return must be followed by newline", p.pos+1, p.pos+1)
					}
					break
				}
				continue
			}
			r, err := p.parseEscape(start)
			if err != nil {
				return "", err
			}
			b.WriteRune(r)
			continue
		}
		if c == '\r' {
			if p.pos+1 < len(p.src) && p.src[p.pos+1] == '\n' {
				b.WriteString("\r\n")
				p.pos += 2
				continue
			}
			return "", p.errAt("carriage return must be followed by newline", p.pos+1, p.pos+1)
		}
		if c == '\n' {
			b.WriteByte('\n')
			p.pos++
			continue
		}
		if (c <= 0x08) || (c >= 0x0B && c <= 0x1F) || c == 0x7F {
			return "", p.errAt("invalid multi-line basic string", p.pos, p.pos+1)
		}
		b.WriteByte(c)
		p.pos++
	}
	return "", p.errAt("unclosed multi-line basic string, expected `\"\"\"`", p.pos, p.pos)
}

func isLineEndingEscapeStart(s string) bool {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i >= len(s) {
		return false
	}
	return s[i] == '\n' || s[i] == '\r'
}

func (p *parser) parseEscape(_ int) (rune, error) {
	if p.eof() {
		return 0, p.errAt("missing escaped value", p.pos, p.pos)
	}
	c := p.src[p.pos]
	p.pos++
	switch c {
	case 'b':
		return '\b', nil
	case 'e':
		return 0x1b, nil // TOML 1.1 escape
	case 'f':
		return '\f', nil
	case 'n':
		return '\n', nil
	case 'r':
		return '\r', nil
	case 't':
		return '\t', nil
	case '\\':
		return '\\', nil
	case '"':
		return '"', nil
	case 'x':
		return p.parseHexEscape(2) // TOML 1.1 byte escape
	case 'u':
		return p.parseHexEscape(4)
	case 'U':
		return p.parseHexEscape(8)
	default:
		return 0, p.errAt("missing escaped value", p.pos-1, p.pos)
	}
}

func (p *parser) parseHexEscape(digits int) (rune, error) {
	start := p.pos
	if p.pos+digits > len(p.src) {
		return 0, p.errAt("too few unicode value digits", p.pos, p.pos)
	}
	hex := p.src[p.pos : p.pos+digits]
	for i := 0; i < digits; i++ {
		if !isHexDigit(hex[i]) {
			return 0, p.errAt("too few unicode value digits", start+i, start+i)
		}
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil || v > 0x10FFFF || (v >= 0xD800 && v <= 0xDFFF) {
		return 0, p.errAt("invalid value", start, start+digits)
	}
	p.pos += digits
	return rune(v), nil
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func (p *parser) parseLiteralString() (string, error) {
	p.pos++ // skip opening '\''
	start := p.pos
	for !p.eof() {
		c := p.src[p.pos]
		if c == '\'' {
			s := p.src[start:p.pos]
			p.pos++
			return s, nil
		}
		if c == '\n' || c == '\r' {
			return "", p.errAt("unclosed literal string, expected `'`", p.pos, p.pos)
		}
		if (c <= 0x08) || (c >= 0x0A && c <= 0x1F) || c == 0x7F {
			return "", p.errAt("invalid literal string", p.pos, p.pos+1)
		}
		p.pos++
	}
	return "", p.errAt("unclosed literal string, expected `'`", p.pos, p.pos)
}

func (p *parser) parseMLLiteralString() (string, error) {
	p.pos += 3 // skip opening "'''"
	if !p.eof() {
		if p.src[p.pos] == '\n' {
			p.pos++
		} else if p.src[p.pos] == '\r' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '\n' {
			p.pos += 2
		}
	}
	start := p.pos
	for !p.eof() {
		if strings.HasPrefix(p.src[p.pos:], `'''`) {
			q := 0
			for p.pos+q < len(p.src) && p.src[p.pos+q] == '\'' {
				q++
			}
			if q > 5 {
				return "", p.errAt("invalid multi-line literal string", p.pos, p.pos+q)
			}
			extra := q - 3
			s := p.src[start : p.pos+extra]
			p.pos += q
			return s, nil
		}
		c := p.src[p.pos]
		if c == '\r' {
			if p.pos+1 < len(p.src) && p.src[p.pos+1] == '\n' {
				p.pos += 2
				continue
			}
			return "", p.errAt("carriage return must be followed by newline", p.pos+1, p.pos+1)
		}
		if c == '\n' {
			p.pos++
			continue
		}
		if (c <= 0x08) || (c >= 0x0B && c <= 0x1F) || c == 0x7F {
			return "", p.errAt("invalid multi-line literal string", p.pos, p.pos+1)
		}
		p.pos++
	}
	return "", p.errAt("unclosed multi-line literal string, expected `'''`", p.pos, p.pos)
}

func (p *parser) parseArray() (*ArrayValue, error) {
	openPos := p.pos
	p.depth++
	if p.depth > recursionLimit {
		p.depth--
		return nil, p.errAt("recursion limit", openPos, openPos+1)
	}
	defer func() { p.depth-- }()
	p.pos++ // skip '['
	arr := &ArrayValue{}
	needComma := false
	for {
		if err := p.skipWSCommentsNewlines(); err != nil {
			return nil, err
		}
		if p.eof() {
			return nil, p.errAt("unclosed array, expected `]`", p.pos, p.pos)
		}
		c := p.src[p.pos]
		if c == ']' {
			p.pos++
			return arr, nil
		}
		if c == ',' {
			if !needComma {
				return nil, p.errAt("extra comma in array, expected value", p.pos, p.pos+1)
			}
			p.pos++
			needComma = false
			continue
		}
		if needComma {
			return nil, p.errAt("missing comma between array elements, expected `,`", p.pos, p.pos)
		}
		v, vSpan, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		arr.Items = append(arr.Items, v)
		arr.itemSpans = append(arr.itemSpans, vSpan)
		needComma = true
	}
}

func (p *parser) parseInlineTable() (*Table, error) {
	start := p.pos
	p.depth++
	if p.depth > recursionLimit {
		p.depth--
		return nil, p.errAt("recursion limit", start, start+1)
	}
	defer func() { p.depth-- }()
	p.pos++ // skip '{'
	tbl := NewTable()
	tbl.inline = true
	tbl.input = p.src
	needComma := false
	for {
		// TOML 1.1 (toml 1.0.6+spec-1.1.0) allows newlines and comments in inline tables
		if err := p.skipWSCommentsNewlines(); err != nil {
			return nil, err
		}
		if p.eof() {
			return nil, p.errAt("unclosed inline table, expected `}`", p.pos, p.pos)
		}
		c := p.src[p.pos]
		if c == '}' {
			p.pos++
			tbl.span = Span{Start: start, End: p.pos}
			return tbl, nil
		}
		if c == ',' {
			if !needComma {
				return nil, p.errAt("extra comma in inline table, expected key", p.pos, p.pos+1)
			}
			p.pos++
			needComma = false
			continue
		}
		if needComma {
			return nil, p.errAt("missing comma between key-value pairs, expected `,`", p.pos, p.pos)
		}
		path, key, err := p.parseDottedKey()
		if err != nil {
			return nil, err
		}
		p.skipWS()
		if p.eof() || p.src[p.pos] != '=' {
			return nil, p.errAt("key with no value, expected `=`", p.pos, p.pos)
		}
		p.pos++
		p.skipWS()
		val, valSpan, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		dotted := len(path) > 0
		parent, err := p.descendPath(tbl, path, dotted)
		if err != nil {
			return nil, err
		}
		if dotted && !parent.implicit {
			return nil, p.errAt("duplicate key", key.span.Start, key.span.End)
		}
		if _, exists := parent.Get(key.name); exists {
			return nil, p.errAt("duplicate key", key.span.Start, key.span.End)
		}
		parent.Set(key.name, val)
		parent.setKeySpan(key.name, key.span)
		parent.setValSpan(key.name, valSpan)
		needComma = true
	}
}

func isScalarTerm(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' ||
		b == ',' || b == ']' || b == '}' || b == '#'
}

func (p *parser) parseScalar() (Value, error) {
	start := p.pos
	for !p.eof() && !isScalarTerm(p.src[p.pos]) {
		p.pos++
	}
	raw := p.src[start:p.pos]

	// Datetime with space separator: YYYY-MM-DD HH:MM...
	if len(raw) == 10 && raw[4] == '-' && raw[7] == '-' &&
		p.pos+1 < len(p.src) && p.src[p.pos] == ' ' && isASCIIDigit(p.src[p.pos+1]) {
		// Only consume the space + time part if the following token starts with HH:
		saved := p.pos
		p.pos++ // skip space
		for !p.eof() && !isScalarTerm(p.src[p.pos]) {
			p.pos++
		}
		candidate := p.src[start:p.pos]
		if dt, err := ParseDatetime(candidate); err == nil {
			return DatetimeValue(dt), nil
		}
		// If it looks like a time right after the date (HH:), report error on full candidate
		if p.pos-saved >= 4 && p.src[saved+3] == ':' {
			return nil, p.errAt("invalid date-time", start, p.pos)
		}
		p.pos = saved
	}

	if raw == "" {
		return nil, p.errAt("missing value for key, expected value", start, start)
	}

	// Booleans
	if raw == "true" {
		return BooleanValue(true), nil
	}
	if raw == "false" {
		return BooleanValue(false), nil
	}

	// Special floats (preserve sign of NaN matching toml 1.0.6+spec-1.1.0).
	switch raw {
	case "inf", "+inf":
		return FloatValue(math.Inf(1)), nil
	case "-inf":
		return FloatValue(math.Inf(-1)), nil
	case "nan", "+nan":
		return FloatValue(math.NaN()), nil
	case "-nan":
		return FloatValue(math.Float64frombits(0xfff8000000000000)), nil
	}

	// Try datetime if it has ':' or date pattern YYYY-MM-DD
	if (len(raw) >= 5 && raw[2] == ':') || (len(raw) >= 10 && raw[4] == '-' && raw[7] == '-') {
		dt, err := ParseDatetime(raw)
		if err != nil {
			return nil, p.errAt("invalid date-time", start, p.pos)
		}
		return DatetimeValue(dt), nil
	}

	// Radix integers: 0x, 0o, 0b
	if strings.HasPrefix(raw, "0x") || strings.HasPrefix(raw, "0o") || strings.HasPrefix(raw, "0b") {
		return p.parseRadixInt(raw, start)
	}
	if strings.HasPrefix(raw, "+0x") || strings.HasPrefix(raw, "-0x") ||
		strings.HasPrefix(raw, "+0o") || strings.HasPrefix(raw, "-0o") ||
		strings.HasPrefix(raw, "+0b") || strings.HasPrefix(raw, "-0b") {
		return nil, p.errAt("invalid integer number", start, p.pos)
	}

	// Float vs integer
	if isFloatSyntax(raw) {
		f, err := p.parseFloat(raw, start)
		if err != nil {
			return nil, err
		}
		return FloatValue(f), nil
	}

	if isDecIntStart(raw[0]) {
		i, err := p.parseDecInt(raw, start)
		if err != nil {
			return nil, err
		}
		return IntegerValue(i), nil
	}

	return nil, p.errAt("string values must be quoted, expected literal string", start, p.pos)
}

func isDecIntStart(b byte) bool {
	return isASCIIDigit(b) || b == '+' || b == '-'
}

func isFloatSyntax(raw string) bool {
	return strings.ContainsAny(raw, ".eE")
}

func validateUnderscores(digits string, isDigit func(byte) bool) bool {
	if digits == "" || digits[0] == '_' || digits[len(digits)-1] == '_' {
		return false
	}
	prevUnder := false
	for i := 0; i < len(digits); i++ {
		c := digits[i]
		if c == '_' {
			if prevUnder {
				return false
			}
			prevUnder = true
			continue
		}
		if !isDigit(c) {
			return false
		}
		prevUnder = false
	}
	return true
}

func (p *parser) parseRadixInt(raw string, start int) (IntegerValue, error) {
	var base int
	var check func(byte) bool
	switch raw[1] {
	case 'x':
		base = 16
		check = isHexDigit
	case 'o':
		base = 8
		check = func(b byte) bool { return b >= '0' && b <= '7' }
	case 'b':
		base = 2
		check = func(b byte) bool { return b == '0' || b == '1' }
	}
	digits := raw[2:]
	if !validateUnderscores(digits, check) {
		return 0, p.errAt("invalid integer number", start, p.pos)
	}
	clean := strings.ReplaceAll(digits, "_", "")
	v, err := strconv.ParseInt(clean, base, 64)
	if err != nil {
		return 0, p.errAt("number too large to fit in target type", start, p.pos)
	}
	return IntegerValue(v), nil
}

func (p *parser) parseDecInt(raw string, start int) (IntegerValue, error) {
	digits := raw
	sign := ""
	if raw[0] == '+' || raw[0] == '-' {
		sign = raw[:1]
		digits = raw[1:]
	}
	if !validateUnderscores(digits, isASCIIDigit) {
		return 0, p.errAt("invalid integer number", start, p.pos)
	}
	if len(digits) > 1 && digits[0] == '0' {
		return 0, p.errAt("invalid integer number", start, p.pos)
	}
	clean := sign + strings.ReplaceAll(digits, "_", "")
	v, err := strconv.ParseInt(clean, 10, 64)
	if err != nil {
		return 0, p.errAt("number too large to fit in target type", start, p.pos)
	}
	return IntegerValue(v), nil
}

func (p *parser) parseFloat(raw string, start int) (float64, error) {
	s := raw
	sign := ""
	if len(s) > 0 && (s[0] == '+' || s[0] == '-') {
		sign = s[:1]
		s = s[1:]
	}
	if s == "" {
		return 0, p.errAt("invalid float", start, p.pos)
	}
	// Split exponent
	expPart := ""
	if idx := strings.IndexAny(s, "eE"); idx >= 0 {
		expPart = s[idx+1:]
		s = s[:idx]
		if expPart == "" {
			return 0, p.errAt("invalid float", start, p.pos)
		}
		if expPart[0] == '+' || expPart[0] == '-' {
			expPart = expPart[1:]
		}
		if !validateUnderscores(expPart, isASCIIDigit) {
			return 0, p.errAt("invalid float", start, p.pos)
		}
	}
	// Split fraction
	fracPart := ""
	intPart := s
	hasDot := false
	if idx := strings.IndexByte(s, '.'); idx >= 0 {
		hasDot = true
		intPart = s[:idx]
		fracPart = s[idx+1:]
		if fracPart == "" {
			return 0, p.errAt("invalid float", start, p.pos)
		}
		if !validateUnderscores(fracPart, isASCIIDigit) {
			return 0, p.errAt("invalid float", start, p.pos)
		}
	}
	if !hasDot && strings.IndexAny(raw, "eE") < 0 {
		return 0, p.errAt("invalid float", start, p.pos)
	}
	if !validateUnderscores(intPart, isASCIIDigit) {
		return 0, p.errAt("invalid float", start, p.pos)
	}
	if len(intPart) > 1 && intPart[0] == '0' {
		return 0, p.errAt("invalid float", start, p.pos)
	}
	clean := strings.ReplaceAll(raw, "_", "")
	f, err := strconv.ParseFloat(clean, 64)
	if err != nil {
		// Match toml 1.0.6+spec-1.1.0 src/de/deserializer/value.rs:107-114:
		// overflow to ±Inf is an error; subnormal underflow to 0.0 is allowed.
		_ = sign
		if math.IsInf(f, 0) {
			return 0, p.errAt("floating-point number overflowed", start, p.pos)
		}
		if numErr, ok := err.(*strconv.NumError); !ok || numErr.Err != strconv.ErrRange {
			return 0, p.errAt("invalid float", start, p.pos)
		}
	}
	return f, nil
}
