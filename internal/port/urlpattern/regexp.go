// Copyright 2018-2021 the Deno authors. All rights reserved. MIT license.
//
// RegExp backend wrapping Go's RE2-based regexp package, matching
// urlpattern 0.6.0's `impl RegExp for regex::Regex`.
//
// Note: urlpattern 0.6.0's `impl RegExp for regex::Regex` ignores `_flags`,
// so RegExp matching is case-sensitive even when UrlPatternOptions.IgnoreCase is true.
//
// Safety: both Rust `regex` and Go RE2 run in linear time (no backtracking) and
// reject lookaheads, lookbehinds, and backreferences. For constructs where Rust
// `regex` differs from Go RE2 (Unicode character classes \d/\D/\s/\S/\w/\W/\b/\B/\p/\P,
// character-class set operations &&/--/~~, nested character classes, or inline flags
// other than (?:...) and (?<name>...)), compileRegexp fails closed with
// ErrUnsupportedRegExp rather than guessing.

package urlpattern

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// RegExp holds a compiled linear-time regular expression.
type RegExp struct {
	re      *regexp.Regexp
	pattern string
}

// CompileRegExp validates and compiles pattern for urlpattern matching.
// Flags are ignored to match urlpattern 0.6.0's `impl RegExp for regex::Regex`.
func CompileRegExp(pattern string, _ string) (*RegExp, error) {
	if !utf8.ValidString(pattern) {
		return nil, errInvalidUTF8()
	}
	translated, err := translateAndValidateRustRegexp(pattern)
	if err != nil {
		return nil, err
	}
	re, err := regexp.Compile(translated)
	if err != nil {
		return nil, errRegExp()
	}
	return &RegExp{re: re, pattern: pattern}, nil
}

// PatternString returns the original pattern string before translation.
func (r *RegExp) PatternString() string {
	return r.pattern
}

// Matches matches text against r and returns capture groups (excluding group 0).
// Returns (nil, false) when text does not match or is invalid UTF-8.
func (r *RegExp) Matches(text string) ([]*string, bool) {
	if !utf8.ValidString(text) {
		return nil, false
	}
	idx := r.re.FindStringSubmatchIndex(text)
	if idx == nil {
		return nil, false
	}
	nGroups := len(idx)/2 - 1
	out := make([]*string, nGroups)
	for g := 0; g < nGroups; g++ {
		s, e := idx[(g+1)*2], idx[(g+1)*2+1]
		if s >= 0 && e >= 0 {
			val := text[s:e]
			out[g] = &val
		}
	}
	return out, true
}

func translateAndValidateRustRegexp(pattern string) (string, error) {
	var b strings.Builder
	b.Grow(len(pattern))
	inClass := false
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		if c == '\\' {
			if i+1 >= len(pattern) {
				return "", errRegExp()
			}
			next := pattern[i+1]
			switch next {
			case 'd', 'D', 's', 'S', 'w', 'W', 'b', 'B', 'p', 'P':
				// Rust regex defines these against Unicode 18.0.0; Go RE2 uses ASCII
				// (\d/\s/\w/\b) or Unicode 15.0.0 (\p/\P). Fail closed.
				return "", &Error{Kind: ErrUnsupportedRegExp, Msg: "\\" + string(next)}
			case '/':
				// Rust regex accepts \/ as literal '/'. Go RE2 rejects \/.
				b.WriteByte('/')
				i++
				continue
			default:
				b.WriteByte('\\')
				b.WriteByte(next)
				i++
				continue
			}
		}
		if inClass {
			switch c {
			case ']':
				inClass = false
				b.WriteByte(']')
			case '[':
				return "", &Error{Kind: ErrUnsupportedRegExp, Msg: "nested character class"}
			case '&', '-', '~':
				if i+1 < len(pattern) && pattern[i+1] == c && (c == '&' || c == '~' || (c == '-' && i > 0 && pattern[i-1] != '[')) {
					return "", &Error{Kind: ErrUnsupportedRegExp, Msg: "character class set operator"}
				}
				b.WriteByte(c)
			default:
				b.WriteByte(c)
			}
			continue
		}
		if c == '[' {
			inClass = true
			b.WriteByte('[')
			// Allow literal ']' as first char (or after '^').
			if i+1 < len(pattern) && pattern[i+1] == '^' {
				b.WriteByte('^')
				i++
			}
			if i+1 < len(pattern) && pattern[i+1] == ']' {
				b.WriteByte(']')
				i++
			}
			continue
		}
		if c == '(' && i+1 < len(pattern) && pattern[i+1] == '?' {
			if i+2 >= len(pattern) {
				return "", errRegExp()
			}
			third := pattern[i+2]
			if third == ':' {
				b.WriteString("(?:")
				i += 2
				continue
			}
			if third == '<' {
				if i+3 < len(pattern) && (pattern[i+3] == '=' || pattern[i+3] == '!') {
					return "", errRegExp()
				}
				b.WriteString("(?P<")
				i += 2
				continue
			}
			// Reject inline flags like (?i) / (?m) where Unicode folding differs.
			return "", &Error{Kind: ErrUnsupportedRegExp, Msg: "(?" + string(third)}
		}
		b.WriteByte(c)
	}
	return b.String(), nil
}
