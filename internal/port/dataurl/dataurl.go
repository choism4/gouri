// Copyright 2016-2024 The rust-url developers
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from data-url 0.3.2, src/lib.rs, src/mime.rs and src/forgiving_base64.rs.

// Package dataurl reads data: addresses as crate data-url 0.3.2 does.
package dataurl

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// Errors of Process and Decode.
var (
	ErrNotADataURL = errors.New("not a valid data url")
	ErrNoComma     = errors.New("data url is missing comma delimiting attributes and body")

	errAfterPadding = errors.New("alphabet symbol present after padding")
	errLoneSymbol   = errors.New("lone alphabet symbol present")
	errPadding      = errors.New("incorrect padding")
)

// DataURL is DataUrl.
type DataURL struct {
	MIME   MIME
	base64 bool
	body   string // encoded, with the fragment
}

// Process is DataUrl::process.
func Process(input string) (*DataURL, error) {
	control := func(r rune) bool { return r <= ' ' }
	rest := strings.TrimLeftFunc(input, control)
	for _, want := range []byte("data:") {
		for rest != "" && ignored(rest[0]) {
			rest = rest[1:]
		}
		if rest == "" || rest[0] != want && (want == ':' || rest[0]|0x20 != want) {
			return nil, ErrNotADataURL
		}
		rest = rest[1:]
	}
	rest = strings.TrimRightFunc(rest, control)
	at := strings.IndexAny(rest, ",#")
	if at < 0 || rest[at] == '#' {
		return nil, ErrNoComma
	}
	d := &DataURL{body: rest[at+1:]}
	header := strings.Trim(rest[:at], " \t\n\r")
	if without, ok := cutBase64(header); ok {
		header, d.base64 = without, true
	}
	d.MIME = parseHeader(header)
	return d, nil
}

// ignored are the bytes that the parser of addresses takes out.
func ignored(b byte) bool { return b == '\t' || b == '\n' || b == '\r' }

// cutBase64 removes ; and base64 from the end. There may be spaces between them.
func cutBase64(s string) (string, bool) {
	at := len(s)
	previous := func() byte {
		for at > 0 {
			at--
			if !ignored(s[at]) {
				return s[at]
			}
		}
		return 0
	}
	for _, want := range []byte("46esab") {
		if got := previous(); got != want && (want < 'a' || got|0x20 != want) {
			return "", false
		}
	}
	b := previous()
	for b == ' ' {
		b = previous()
	}
	return s[:at], b == ';'
}

func parseHeader(s string) MIME {
	var b strings.Builder
	if strings.HasPrefix(s, ";") {
		b.WriteString("text/plain")
	}
	query := false
	for i := range len(s) {
		c := s[i]
		switch {
		case ignored(c):
		case c < ' ', c >= 0x7f, query && strings.IndexByte(` "<>`, c) >= 0:
			fmt.Fprintf(&b, "%%%02X", c)
		default:
			query = query || c == '?'
			b.WriteByte(c)
		}
	}
	if m, ok := ParseMIME(b.String()); ok {
		return m
	}
	return MIME{"text", "plain", [][2]string{{"charset", "US-ASCII"}}}
}

// Decode is decode_to_vec. It leaves the fragment out.
func (d *DataURL) Decode() ([]byte, error) {
	out := make([]byte, 0, len(d.body))
	s := d.body
	for i := 0; i < len(s) && s[i] != '#'; i++ {
		if ignored(s[i]) {
			continue
		}
		if s[i] == '%' && i+2 < len(s) {
			if h, l := digit(s[i+1]), digit(s[i+2]); h < 16 && l < 16 {
				out = append(out, h<<4|l)
				i += 2
				continue
			}
		}
		out = append(out, s[i])
	}
	if d.base64 {
		return ForgivingBase64(out)
	}
	return out, nil
}

func digit(b byte) byte {
	switch {
	case '0' <= b && b <= '9':
		return b - '0'
	case 'a' <= b|0x20 && b|0x20 <= 'f':
		return b | 0x20 - 'a' + 10
	}
	return 16
}

// ForgivingBase64 is forgiving_base64::decode_to_vec: with or without padding, and with spaces between.
func ForgivingBase64(input []byte) ([]byte, error) {
	symbols, padding := make([]byte, 0, len(input)), 0
	for _, b := range input {
		switch {
		case '0' <= b && b <= '9', 'a' <= b|0x20 && b|0x20 <= 'z', b == '+', b == '/':
			if padding > 0 {
				return nil, errAfterPadding
			}
			symbols = append(symbols, b)
		case b == '=':
			padding++
		case strings.IndexByte(" \t\n\r\f", b) < 0:
			return nil, fmt.Errorf("symbol with codepoint %d not expected", b)
		}
	}
	switch rest := len(symbols) % 4; {
	case rest == 1:
		return nil, errLoneSymbol
	case padding != 0 && padding != (4-rest)%4:
		return nil, errPadding
	}
	out := make([]byte, base64.RawStdEncoding.DecodedLen(len(symbols)))
	n, err := base64.RawStdEncoding.Decode(out, symbols)
	return out[:n], err
}

// MIME is mime::Mime.
type MIME struct {
	Type, Subtype string
	Parameters    [][2]string
}

const whitespace = " \t\n\r"

// ParseMIME is Mime::from_str.
func ParseMIME(s string) (MIME, bool) {
	kind, rest, _ := strings.Cut(strings.Trim(s, whitespace), "/")
	subtype, parameters, _ := strings.Cut(rest, ";")
	subtype = strings.TrimRight(subtype, whitespace)
	if kind == "" || subtype == "" || !onlyToken(kind) || !onlyToken(subtype) {
		return MIME{}, false
	}
	m := MIME{Type: lower(kind), Subtype: lower(subtype)}
	split := strings.Split(parameters, ";")
	for i := 0; i < len(split); i++ {
		name, value, ok := strings.Cut(strings.TrimLeft(split[i], whitespace), "=")
		if !ok {
			continue
		}
		text := value
		if quoted, ok := strings.CutPrefix(value, `"`); ok {
			// A semicolon inside a quoted value belongs to it, so the value may go on in the next pieces.
			var b strings.Builder
			escaped := false
		pieces:
			for {
				for _, c := range quoted {
					switch {
					case escaped:
						escaped = false
						b.WriteRune(c)
					case c == '"':
						break pieces
					case c == '\\':
						escaped = true
					default:
						b.WriteRune(c)
					}
				}
				if i++; i == len(split) {
					if escaped {
						b.WriteByte('\\')
					}
					break
				}
				escaped = false
				b.WriteByte(';')
				quoted = split[i]
			}
			text = b.String()
		} else if text = strings.TrimRight(value, whitespace); text == "" {
			continue
		} else {
			value = text
		}
		// Only the piece with the name is looked at, as upstream.
		if name != "" && onlyToken(name) && !m.has(name) && validValue(value) {
			m.Parameters = append(m.Parameters, [2]string{lower(name), text})
		}
	}
	return m, true
}

// has compares a name as it is written with those in lower case, as upstream.
func (m MIME) has(name string) bool {
	for _, p := range m.Parameters {
		if p[0] == name {
			return true
		}
	}
	return false
}

func (m MIME) String() string {
	var b strings.Builder
	b.WriteString(m.Type + "/" + m.Subtype)
	for _, p := range m.Parameters {
		b.WriteString(";" + p[0] + "=")
		if p[1] != "" && onlyToken(p[1]) {
			b.WriteString(p[1])
		} else {
			b.WriteString(`"` + strings.NewReplacer(`"`, `\"`, `\`, `\\`).Replace(p[1]) + `"`)
		}
	}
	return b.String()
}

func validValue(s string) bool {
	for _, c := range s {
		if c != '\t' && (c < ' ' || c > '~' && c < 0x80 || c > 0xff) {
			return false
		}
	}
	return true
}

func onlyToken(s string) bool {
	for i := range len(s) {
		if c := s[i]; c <= ' ' || c >= 0x7f || strings.IndexByte(`"(),/:;<=>?@[\]{}`, c) >= 0 {
			return false
		}
	}
	return true
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c | 0x20
		}
	}
	return string(b)
}
