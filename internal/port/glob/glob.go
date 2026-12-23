// Copyright 2014 The Rust Project Developers. See the COPYRIGHT
// file at the top-level directory of this distribution and at
// http://rust-lang.org/COPYRIGHT.
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0> or the MIT license
// <LICENSE-MIT or http://opensource.org/licenses/MIT>, at your
// option. This file may not be copied, modified, or distributed
// except according to those terms.
//
// Translated from glob 0.3.4, src/lib.rs.
// Missing: directory walk (glob, glob_with, Paths, GlobError, fill_todo) —
// tauri 2.12.7 src/scope/fs.rs and src/ipc/authority.rs use only glob::Pattern.

package glob

import (
	"fmt"
	"runtime"
	"strings"
	"unicode/utf8"
)

const (
	errorWildcards          = "wildcards are either regular `*` or recursive `**`"
	errorRecursiveWildcards = "recursive wildcards must form a single path component"
	errorInvalidRange       = "invalid range pattern"
	errorInvalidUTF8        = "invalid UTF-8"
)

// PatternError is returned by New when a pattern is syntactically invalid.
type PatternError struct {
	Pos int
	Msg string
}

// Error implements error, matching glob::PatternError Display.
func (e *PatternError) Error() string {
	return fmt.Sprintf("Pattern syntax error near position %d: %s", e.Pos, e.Msg)
}

// MatchOptions configures Pattern.MatchesWith.
// Zero value matches Rust Default (CaseSensitive: false). Use NewMatchOptions()
// to match MatchOptions::new() (CaseSensitive: true).
type MatchOptions struct {
	CaseSensitive            bool
	RequireLiteralSeparator  bool
	RequireLiteralLeadingDot bool
}

// NewMatchOptions returns default match options matching glob::MatchOptions::new().
func NewMatchOptions() MatchOptions {
	return MatchOptions{
		CaseSensitive:            true,
		RequireLiteralSeparator:  false,
		RequireLiteralLeadingDot: false,
	}
}

type tokenKind uint8

const (
	tokChar tokenKind = iota
	tokAnyChar
	tokAnySequence
	tokAnyRecursiveSequence
	tokAnyWithin
	tokAnyExcept
)

type charSpecifier struct {
	isRange bool
	start   rune
	end     rune
}

type patternToken struct {
	kind       tokenKind
	ch         rune
	specifiers []charSpecifier
}

type matchResult uint8

const (
	matchOK matchResult = iota
	matchSubPatternDoesntMatch
	matchEntirePatternDoesntMatch
)

// Pattern is a compiled Unix shell style glob pattern matching glob 0.3.4.
type Pattern struct {
	original     string
	tokens       []patternToken
	isRecursive  bool
	hasMetachars bool
}

// New compiles pattern into a Pattern.
func New(pattern string) (*Pattern, error) {
	return newWithPlatform(pattern, runtime.GOOS == "windows")
}

func newWithPlatform(pattern string, isWindows bool) (*Pattern, error) {
	if !utf8.ValidString(pattern) {
		return nil, &PatternError{Pos: 0, Msg: errorInvalidUTF8}
	}
	chars := []rune(pattern)
	var tokens []patternToken
	isRecursive := false
	hasMetachars := false
	i := 0

	for i < len(chars) {
		switch chars[i] {
		case '?':
			hasMetachars = true
			tokens = append(tokens, patternToken{kind: tokAnyChar})
			i++
		case '*':
			hasMetachars = true
			old := i
			for i < len(chars) && chars[i] == '*' {
				i++
			}
			count := i - old
			switch {
			case count > 2:
				return nil, &PatternError{Pos: old + 2, Msg: errorWildcards}
			case count == 2:
				var isValid bool
				if i == 2 || isSeparator(chars[i-count-1], isWindows) {
					if i < len(chars) && isSeparator(chars[i], isWindows) {
						i++
						isValid = true
					} else if i == len(chars) {
						isValid = true
					} else {
						return nil, &PatternError{Pos: i, Msg: errorRecursiveWildcards}
					}
				} else {
					return nil, &PatternError{Pos: old - 1, Msg: errorRecursiveWildcards}
				}
				if isValid {
					// Upstream quirk: checks len > 1, not > 0.
					if !(len(tokens) > 1 && tokens[len(tokens)-1].kind == tokAnyRecursiveSequence) {
						isRecursive = true
						tokens = append(tokens, patternToken{kind: tokAnyRecursiveSequence})
					}
				}
			default:
				tokens = append(tokens, patternToken{kind: tokAnySequence})
			}
		case '[':
			hasMetachars = true
			if i+4 <= len(chars) && chars[i+1] == '!' {
				if j := indexRune(chars[i+3:], ']'); j >= 0 {
					cs := parseCharSpecifiers(chars[i+2 : i+3+j])
					tokens = append(tokens, patternToken{kind: tokAnyExcept, specifiers: cs})
					i += j + 4
					continue
				}
			} else if i+3 <= len(chars) && chars[i+1] != '!' {
				if j := indexRune(chars[i+2:], ']'); j >= 0 {
					cs := parseCharSpecifiers(chars[i+1 : i+2+j])
					tokens = append(tokens, patternToken{kind: tokAnyWithin, specifiers: cs})
					i += j + 3
					continue
				}
			}
			return nil, &PatternError{Pos: i, Msg: errorInvalidRange}
		default:
			tokens = append(tokens, patternToken{kind: tokChar, ch: chars[i]})
			i++
		}
	}

	return &Pattern{
		original:     pattern,
		tokens:       tokens,
		isRecursive:  isRecursive,
		hasMetachars: hasMetachars,
	}, nil
}

// Escape surrounds metacharacters ('?', '*', '[', ']') with brackets.
// Note that '!' does not need escaping outside brackets.
func Escape(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, c := range s {
		switch c {
		case '?', '*', '[', ']':
			b.WriteByte('[')
			b.WriteRune(c)
			b.WriteByte(']')
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// AsStr returns the original glob pattern string.
func (p *Pattern) AsStr() string { return p.original }

// String implements fmt.Stringer.
func (p *Pattern) String() string { return p.original }

// Matches reports whether s matches p using NewMatchOptions().
func (p *Pattern) Matches(s string) bool {
	return p.MatchesWith(s, NewMatchOptions())
}

// MatchesPath reports whether path matches p using NewMatchOptions().
func (p *Pattern) MatchesPath(path string) bool {
	return p.Matches(path)
}

// MatchesWith reports whether s matches p under options.
func (p *Pattern) MatchesWith(s string, options MatchOptions) bool {
	return p.matchesWithPlatform(s, options, runtime.GOOS == "windows")
}

// MatchesPathWith reports whether path matches p under options.
func (p *Pattern) MatchesPathWith(path string, options MatchOptions) bool {
	return p.MatchesWith(path, options)
}

func (p *Pattern) matchesWithPlatform(s string, options MatchOptions, isWindows bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	file := []rune(s)
	m := matcher{
		p:         p,
		file:      file,
		options:   options,
		isWindows: isWindows,
	}
	if len(p.tokens)+1 <= (4*1024*1024)/2/(len(file)+1) {
		m.dense = make([]uint8, (len(p.tokens)+1)*(len(file)+1)*2)
	} else {
		m.sparse = make(map[memoKey]matchResult)
	}
	return m.matchesFrom(true, 0, 0) == matchOK
}

type memoKey struct {
	filePos          int
	tokenIdx         int
	followsSeparator bool
}

type matcher struct {
	p         *Pattern
	file      []rune
	options   MatchOptions
	isWindows bool
	dense     []uint8 // 0 = unseen, else uint8(matchResult)+1
	sparse    map[memoKey]matchResult
}

func (m *matcher) getMemo(followsSeparator bool, filePos, tokenIdx int) (matchResult, bool) {
	if m.dense != nil {
		f := 0
		if followsSeparator {
			f = 1
		}
		idx := ((tokenIdx*(len(m.file)+1))+filePos)*2 + f
		if v := m.dense[idx]; v != 0 {
			return matchResult(v - 1), true
		}
		return 0, false
	}
	v, ok := m.sparse[memoKey{filePos: filePos, tokenIdx: tokenIdx, followsSeparator: followsSeparator}]
	return v, ok
}

func (m *matcher) setMemo(followsSeparator bool, filePos, tokenIdx int, res matchResult) {
	if m.dense != nil {
		f := 0
		if followsSeparator {
			f = 1
		}
		idx := ((tokenIdx*(len(m.file)+1))+filePos)*2 + f
		m.dense[idx] = uint8(res) + 1
		return
	}
	m.sparse[memoKey{filePos: filePos, tokenIdx: tokenIdx, followsSeparator: followsSeparator}] = res
}

func (m *matcher) matchesFrom(followsSeparator bool, filePos, i int) matchResult {
	if cached, ok := m.getMemo(followsSeparator, filePos, i); ok {
		return cached
	}
	startFollow := followsSeparator
	startPos := filePos
	startI := i
	finish := func(r matchResult) matchResult {
		m.setMemo(startFollow, startPos, startI, r)
		return r
	}

	pos := filePos
	for ti := i; ti < len(m.p.tokens); ti++ {
		tok := m.p.tokens[ti]
		switch tok.kind {
		case tokAnySequence, tokAnyRecursiveSequence:
			// Empty match.
			switch r := m.matchesFrom(followsSeparator, pos, ti+1); r {
			case matchSubPatternDoesntMatch:
			default:
				return finish(r)
			}
			for pos < len(m.file) {
				c := m.file[pos]
				pos++
				if followsSeparator && m.options.RequireLiteralLeadingDot && c == '.' {
					return finish(matchSubPatternDoesntMatch)
				}
				followsSeparator = isSeparator(c, m.isWindows)
				if tok.kind == tokAnyRecursiveSequence && !followsSeparator {
					continue
				}
				if tok.kind == tokAnySequence && m.options.RequireLiteralSeparator && followsSeparator {
					return finish(matchSubPatternDoesntMatch)
				}
				switch r := m.matchesFrom(followsSeparator, pos, ti+1); r {
				case matchSubPatternDoesntMatch:
				default:
					return finish(r)
				}
			}
		default:
			if pos >= len(m.file) {
				return finish(matchEntirePatternDoesntMatch)
			}
			c := m.file[pos]
			pos++
			isSep := isSeparator(c, m.isWindows)
			matched := false
			switch tok.kind {
			case tokAnyChar, tokAnyWithin, tokAnyExcept:
				if (m.options.RequireLiteralSeparator && isSep) ||
					(followsSeparator && m.options.RequireLiteralLeadingDot && c == '.') {
					matched = false
				} else {
					switch tok.kind {
					case tokAnyChar:
						matched = true
					case tokAnyWithin:
						matched = inCharSpecifiers(tok.specifiers, c, m.options, m.isWindows)
					case tokAnyExcept:
						matched = !inCharSpecifiers(tok.specifiers, c, m.options, m.isWindows)
					}
				}
			case tokChar:
				matched = charsEq(c, tok.ch, m.options.CaseSensitive, m.isWindows)
			}
			if !matched {
				return finish(matchSubPatternDoesntMatch)
			}
			followsSeparator = isSep
		}
	}
	if pos == len(m.file) {
		return finish(matchOK)
	}
	return finish(matchSubPatternDoesntMatch)
}

func indexRune(s []rune, target rune) int {
	for i, r := range s {
		if r == target {
			return i
		}
	}
	return -1
}

func isSeparator(c rune, isWindows bool) bool {
	if isWindows {
		return c == '/' || c == '\\'
	}
	return c == '/'
}

func parseCharSpecifiers(s []rune) []charSpecifier {
	var cs []charSpecifier
	i := 0
	for i < len(s) {
		if i+3 <= len(s) && s[i+1] == '-' {
			cs = append(cs, charSpecifier{isRange: true, start: s[i], end: s[i+2]})
			i += 3
		} else {
			cs = append(cs, charSpecifier{isRange: false, start: s[i]})
			i++
		}
	}
	return cs
}

func isASCII(r rune) bool {
	return r >= 0 && r <= 0x7f
}

func toASCIILower(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + ('a' - 'A')
	}
	return r
}

func toASCIIUpper(r rune) rune {
	if r >= 'a' && r <= 'z' {
		return r - ('a' - 'A')
	}
	return r
}

func inCharSpecifiers(specifiers []charSpecifier, c rune, options MatchOptions, isWindows bool) bool {
	for _, spec := range specifiers {
		if !spec.isRange {
			if charsEq(c, spec.start, options.CaseSensitive, isWindows) {
				return true
			}
		} else {
			if !options.CaseSensitive && isASCII(c) && isASCII(spec.start) && isASCII(spec.end) {
				start := toASCIILower(spec.start)
				end := toASCIILower(spec.end)
				if start != toASCIIUpper(start) && end != toASCIIUpper(end) {
					lc := toASCIILower(c)
					if lc >= start && lc <= end {
						return true
					}
				}
			}
			if c >= spec.start && c <= spec.end {
				return true
			}
		}
	}
	return false
}

func charsEq(a, b rune, caseSensitive, isWindows bool) bool {
	if isWindows && isSeparator(a, true) && isSeparator(b, true) {
		return true
	}
	if !caseSensitive && isASCII(a) && isASCII(b) {
		return toASCIILower(a) == toASCIILower(b)
	}
	return a == b
}
