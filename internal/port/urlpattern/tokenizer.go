// Copyright 2018-2021 the Deno authors. All rights reserved. MIT license.
//
// Translated from urlpattern 0.6.0, src/tokenizer.rs.
// Uses Unicode 18.0.0 IdStart and IdContinue tables generated from
// icu_properties 2.4.0 (see id_table_gen.go and LICENSE-UNICODE).

package urlpattern

import (
	"sort"
	"unicode/utf8"
)

// TokenType matches urlpattern::tokenizer::TokenType.
type TokenType uint8

const (
	TokenOpen TokenType = iota
	TokenClose
	TokenRegexp
	TokenName
	TokenChar
	TokenEscapedChar
	TokenOtherModifier
	TokenAsterisk
	TokenEnd
	TokenInvalidChar
)

func (t TokenType) String() string {
	switch t {
	case TokenOpen:
		return "Open"
	case TokenClose:
		return "Close"
	case TokenRegexp:
		return "Regexp"
	case TokenName:
		return "Name"
	case TokenChar:
		return "Char"
	case TokenEscapedChar:
		return "EscapedChar"
	case TokenOtherModifier:
		return "OtherModifier"
	case TokenAsterisk:
		return "Asterisk"
	case TokenEnd:
		return "End"
	case TokenInvalidChar:
		return "InvalidChar"
	default:
		return "Unknown"
	}
}

// Token matches urlpattern::tokenizer::Token.
type Token struct {
	Kind  TokenType
	Index int
	Value string
}

// TokenizePolicy matches urlpattern::tokenizer::TokenizePolicy.
type TokenizePolicy uint8

const (
	PolicyStrict TokenizePolicy = iota
	PolicyLenient
)

type tokenizer struct {
	input     string
	policy    TokenizePolicy
	tokenList []Token
	index     int
	nextIndex int
	codePoint rune
	hasCP     bool
}

func (t *tokenizer) getNextCodePoint() {
	r, sz := utf8.DecodeRuneInString(t.input[t.nextIndex:])
	t.codePoint = r
	t.hasCP = true
	t.nextIndex += sz
}

func (t *tokenizer) seekAndGetNextCodePoint(index int) {
	t.nextIndex = index
	t.getNextCodePoint()
}

func (t *tokenizer) addToken(kind TokenType, nextPos, valuePos, valueLen int) {
	t.tokenList = append(t.tokenList, Token{
		Kind:  kind,
		Index: t.index,
		Value: t.input[valuePos : valuePos+valueLen],
	})
	t.index = nextPos
}

func (t *tokenizer) addTokenDefaultLen(kind TokenType, nextPos, valuePos int) {
	t.addToken(kind, nextPos, valuePos, nextPos-valuePos)
}

func (t *tokenizer) addTokenDefaultPosAndLen(kind TokenType) {
	t.addTokenDefaultLen(kind, t.nextIndex, t.index)
}

func (t *tokenizer) processTokenizingError(nextPos, valuePos int, msg string) error {
	if t.policy == PolicyStrict {
		return errTokenizer(msg, valuePos)
	}
	t.addTokenDefaultLen(TokenInvalidChar, nextPos, valuePos)
	return nil
}

func tokenize(input string, policy TokenizePolicy) ([]Token, error) {
	if !utf8.ValidString(input) {
		return nil, errInvalidUTF8()
	}
	t := tokenizer{
		input:  input,
		policy: policy,
	}
	for t.index < len(t.input) {
		t.seekAndGetNextCodePoint(t.index)
		cp := t.codePoint
		if cp == '*' {
			t.addTokenDefaultPosAndLen(TokenAsterisk)
			continue
		}
		if cp == '+' || cp == '?' {
			t.addTokenDefaultPosAndLen(TokenOtherModifier)
			continue
		}
		if cp == '\\' {
			if t.index == len(t.input)-1 {
				if err := t.processTokenizingError(t.nextIndex, t.index, "incomplete escape code"); err != nil {
					return nil, err
				}
				continue
			}
			escapedIndex := t.nextIndex
			t.getNextCodePoint()
			t.addTokenDefaultLen(TokenEscapedChar, t.nextIndex, escapedIndex)
			continue
		}
		if cp == '\n' || cp == '\r' || cp == '\t' {
			t.index = t.nextIndex
			continue
		}
		if cp == '{' {
			t.addTokenDefaultPosAndLen(TokenOpen)
			continue
		}
		if cp == '}' {
			t.addTokenDefaultPosAndLen(TokenClose)
			continue
		}
		if cp == ':' {
			namePos := t.nextIndex
			nameStart := namePos
			for namePos < len(t.input) {
				t.seekAndGetNextCodePoint(namePos)
				first := namePos == nameStart
				if !isValidNameCodepoint(t.codePoint, first) {
					break
				}
				namePos = t.nextIndex
			}
			if namePos <= nameStart {
				if err := t.processTokenizingError(nameStart, t.index, "invalid name; must be at least length 1"); err != nil {
					return nil, err
				}
				continue
			}
			t.addTokenDefaultLen(TokenName, namePos, nameStart)
			continue
		}
		if cp == '(' {
			depth := 1
			regexpPos := t.nextIndex
			regexpStart := regexpPos
			hadErr := false
			for regexpPos < len(t.input) {
				t.seekAndGetNextCodePoint(regexpPos)
				if t.codePoint >= 0x80 || (regexpPos == regexpStart && t.codePoint == '?') {
					if err := t.processTokenizingError(regexpStart, t.index, "invalid regex: must not start with ?, and may only contain ascii"); err != nil {
						return nil, err
					}
					hadErr = true
					break
				}
				if t.codePoint == '\\' {
					if regexpPos == len(t.input)-1 {
						if err := t.processTokenizingError(regexpStart, t.index, "incomplete escape code"); err != nil {
							return nil, err
						}
						hadErr = true
						break
					}
					t.getNextCodePoint()
					if t.codePoint >= 0x80 {
						if err := t.processTokenizingError(regexpStart, t.index, "invalid regex: non ascii character was escaped"); err != nil {
							return nil, err
						}
						hadErr = true
						break
					}
					regexpPos = t.nextIndex
					continue
				}
				if t.codePoint == ')' {
					depth--
					if depth == 0 {
						regexpPos = t.nextIndex
						break
					}
				} else if t.codePoint == '(' {
					depth++
					if regexpPos == len(t.input)-1 {
						if err := t.processTokenizingError(regexpStart, t.index, "invalid regex: nested groups not closed"); err != nil {
							return nil, err
						}
						hadErr = true
						break
					}
					tempPos := t.nextIndex
					t.getNextCodePoint()
					if t.codePoint != '?' {
						if err := t.processTokenizingError(regexpStart, t.index, "invalid regex: nested groups must start with ?"); err != nil {
							return nil, err
						}
						hadErr = true
						break
					}
					t.nextIndex = tempPos
				}
				regexpPos = t.nextIndex
			}
			if hadErr {
				continue
			}
			if depth != 0 {
				if err := t.processTokenizingError(regexpStart, t.index, "invalid regex: missing closing )"); err != nil {
					return nil, err
				}
				continue
			}
			regexpLen := regexpPos - regexpStart - 1
			if regexpLen == 0 {
				if err := t.processTokenizingError(regexpStart, t.index, "invalid regex: length must be > 0"); err != nil {
					return nil, err
				}
				continue
			}
			t.addToken(TokenRegexp, regexpPos, regexpStart, regexpLen)
			continue
		}
		t.addTokenDefaultPosAndLen(TokenChar)
	}
	t.addTokenDefaultLen(TokenEnd, t.index, t.index)
	return t.tokenList, nil
}

func inRuneRanges(ranges []runeRange, cp uint32) bool {
	i := sort.Search(len(ranges), func(i int) bool {
		return ranges[i].hi >= cp
	})
	return i < len(ranges) && ranges[i].lo <= cp
}

func isValidNameCodepoint(cp rune, first bool) bool {
	u := uint32(cp)
	if first {
		return inRuneRanges(idStartRanges, u) || cp == '$' || cp == '_'
	}
	return inRuneRanges(idContinueRanges, u) || cp == '$' || cp == '\u200C' || cp == '\u200D'
}
