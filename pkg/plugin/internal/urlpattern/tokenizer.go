// Package urlpattern is a Go port of the WHATWG URLPattern matching used by
// Tauri plugin scopes (the Rust urlpattern crate 0.6, as called by
// tauri-plugin-http's scope.rs). It covers constructor strings without a base
// URL and matching against absolute URLs.
package urlpattern

import (
	"fmt"
	"unicode"
	"unicode/utf8"
)

type tokenType int

const (
	tokOpen tokenType = iota
	tokClose
	tokRegexp
	tokName
	tokChar
	tokEscapedChar
	tokOtherModifier
	tokAsterisk
	tokEnd
	tokInvalidChar
)

type token struct {
	kind  tokenType
	index int
	value string
}

type tokenizePolicy int

const (
	policyStrict tokenizePolicy = iota
	policyLenient
)

type tokenizer struct {
	input     string
	policy    tokenizePolicy
	tokens    []token
	index     int
	nextIndex int
	cp        rune
}

func (t *tokenizer) getNextCodePoint() {
	r, size := utf8.DecodeRuneInString(t.input[t.nextIndex:])
	t.cp = r
	t.nextIndex += size
}

func (t *tokenizer) seek(index int) {
	t.nextIndex = index
	t.getNextCodePoint()
}

func (t *tokenizer) addToken(kind tokenType, nextPos, valuePos, valueLen int) {
	t.tokens = append(t.tokens, token{kind: kind, index: t.index, value: t.input[valuePos : valuePos+valueLen]})
	t.index = nextPos
}

func (t *tokenizer) addDefaultLen(kind tokenType, nextPos, valuePos int) {
	t.addToken(kind, nextPos, valuePos, nextPos-valuePos)
}

func (t *tokenizer) addDefault(kind tokenType) {
	t.addDefaultLen(kind, t.nextIndex, t.index)
}

func (t *tokenizer) fail(nextPos, valuePos int, msg string) error {
	if t.policy == policyStrict {
		return fmt.Errorf("tokenizer error: %s (at char %d)", msg, valuePos)
	}
	t.addDefaultLen(tokInvalidChar, nextPos, valuePos)
	return nil
}

func tokenize(input string, policy tokenizePolicy) ([]token, error) {
	t := &tokenizer{input: input, policy: policy}
	for t.index < len(t.input) {
		t.seek(t.index)
		switch {
		case t.cp == '*':
			t.addDefault(tokAsterisk)
			continue
		case t.cp == '+' || t.cp == '?':
			t.addDefault(tokOtherModifier)
			continue
		case t.cp == '\\':
			if t.index == len(t.input)-1 {
				if err := t.fail(t.nextIndex, t.index, "incomplete escape code"); err != nil {
					return nil, err
				}
				continue
			}
			escaped := t.nextIndex
			t.getNextCodePoint()
			t.addDefaultLen(tokEscapedChar, t.nextIndex, escaped)
			continue
		case t.cp == '\n' || t.cp == '\r' || t.cp == '\t':
			t.index = t.nextIndex
			continue
		case t.cp == '{':
			t.addDefault(tokOpen)
			continue
		case t.cp == '}':
			t.addDefault(tokClose)
			continue
		case t.cp == ':':
			namePos := t.nextIndex
			nameStart := namePos
			for namePos < len(t.input) {
				t.seek(namePos)
				if !isValidNameCodePoint(t.cp, namePos == nameStart) {
					break
				}
				namePos = t.nextIndex
			}
			if namePos <= nameStart {
				if err := t.fail(nameStart, t.index, "invalid name"); err != nil {
					return nil, err
				}
				continue
			}
			t.addDefaultLen(tokName, namePos, nameStart)
			continue
		case t.cp == '(':
			depth := 1
			regexpPos := t.nextIndex
			regexpStart := regexpPos
			failed := false
			for regexpPos < len(t.input) {
				t.seek(regexpPos)
				if t.cp > unicode.MaxASCII || (regexpPos == regexpStart && t.cp == '?') {
					if err := t.fail(regexpStart, t.index, "regexp must not start with ?, and may only contain ascii"); err != nil {
						return nil, err
					}
					failed = true
					break
				}
				if t.cp == '\\' {
					if regexpPos == len(t.input)-1 {
						if err := t.fail(regexpStart, t.index, "incomplete escape code"); err != nil {
							return nil, err
						}
						failed = true
						break
					}
					t.getNextCodePoint()
					if t.cp > unicode.MaxASCII {
						if err := t.fail(regexpStart, t.index, "non ascii character was escaped"); err != nil {
							return nil, err
						}
						failed = true
						break
					}
					regexpPos = t.nextIndex
					continue
				}
				if t.cp == ')' {
					depth--
					if depth == 0 {
						regexpPos = t.nextIndex
						break
					}
				} else if t.cp == '(' {
					depth++
					if regexpPos == len(t.input)-1 {
						if err := t.fail(regexpStart, t.index, "nested groups not closed"); err != nil {
							return nil, err
						}
						failed = true
						break
					}
					temp := t.nextIndex
					t.getNextCodePoint()
					if t.cp != '?' {
						if err := t.fail(regexpStart, t.index, "nested groups must start with ?"); err != nil {
							return nil, err
						}
						failed = true
						break
					}
					t.nextIndex = temp
				}
				regexpPos = t.nextIndex
			}
			if failed {
				continue
			}
			if depth != 0 {
				if err := t.fail(regexpStart, t.index, "missing closing )"); err != nil {
					return nil, err
				}
				continue
			}
			regexpLen := regexpPos - regexpStart - 1
			if regexpLen == 0 {
				if err := t.fail(regexpStart, t.index, "regexp length must be > 0"); err != nil {
					return nil, err
				}
				continue
			}
			t.addToken(tokRegexp, regexpPos, regexpStart, regexpLen)
			continue
		}
		t.addDefault(tokChar)
	}
	t.addDefaultLen(tokEnd, t.index, t.index)
	return t.tokens, nil
}

// isValidNameCodePoint follows the ID_Start / ID_Continue rules of the spec.
func isValidNameCodePoint(r rune, first bool) bool {
	if first {
		return r == '$' || r == '_' || unicode.In(r, unicode.L, unicode.Nl, unicode.Other_ID_Start)
	}
	return r == '$' || r == '‌' || r == '‍' ||
		unicode.In(r, unicode.L, unicode.Nl, unicode.Other_ID_Start, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc, unicode.Other_ID_Continue)
}
