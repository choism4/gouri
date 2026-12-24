// Package json5 converts JSON5 documents into standard JSON.
package json5

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ToJSON converts a JSON5 document (the format of tauri.conf.json5 and .json5 capability files) into standard JSON.
// It supports comments, trailing commas, unquoted identifier keys, single-quoted strings,
// line continuations, hexadecimal numbers, and leading/trailing decimal points and plus
// signs. Infinity and NaN are rejected because they have no JSON representation.
func ToJSON(src []byte) ([]byte, error) {
	p := &json5Parser{src: string(src)}
	p.skipSpace()
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.err != nil {
		return nil, p.err
	}
	if p.pos < len(p.src) {
		return nil, p.errorf("unexpected trailing content")
	}
	return json.Marshal(v)
}

type json5Parser struct {
	src string
	pos int
	err error
}

func (p *json5Parser) errorf(format string, args ...any) error {
	line := 1 + strings.Count(p.src[:min(p.pos, len(p.src))], "\n")
	return fmt.Errorf("json5 line %d: %s", line, fmt.Sprintf(format, args...))
}

func (p *json5Parser) skipSpace() {
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			p.pos++
		case strings.HasPrefix(p.src[p.pos:], "//"):
			end := strings.IndexAny(p.src[p.pos:], "\n\r")
			if end < 0 {
				p.pos = len(p.src)
			} else {
				p.pos += end
			}
		case strings.HasPrefix(p.src[p.pos:], "/*"):
			end := strings.Index(p.src[p.pos+2:], "*/")
			if end < 0 {
				p.err = p.errorf("unterminated block comment")
				p.pos = len(p.src)
				return
			}
			p.pos += end + 4
		default:
			r, size := utf8.DecodeRuneInString(p.src[p.pos:])
			if r == '\u00a0' || r == '\ufeff' || r == '\u2028' || r == '\u2029' || unicode.Is(unicode.Zs, r) {
				p.pos += size
				continue
			}
			return
		}
	}
}

func (p *json5Parser) value() (any, error) {
	if p.err != nil {
		return nil, p.err
	}
	if p.pos >= len(p.src) {
		return nil, p.errorf("unexpected end of input")
	}
	switch c := p.src[p.pos]; {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	case c == '"' || c == '\'':
		return p.str()
	case c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9'):
		return p.number()
	default:
		ident := p.identifier()
		switch ident {
		case "true":
			return true, nil
		case "false":
			return false, nil
		case "null":
			return nil, nil
		case "Infinity", "NaN":
			return nil, p.errorf("%s has no JSON equivalent", ident)
		case "":
			return nil, p.errorf("unexpected character %q", c)
		default:
			return nil, p.errorf("unexpected identifier %q", ident)
		}
	}
}

func (p *json5Parser) object() (any, error) {
	p.pos++ // {
	obj := map[string]any{}
	for {
		p.skipSpace()
		if p.err != nil {
			return nil, p.err
		}
		if p.pos >= len(p.src) {
			return nil, p.errorf("unterminated object")
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return obj, nil
		}
		var key string
		if c := p.src[p.pos]; c == '"' || c == '\'' {
			s, err := p.str()
			if err != nil {
				return nil, err
			}
			key = s
		} else {
			key = p.identifier()
			if key == "" {
				return nil, p.errorf("expected object key")
			}
		}
		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return nil, p.errorf("expected ':' after key %q", key)
		}
		p.pos++
		p.skipSpace()
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		obj[key] = v
		p.skipSpace()
		if p.pos < len(p.src) && p.src[p.pos] == ',' {
			p.pos++
			continue
		}
		p.skipSpace()
		if p.pos < len(p.src) && p.src[p.pos] == '}' {
			p.pos++
			return obj, nil
		}
		return nil, p.errorf("expected ',' or '}' in object")
	}
}

func (p *json5Parser) array() (any, error) {
	p.pos++ // [
	arr := []any{}
	for {
		p.skipSpace()
		if p.err != nil {
			return nil, p.err
		}
		if p.pos >= len(p.src) {
			return nil, p.errorf("unterminated array")
		}
		if p.src[p.pos] == ']' {
			p.pos++
			return arr, nil
		}
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		arr = append(arr, v)
		p.skipSpace()
		if p.pos < len(p.src) && p.src[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.pos < len(p.src) && p.src[p.pos] == ']' {
			p.pos++
			return arr, nil
		}
		return nil, p.errorf("expected ',' or ']' in array")
	}
}

func (p *json5Parser) identifier() string {
	start := p.pos
	for p.pos < len(p.src) {
		r, size := utf8.DecodeRuneInString(p.src[p.pos:])
		if r == '_' || r == '$' || unicode.IsLetter(r) || (p.pos > start && (unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Pc, r))) {
			p.pos += size
			continue
		}
		break
	}
	return p.src[start:p.pos]
}

func (p *json5Parser) str() (string, error) {
	quote := p.src[p.pos]
	p.pos++
	var b strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case c == quote:
			p.pos++
			return b.String(), nil
		case c == '\n' || c == '\r':
			return "", p.errorf("unescaped line break in string")
		case c == '\\':
			p.pos++
			if p.pos >= len(p.src) {
				return "", p.errorf("unterminated escape")
			}
			e := p.src[p.pos]
			p.pos++
			switch e {
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'v':
				b.WriteByte('\v')
			case '0':
				b.WriteByte(0)
			case '\n':
				// line continuation
			case '\r':
				if p.pos < len(p.src) && p.src[p.pos] == '\n' {
					p.pos++
				}
			case 'x':
				if p.pos+2 > len(p.src) {
					return "", p.errorf("short \\x escape")
				}
				n, err := strconv.ParseUint(p.src[p.pos:p.pos+2], 16, 8)
				if err != nil {
					return "", p.errorf("invalid \\x escape")
				}
				b.WriteRune(rune(n))
				p.pos += 2
			case 'u':
				if p.pos+4 > len(p.src) {
					return "", p.errorf("short \\u escape")
				}
				n, err := strconv.ParseUint(p.src[p.pos:p.pos+4], 16, 16)
				if err != nil {
					return "", p.errorf("invalid \\u escape")
				}
				p.pos += 4
				r := rune(n)
				if r >= 0xD800 && r < 0xDC00 && strings.HasPrefix(p.src[p.pos:], "\\u") && p.pos+6 <= len(p.src) {
					if lo, err := strconv.ParseUint(p.src[p.pos+2:p.pos+6], 16, 16); err == nil && lo >= 0xDC00 && lo < 0xE000 {
						r = (r-0xD800)<<10 + (rune(lo) - 0xDC00) + 0x10000
						p.pos += 6
					}
				}
				b.WriteRune(r)
			default:
				b.WriteByte(e)
			}
		default:
			b.WriteByte(c)
			p.pos++
		}
	}
	return "", p.errorf("unterminated string")
}

func (p *json5Parser) number() (any, error) {
	start := p.pos
	neg := false
	if c := p.src[p.pos]; c == '+' || c == '-' {
		neg = c == '-'
		p.pos++
	}
	rest := p.src[p.pos:]
	if strings.HasPrefix(rest, "Infinity") || strings.HasPrefix(rest, "NaN") {
		return nil, p.errorf("Infinity/NaN have no JSON equivalent")
	}
	if strings.HasPrefix(rest, "0x") || strings.HasPrefix(rest, "0X") {
		p.pos += 2
		hexStart := p.pos
		for p.pos < len(p.src) && strings.IndexByte("0123456789abcdefABCDEF", p.src[p.pos]) >= 0 {
			p.pos++
		}
		n, err := strconv.ParseUint(p.src[hexStart:p.pos], 16, 64)
		if err != nil {
			return nil, p.errorf("invalid hexadecimal number %q", p.src[start:p.pos])
		}
		s := strconv.FormatUint(n, 10)
		if neg {
			s = "-" + s
		}
		return json.Number(s), nil
	}
	numStart := p.pos
	for p.pos < len(p.src) && strings.IndexByte("0123456789.eE+-", p.src[p.pos]) >= 0 {
		p.pos++
	}
	lit := p.src[numStart:p.pos]
	if strings.HasPrefix(lit, ".") {
		lit = "0" + lit
	}
	if i := strings.IndexByte(lit, '.'); i >= 0 && (i == len(lit)-1 || lit[i+1] == 'e' || lit[i+1] == 'E') {
		lit = lit[:i+1] + "0" + lit[i+1:]
	}
	if _, err := strconv.ParseFloat(lit, 64); err != nil {
		return nil, p.errorf("invalid number %q", p.src[start:p.pos])
	}
	if neg {
		lit = "-" + lit
	}
	return json.Number(lit), nil
}
