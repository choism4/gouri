package main

import (
	"fmt"
	"regexp"
	"strings"
)

type tokKind uint8

const (
	tIdent tokKind = iota
	tPunct
	tLit
	tLifetime
)

type token struct {
	kind tokKind
	text string
	line int
	// match is the index of the matching bracket for ()[]{} tokens, else -1.
	match int
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isIdentPart(c byte) bool { return isIdentStart(c) || (c >= '0' && c <= '9') }

// lexRust splits Rust source into tokens, dropping comments and whitespace.
// Only the multi-character operators the parser looks at are joined (:: => ->
// == != <= >= && || ..).
func lexRust(src string) []token {
	var out []token
	line := 1
	add := func(k tokKind, s string, ln int) {
		out = append(out, token{kind: k, text: s, line: ln, match: -1})
	}
	n := len(src)
	for i := 0; i < n; {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case strings.HasPrefix(src[i:], "//"):
			for i < n && src[i] != '\n' {
				i++
			}
		case strings.HasPrefix(src[i:], "/*"):
			depth := 0
			for i < n {
				if strings.HasPrefix(src[i:], "/*") {
					depth++
					i += 2
				} else if strings.HasPrefix(src[i:], "*/") {
					depth--
					i += 2
					if depth == 0 {
						break
					}
				} else {
					if src[i] == '\n' {
						line++
					}
					i++
				}
			}
		case isStringStart(src[i:]):
			start, ln := i, line
			i = skipString(src, i)
			line += strings.Count(src[start:i], "\n")
			add(tLit, src[start:i], ln)
		case c == '\'':
			// Lifetime or char literal.
			if i+2 < n && isIdentStart(src[i+1]) && src[i+1] < 0x80 && src[i+2] != '\'' {
				j := i + 1
				for j < n && isIdentPart(src[j]) {
					j++
				}
				add(tLifetime, src[i:j], line)
				i = j
				break
			}
			j := i + 1
			for j < n && src[j] != '\'' {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			add(tLit, src[i:min(j+1, n)], line)
			i = j + 1
		case c >= '0' && c <= '9':
			j := i
			for j < n && (isIdentPart(src[j]) || (src[j] == '.' && j+1 < n && src[j+1] >= '0' && src[j+1] <= '9')) {
				j++
			}
			add(tLit, src[i:j], line)
			i = j
		case isIdentStart(c):
			if strings.HasPrefix(src[i:], "r#") && i+2 < n && isIdentStart(src[i+2]) {
				i += 2
			}
			j := i
			for j < n && isIdentPart(src[j]) {
				j++
			}
			add(tIdent, src[i:j], line)
			i = j
		default:
			s := src[i : i+1]
			if i+1 < n {
				switch src[i : i+2] {
				case "::", "=>", "->", "==", "!=", "<=", ">=", "&&", "||", "..":
					s = src[i : i+2]
				}
			}
			add(tPunct, s, line)
			i += len(s)
		}
	}
	var stack []int
	for i := range out {
		if out[i].kind != tPunct {
			continue
		}
		switch out[i].text {
		case "(", "[", "{":
			stack = append(stack, i)
		case ")", "]", "}":
			if len(stack) > 0 {
				o := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				out[o].match, out[i].match = i, o
			}
		}
	}
	return out
}

var stringStart = regexp.MustCompile("^(b?c?\"|b'|[bc]?r#*\")")

func isStringStart(s string) bool { return stringStart.MatchString(s[:min(len(s), 260)]) }

func skipString(src string, i int) int {
	raw := false
	for src[i] == 'b' || src[i] == 'c' || src[i] == 'r' {
		raw = raw || src[i] == 'r'
		i++
	}
	if raw {
		h := 0
		for src[i] == '#' {
			h++
			i++
		}
		end := `"` + strings.Repeat("#", h)
		k := strings.Index(src[i+1:], end)
		if k < 0 {
			return len(src)
		}
		return i + 1 + k + len(end)
	}
	q := src[i]
	for i++; i < len(src); i++ {
		if src[i] == '\\' {
			i++
		} else if src[i] == q {
			return i + 1
		}
	}
	return len(src)
}

// balanced reports the first bracket without a partner. The parser jumps along
// match indexes, so it must never see an unbalanced file.
func balanced(t []token) error {
	for _, k := range t {
		if k.kind == tPunct && len(k.text) == 1 && strings.Contains("()[]{}", k.text) && k.match < 0 {
			return fmt.Errorf("line %d: unbalanced %q", k.line, k.text)
		}
	}
	return nil
}
