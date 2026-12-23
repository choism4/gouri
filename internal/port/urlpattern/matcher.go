// Copyright 2018-2021 the Deno authors. All rights reserved. MIT license.
//
// Translated from urlpattern 0.6.0, src/matcher.rs.

package urlpattern

import (
	"strings"
	"unicode/utf8"
)

// InnerMatcherKind selects the Matcher strategy.
type InnerMatcherKind uint8

const (
	MatcherLiteral InnerMatcherKind = iota
	MatcherSingleCapture
	MatcherRegExp
)

// Matcher mirrors urlpattern::matcher::Matcher.
type Matcher struct {
	Prefix      string
	Suffix      string
	Kind        InnerMatcherKind
	Literal     string
	HasFilter   bool
	Filter      rune
	AllowEmpty  bool
	RegExp      *RegExp
	RegExpErr   error
	IgnoreCase  bool
}

// Matches tests input against m and returns capture values (excluding group 0).
func (m *Matcher) Matches(input string) ([]*string, bool) {
	if !utf8.ValidString(input) {
		return nil, false
	}
	if len(m.Prefix)+len(m.Suffix) > 0 {
		if len(input) < len(m.Prefix)+len(m.Suffix) {
			return nil, false
		}
		if !strings.HasPrefix(input, m.Prefix) {
			return nil, false
		}
		if !strings.HasSuffix(input, m.Suffix) {
			return nil, false
		}
		input = input[len(m.Prefix) : len(input)-len(m.Suffix)]
	}

	switch m.Kind {
	case MatcherLiteral:
		if m.IgnoreCase {
			if strings.ToLower(input) == strings.ToLower(m.Literal) {
				return nil, true
			}
			return nil, false
		}
		if input == m.Literal {
			return nil, true
		}
		return nil, false
	case MatcherSingleCapture:
		if len(input) == 0 && !m.AllowEmpty {
			return nil, false
		}
		if m.HasFilter {
			if m.IgnoreCase {
				if strings.Contains(strings.ToLower(input), strings.ToLower(string(m.Filter))) {
					return nil, false
				}
			} else if strings.ContainsRune(input, m.Filter) {
				return nil, false
			}
		}
		v := input
		return []*string{&v}, true
	case MatcherRegExp:
		if m.RegExpErr != nil || m.RegExp == nil {
			return nil, false
		}
		return m.RegExp.Matches(input)
	default:
		return nil, false
	}
}
