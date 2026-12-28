// The MIT License (MIT)
//
// Copyright (c) 2014 Y. T. CHUNG
//
// Permission is hereby granted, free of charge, to any person obtaining a copy of
// this software and associated documentation files (the "Software"), to deal in
// the Software without restriction, including without limitation the rights to
// use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies of
// the Software, and to permit persons to whom the Software is furnished to do so,
// subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, FITNESS
// FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR
// COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER
// IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN
// CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
//
// Translated from rust-ini 0.21.3, src/lib.rs.

// Package ini translates the rust-ini 0.21 desktop file operations used by
// tauri-plugin-deep-link. Its load and write options changed in 2.6.2.
package ini

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Ini is Ini: the sections in their order. The first one has no name and is always there.
type Ini struct{ sections []*Section }

// Section is a section and its Properties.
type Section struct {
	name    *string
	entries []entry
}

type entry struct{ key, value string }

// Section returns the first section with that name, or nil.
func (i *Ini) Section(name string) *Section {
	for _, s := range i.sections {
		if s.name != nil && *s.name == name {
			return s
		}
	}
	return nil
}

// Get returns the first value of the key.
func (s *Section) Get(key string) (string, bool) {
	for _, e := range s.entries {
		if e.key == key {
			return e.value, true
		}
	}
	return "", false
}

// Insert replaces all values of the key. The key then is the last one, as upstream.
func (s *Section) Insert(key, value string) {
	s.Remove(key)
	s.entries = append(s.entries, entry{key, value})
}

// Remove removes all values of the key.
func (s *Section) Remove(key string) {
	s.entries = slices.DeleteFunc(s.entries, func(e entry) bool { return e.key == key })
}

// String is what write_to writes with EscapePolicy::Nothing.
func (i *Ini) String() string { return i.render(func(s string) string { return s }) }

// Escaped is write_to_file with the default EscapePolicy::Basics.
func (i *Ini) Escaped() string { return i.render(escapeBasic) }

var basicEscape = map[rune]byte{
	'\\': '\\', 0: '0', '\a': 'a', '\b': 'b', '\t': 't', '\n': 'n', '\v': 'v', '\f': 'f', '\r': 'r',
}

func escapeBasic(s string) string {
	var out strings.Builder
	for _, r := range s {
		if code, ok := basicEscape[r]; ok {
			out.WriteByte('\\')
			out.WriteByte(code)
		} else if r < 0x20 || r == 0x7f {
			fmt.Fprintf(&out, "\\x%04x", r)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func (i *Ini) render(escape func(string) string) string {
	var out strings.Builder
	first := true
	for _, s := range i.sections {
		if len(s.entries) > 0 {
			if !first {
				out.WriteByte('\n')
			}
			first = false
		}
		if s.name != nil {
			out.WriteString("[" + escape(*s.name) + "]\n")
		}
		for _, e := range s.entries {
			out.WriteString(escape(e.key) + "=" + escape(e.value) + "\n")
		}
	}
	return out.String()
}

// ParseError is ParseError.
type ParseError struct {
	Line, Col int
	Msg       string
}

func (e *ParseError) Error() string { return fmt.Sprintf("%d:%d %s", e.Line, e.Col, e.Msg) }

const eof = -1

type parser struct {
	defaults  bool
	text      []rune
	ch        rune // or eof
	line, col int
}

func (p *parser) bump() {
	if len(p.text) == 0 {
		p.ch = eof
		return
	}
	p.ch, p.text = p.text[0], p.text[1:]
	if p.ch == '\n' {
		p.line++
		p.col = 0
	} else {
		p.col++
	}
}

func (p *parser) err(msg string) error { return &ParseError{p.line + 1, p.col + 1, msg} }

// Parse is load_from_str_opt with enabled_quote and enabled_escape off. text is valid UTF-8.
func Parse(text string) (*Ini, error) { return parse(text, false) }

// ParseDefault is load_from_str with enabled_quote and enabled_escape.
func ParseDefault(text string) (*Ini, error) { return parse(text, true) }

func parse(text string, defaults bool) (*Ini, error) {
	p := &parser{text: []rune(text), defaults: defaults}
	p.bump()
	section := &Section{}
	result := &Ini{sections: []*Section{section}}
	key := ""
	open := func() error {
		p.bump()
		name, err := p.until("]")
		if err != nil {
			return err
		}
		p.bump()
		name = strings.TrimSpace(name)
		section = &Section{name: &name}
		result.sections = append(result.sections, section)
		return nil
	}
	for p.ch != eof {
		switch p.ch {
		case ';', '#':
			if p.col > 1 {
				return nil, p.err("doesn't support inline comment")
			}
			p.comment()
		case '[':
			if err := open(); err != nil {
				return nil, err
			}
		case '=', ':':
			if key == "" {
				return nil, p.err("missing key")
			}
			value, err := p.value()
			if err != nil {
				return nil, err
			}
			section.entries = append(section.entries, entry{key, value})
			key = ""
		case ' ', '\t':
			for p.ch == ' ' || p.ch == '\t' {
				p.bump()
			}
			switch p.ch {
			case '[':
				if err := open(); err != nil {
					return nil, err
				}
			case '\n', '\r':
				p.bump()
				continue
			default:
				if k, err := p.until("=:"); err == nil { // or it is only space at the end
					key = strings.TrimSpace(k)
				}
			}
		case '\n', '\r':
			p.bump()
		default:
			k, err := p.until("=:")
			if err != nil {
				return nil, err
			}
			key = strings.TrimSpace(k)
		}
		p.space()
	}
	return result, nil
}

// space is parse_whitespace_preserve_line_leading.
func (p *parser) space() {
	for {
		switch {
		case p.ch == '\n' || p.ch == '\r':
			p.bump()
			if p.ch == ' ' || p.ch == '\t' {
				return
			}
		case p.ch != eof && unicode.IsSpace(p.ch):
			p.bump()
		default:
			return
		}
	}
}

func (p *parser) comment() {
	for p.ch != eof {
		c := p.ch
		p.bump()
		if c == '\n' {
			return
		}
	}
}

// until is parse_str_until, with the end of the text as an error.
func (p *parser) until(ends string) (string, error) {
	s, err := p.read(ends)
	if err != nil {
		return "", err
	}
	if p.ch == eof {
		return "", p.unexpectedEOF(ends)
	}
	return s, nil
}

func (p *parser) unexpectedEOF(ends string) error {
	var list []string
	for _, c := range ends {
		list = append(list, "Some("+strconv.QuoteRune(c)+")")
	}
	if ends == "\n\r" {
		list = append(list, "None")
	}
	return p.err(`expecting "[` + strings.Join(list, ", ") + `]" but found EOF.`)
}

func (p *parser) read(ends string) (string, error) {
	var out strings.Builder
	for p.ch != eof && !strings.ContainsRune(ends, p.ch) {
		if p.ch != '\\' {
			out.WriteRune(p.ch)
			p.bump()
			continue
		}
		p.bump()
		if p.ch == eof {
			out.WriteByte('\\')
			break
		}
		switch {
		case p.ch == '\n': // line continuation
		case !p.defaults:
			out.WriteByte('\\')
			out.WriteRune(p.ch)
		case p.ch == 'x':
			var code [4]rune
			for i := range code {
				p.bump()
				if p.ch == eof {
					return "", p.unexpectedEOF(ends)
				}
				code[i] = p.ch
			}
			v, err := strconv.ParseUint(string(code[:]), 16, 16)
			if err != nil || !utf8.ValidRune(rune(v)) {
				return "", p.err(`unknown character in \xHH form`)
			}
			out.WriteRune(rune(v))
		default:
			if i := strings.IndexRune("0abtrn", p.ch); i >= 0 {
				out.WriteByte("\x00\a\b\t\r\n"[i])
			} else {
				out.WriteRune(p.ch)
			}
		}
		p.bump()
	}
	return out.String(), nil
}

func (p *parser) value() (string, error) {
	p.bump()
	for p.ch != eof && p.ch != '\n' && p.ch != '\r' && unicode.IsSpace(p.ch) {
		p.bump()
	}
	var quoted strings.Builder
	first := true
	for p.defaults && (p.ch == '"' || p.ch == '\'') {
		quote := p.ch
		p.bump()
		part, err := p.until(string(quote))
		if err != nil {
			return "", err
		}
		quoted.WriteString(part)
		p.bump()
		first = false
	}
	rest, err := p.read("\n\r")
	if err != nil {
		return "", err
	}
	if first {
		return strings.TrimSpace(rest), nil
	}
	return quoted.String() + strings.TrimRightFunc(rest, unicode.IsSpace), nil
}
