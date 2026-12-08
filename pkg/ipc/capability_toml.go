package ipc

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// capabilityTOMLToJSON converts a Tauri capability TOML document into JSON.
//
// It implements the TOML subset capability files use: comments, bare/quoted/
// dotted keys, [tables], [[arrays of tables]], basic/literal/multi-line
// strings, booleans, numbers, (multi-line) arrays and inline tables. Anything
// outside that subset is reported as an error instead of being skipped.
func capabilityTOMLToJSON(data []byte) ([]byte, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("toml: document is not valid UTF-8")
	}
	p := &tomlParser{src: []rune(string(data)), line: 1}
	root := map[string]any{}
	if err := p.parseDocument(root); err != nil {
		return nil, err
	}
	return json.Marshal(root)
}

type tomlParser struct {
	src  []rune
	pos  int
	line int
}

func (p *tomlParser) errf(format string, args ...any) error {
	return fmt.Errorf("toml line %d: %s", p.line, fmt.Sprintf(format, args...))
}

func (p *tomlParser) eof() bool { return p.pos >= len(p.src) }

func (p *tomlParser) peek() rune {
	if p.eof() {
		return 0
	}
	return p.src[p.pos]
}

func (p *tomlParser) next() rune {
	r := p.src[p.pos]
	p.pos++
	if r == '\n' {
		p.line++
	}
	return r
}

// skipSpace skips spaces/tabs and, when newlines is true, newlines and comments.
func (p *tomlParser) skipSpace(newlines bool) {
	for !p.eof() {
		switch r := p.peek(); {
		case r == ' ' || r == '\t' || r == '\r':
			p.next()
		case r == '\n' && newlines:
			p.next()
		case r == '#':
			for !p.eof() && p.peek() != '\n' {
				p.next()
			}
		default:
			return
		}
	}
}

func (p *tomlParser) expectLineEnd() error {
	p.skipSpace(false)
	if p.eof() {
		return nil
	}
	if p.peek() != '\n' {
		return p.errf("unexpected %q after value", p.peek())
	}
	p.next()
	return nil
}

func (p *tomlParser) parseDocument(root map[string]any) error {
	current := root
	for {
		p.skipSpace(true)
		if p.eof() {
			return nil
		}
		if p.peek() == '[' {
			p.next()
			isArray := false
			if p.peek() == '[' {
				p.next()
				isArray = true
			}
			p.skipSpace(false)
			keys, err := p.parseKey()
			if err != nil {
				return err
			}
			p.skipSpace(false)
			if p.eof() || p.next() != ']' {
				return p.errf("expected ']' after table header")
			}
			if isArray {
				if p.eof() || p.next() != ']' {
					return p.errf("expected ']]' after array-of-tables header")
				}
			}
			tbl, err := p.openTable(root, keys, isArray)
			if err != nil {
				return err
			}
			current = tbl
			if err := p.expectLineEnd(); err != nil {
				return err
			}
			continue
		}
		if err := p.parseKeyValue(current); err != nil {
			return err
		}
		if err := p.expectLineEnd(); err != nil {
			return err
		}
	}
}

func (p *tomlParser) openTable(root map[string]any, keys []string, isArray bool) (map[string]any, error) {
	cur := root
	for i, k := range keys {
		last := i == len(keys)-1
		existing, ok := cur[k]
		if last && isArray {
			arr, _ := existing.([]any)
			if ok && arr == nil {
				return nil, p.errf("key %q is not an array of tables", k)
			}
			tbl := map[string]any{}
			cur[k] = append(arr, tbl)
			return tbl, nil
		}
		if !ok {
			tbl := map[string]any{}
			cur[k] = tbl
			cur = tbl
			continue
		}
		switch v := existing.(type) {
		case map[string]any:
			cur = v
		case []any:
			if len(v) == 0 {
				return nil, p.errf("key %q is an empty array", k)
			}
			tbl, ok := v[len(v)-1].(map[string]any)
			if !ok {
				return nil, p.errf("key %q is not a table", k)
			}
			cur = tbl
		default:
			return nil, p.errf("key %q is already a value", k)
		}
	}
	return cur, nil
}

func (p *tomlParser) parseKey() ([]string, error) {
	var keys []string
	for {
		p.skipSpace(false)
		var k string
		switch r := p.peek(); {
		case r == '"':
			s, err := p.parseBasicString()
			if err != nil {
				return nil, err
			}
			k = s
		case r == '\'':
			s, err := p.parseLiteralString()
			if err != nil {
				return nil, err
			}
			k = s
		default:
			start := p.pos
			for !p.eof() {
				c := p.peek()
				if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
					p.next()
					continue
				}
				break
			}
			if p.pos == start {
				return nil, p.errf("expected key, found %q", p.peek())
			}
			k = string(p.src[start:p.pos])
		}
		keys = append(keys, k)
		p.skipSpace(false)
		if p.peek() == '.' {
			p.next()
			continue
		}
		return keys, nil
	}
}

func (p *tomlParser) parseKeyValue(tbl map[string]any) error {
	keys, err := p.parseKey()
	if err != nil {
		return err
	}
	p.skipSpace(false)
	if p.eof() || p.next() != '=' {
		return p.errf("expected '=' after key %q", strings.Join(keys, "."))
	}
	p.skipSpace(false)
	val, err := p.parseValue()
	if err != nil {
		return err
	}
	cur := tbl
	for _, k := range keys[:len(keys)-1] {
		existing, ok := cur[k]
		if !ok {
			next := map[string]any{}
			cur[k] = next
			cur = next
			continue
		}
		next, ok := existing.(map[string]any)
		if !ok {
			return p.errf("key %q is already a value", k)
		}
		cur = next
	}
	last := keys[len(keys)-1]
	if _, dup := cur[last]; dup {
		return p.errf("duplicate key %q", last)
	}
	cur[last] = val
	return nil
}

func (p *tomlParser) parseValue() (any, error) {
	if p.eof() {
		return nil, p.errf("expected value")
	}
	switch r := p.peek(); {
	case r == '"':
		return p.parseBasicString()
	case r == '\'':
		return p.parseLiteralString()
	case r == '[':
		return p.parseArray()
	case r == '{':
		return p.parseInlineTable()
	case r == 't' || r == 'f':
		for _, lit := range []string{"true", "false"} {
			if p.hasPrefix(lit) {
				p.pos += len(lit)
				return lit == "true", nil
			}
		}
		return nil, p.errf("invalid value")
	default:
		start := p.pos
		for !p.eof() {
			c := p.peek()
			if (c >= '0' && c <= '9') || c == '-' || c == '+' || c == '.' || c == '_' || c == 'e' || c == 'E' {
				p.next()
				continue
			}
			break
		}
		lit := strings.ReplaceAll(string(p.src[start:p.pos]), "_", "")
		if lit == "" {
			return nil, p.errf("unsupported value starting with %q", r)
		}
		if i, err := strconv.ParseInt(lit, 10, 64); err == nil {
			return i, nil
		}
		f, err := strconv.ParseFloat(lit, 64)
		if err != nil {
			return nil, p.errf("invalid number %q", lit)
		}
		return f, nil
	}
}

func (p *tomlParser) hasPrefix(s string) bool {
	rs := []rune(s)
	if p.pos+len(rs) > len(p.src) {
		return false
	}
	return string(p.src[p.pos:p.pos+len(rs)]) == s
}

func (p *tomlParser) parseArray() ([]any, error) {
	p.next() // [
	out := []any{}
	for {
		p.skipSpace(true)
		if p.eof() {
			return nil, p.errf("unterminated array")
		}
		if p.peek() == ']' {
			p.next()
			return out, nil
		}
		v, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		p.skipSpace(true)
		if p.eof() {
			return nil, p.errf("unterminated array")
		}
		switch p.peek() {
		case ',':
			p.next()
		case ']':
		default:
			return nil, p.errf("expected ',' or ']' in array, found %q", p.peek())
		}
	}
}

func (p *tomlParser) parseInlineTable() (map[string]any, error) {
	p.next() // {
	out := map[string]any{}
	p.skipSpace(false)
	if p.peek() == '}' {
		p.next()
		return out, nil
	}
	for {
		p.skipSpace(false)
		if err := p.parseKeyValue(out); err != nil {
			return nil, err
		}
		p.skipSpace(false)
		if p.eof() {
			return nil, p.errf("unterminated inline table")
		}
		switch p.next() {
		case ',':
			continue
		case '}':
			return out, nil
		default:
			return nil, p.errf("expected ',' or '}' in inline table")
		}
	}
}

func (p *tomlParser) parseLiteralString() (string, error) {
	if p.hasPrefix("'''") {
		p.pos += 3
		if p.peek() == '\n' {
			p.next()
		}
		var b strings.Builder
		for !p.eof() {
			if p.hasPrefix("'''") {
				p.pos += 3
				return b.String(), nil
			}
			b.WriteRune(p.next())
		}
		return "", p.errf("unterminated multi-line literal string")
	}
	p.next()
	var b strings.Builder
	for !p.eof() {
		r := p.next()
		if r == '\'' {
			return b.String(), nil
		}
		if r == '\n' {
			break
		}
		b.WriteRune(r)
	}
	return "", p.errf("unterminated literal string")
}

func (p *tomlParser) parseBasicString() (string, error) {
	multi := p.hasPrefix(`"""`)
	if multi {
		p.pos += 3
		if p.peek() == '\n' {
			p.next()
		}
	} else {
		p.next()
	}
	var b strings.Builder
	for !p.eof() {
		if multi && p.hasPrefix(`"""`) {
			p.pos += 3
			return b.String(), nil
		}
		r := p.next()
		switch {
		case r == '"' && !multi:
			return b.String(), nil
		case r == '\n' && !multi:
			return "", p.errf("newline in basic string")
		case r == '\\':
			if p.eof() {
				return "", p.errf("unterminated escape")
			}
			e := p.next()
			switch e {
			case 'b':
				b.WriteByte('\b')
			case 't':
				b.WriteByte('\t')
			case 'n':
				b.WriteByte('\n')
			case 'f':
				b.WriteByte('\f')
			case 'r':
				b.WriteByte('\r')
			case '"':
				b.WriteByte('"')
			case '\\':
				b.WriteByte('\\')
			case 'u', 'U':
				n := 4
				if e == 'U' {
					n = 8
				}
				if p.pos+n > len(p.src) {
					return "", p.errf("short unicode escape")
				}
				code, err := strconv.ParseUint(string(p.src[p.pos:p.pos+n]), 16, 32)
				if err != nil {
					return "", p.errf("invalid unicode escape")
				}
				p.pos += n
				b.WriteRune(rune(code))
			case '\n', ' ', '\t', '\r':
				if !multi {
					return "", p.errf("invalid escape")
				}
				for !p.eof() && strings.ContainsRune(" \t\r\n", p.peek()) {
					p.next()
				}
			default:
				return "", p.errf("invalid escape \\%c", e)
			}
		default:
			b.WriteRune(r)
		}
	}
	return "", p.errf("unterminated string")
}
