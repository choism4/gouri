package migrate

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// decodeRustString accepts exactly one UTF-8 Rust string token. Go quoting
// rules would give \012 an octal value, lose continued lines and reject
// Rust's braced Unicode escapes.
func decodeRustString(s string) (string, bool) {
	return decodeRustQuoted(s, false)
}

// Rust byte strings permit all eight bits in a hex escape but cannot
// contain a Unicode escape or non-ASCII source characters.
func decodeRustQuoted(s string, bytes bool) (string, bool) {
	hexBits := 7
	if bytes {
		hexBits = 8
		for i := 0; i < len(s); i++ {
			if s[i] >= utf8.RuneSelf {
				return "", false
			}
		}
	}
	if len(s) < 2 || !utf8.ValidString(s) {
		return "", false
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if strings.ContainsRune(s, '\r') {
		return "", false
	}
	if isRawStringStart(s, 0) {
		quote := strings.IndexByte(s, '"')
		if quote > 256 {
			return "", false
		}
		text := s[quote+1:]
		closing := `"` + s[1:quote]
		body, tail, ok := strings.Cut(text, closing)
		return body, ok && tail == ""
	}
	if s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	s = s[1 : len(s)-1]
	if !strings.ContainsAny(s, `\"`) {
		return s, true
	}
	var b strings.Builder
	b.Grow(len(s))
	for len(s) > 0 {
		i := strings.IndexAny(s, `\"`)
		if i < 0 {
			b.WriteString(s)
			break
		}
		if s[i] == '"' || i+1 == len(s) {
			return "", false
		}
		b.WriteString(s[:i])
		escape := s[i+1]
		s = s[i+2:]
		switch escape {
		case '\\', '"', '\'':
			b.WriteByte(escape)
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '0':
			b.WriteByte(0)
		case '\n':
			s = strings.TrimLeft(s, " \t\n")
		case 'x':
			if len(s) < 2 {
				return "", false
			}
			n, err := strconv.ParseUint(s[:2], 16, hexBits)
			if err != nil {
				return "", false
			}
			b.WriteByte(byte(n))
			s = s[2:]
		case 'u':
			if bytes || !strings.HasPrefix(s, "{") {
				return "", false
			}
			digits, rest, ok := strings.Cut(s[1:], "}")
			if !ok || strings.HasPrefix(digits, "_") {
				return "", false
			}
			digits = strings.ReplaceAll(digits, "_", "")
			n, err := strconv.ParseUint(digits, 16, 32)
			if len(digits) > 6 || err != nil || !utf8.ValidRune(rune(n)) {
				return "", false
			}
			b.WriteRune(rune(n))
			s = rest
		default:
			return "", false
		}
	}
	return b.String(), true
}
