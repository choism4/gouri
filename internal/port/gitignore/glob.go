// Copyright (c) 2015 Andrew Gallant
// SPDX-License-Identifier: MIT
//
// Translated from globset 0.4.20, src/glob.rs.

package gitignore

import (
	"errors"
	"fmt"
	"unicode"
	"unicode/utf8"
)

// Glob syntax errors matching globset::ErrorKind.
var (
	ErrUnclosedClass      = errors.New("unclosed character class; missing ']'")
	ErrUnclosedAlternates = errors.New("unclosed alternate group; missing '}'")
	ErrUnopenedAlternates = errors.New("unopened alternate group; missing '{'")
	ErrDanglingEscape     = errors.New("dangling '\\'")
)

// InvalidRangeError reports an invalid character class range like [z-a].
type InvalidRangeError struct {
	Start rune
	End   rune
}

func (e *InvalidRangeError) Error() string {
	return fmt.Sprintf("invalid range '%c-%c'", e.Start, e.End)
}

type globOptions struct {
	caseInsensitive    bool
	literalSeparator   bool
	backslashEscape    bool
	emptyAlternates    bool
	allowUnclosedClass bool
}

type tokenKind uint8

const (
	tokLiteral tokenKind = iota
	tokAny
	tokZeroOrMore
	tokRecursivePrefix
	tokRecursiveSuffix
	tokRecursiveZeroOrMore
	tokClass
	tokAlternates
)

type charRange struct {
	start rune
	end   rune
}

type token struct {
	kind       tokenKind
	lit        rune
	negated    bool
	ranges     []charRange
	alternates [][]token
}

type compiledGlob struct {
	glob   string
	tokens []token
	opts   globOptions
}

type globParser struct {
	glob               string
	runes              []rune
	pos                int
	prev               rune
	hasPrev            bool
	cur                rune
	hasCur             bool
	alternatesStack    []int
	branches           [][]token
	foundUnclosedClass bool
	opts               globOptions
}

func parseGlob(pattern string, opts globOptions) (*compiledGlob, error) {
	p := &globParser{
		glob:     pattern,
		runes:    []rune(pattern),
		branches: [][]token{{}},
		opts:     opts,
	}
	if err := p.parse(); err != nil {
		return nil, err
	}
	if len(p.branches) > 1 {
		return nil, ErrUnclosedAlternates
	}
	return &compiledGlob{
		glob:   pattern,
		tokens: p.branches[0],
		opts:   opts,
	}, nil
}

func (p *globParser) bump() (rune, bool) {
	p.prev, p.hasPrev = p.cur, p.hasCur
	if p.pos >= len(p.runes) {
		p.cur, p.hasCur = 0, false
		return 0, false
	}
	p.cur, p.hasCur = p.runes[p.pos], true
	p.pos++
	return p.cur, true
}

func (p *globParser) peek() (rune, bool) {
	if p.pos >= len(p.runes) {
		return 0, false
	}
	return p.runes[p.pos], true
}

func (p *globParser) parse() error {
	for {
		c, ok := p.bump()
		if !ok {
			return nil
		}
		switch c {
		case '?':
			if err := p.pushToken(token{kind: tokAny}); err != nil {
				return err
			}
		case '*':
			if err := p.parseStar(); err != nil {
				return err
			}
		case '[':
			if !p.foundUnclosedClass {
				if err := p.parseClass(); err != nil {
					return err
				}
			} else {
				if err := p.pushToken(token{kind: tokLiteral, lit: '['}); err != nil {
					return err
				}
			}
		case '{':
			p.alternatesStack = append(p.alternatesStack, len(p.branches))
			p.branches = append(p.branches, nil)
		case '}':
			if len(p.alternatesStack) == 0 {
				return ErrUnopenedAlternates
			}
			start := p.alternatesStack[len(p.alternatesStack)-1]
			p.alternatesStack = p.alternatesStack[:len(p.alternatesStack)-1]
			alts := make([][]token, len(p.branches)-start)
			copy(alts, p.branches[start:])
			p.branches = p.branches[:start]
			if err := p.pushToken(token{kind: tokAlternates, alternates: alts}); err != nil {
				return err
			}
		case ',':
			if len(p.alternatesStack) == 0 {
				if err := p.pushToken(token{kind: tokLiteral, lit: ','}); err != nil {
					return err
				}
			} else {
				p.branches = append(p.branches, nil)
			}
		case '\\':
			if err := p.parseBackslash(); err != nil {
				return err
			}
		default:
			if err := p.pushToken(token{kind: tokLiteral, lit: c}); err != nil {
				return err
			}
		}
	}
}

func (p *globParser) pushToken(tok token) error {
	if len(p.branches) == 0 {
		return ErrUnopenedAlternates
	}
	last := len(p.branches) - 1
	p.branches[last] = append(p.branches[last], tok)
	return nil
}

func (p *globParser) popToken() (token, error) {
	if len(p.branches) == 0 {
		return token{}, ErrUnopenedAlternates
	}
	last := len(p.branches) - 1
	br := p.branches[last]
	tok := br[len(br)-1]
	p.branches[last] = br[:len(br)-1]
	return tok, nil
}

func (p *globParser) haveTokens() bool {
	if len(p.branches) == 0 {
		return false
	}
	return len(p.branches[len(p.branches)-1]) > 0
}

func (p *globParser) parseBackslash() error {
	if p.opts.backslashEscape {
		c, ok := p.bump()
		if !ok {
			return ErrDanglingEscape
		}
		return p.pushToken(token{kind: tokLiteral, lit: c})
	}
	return p.pushToken(token{kind: tokLiteral, lit: '\\'})
}

func isPatternSep(r rune) bool { return r == '/' }

func (p *globParser) parseStar() error {
	prev, hasPrev := p.prev, p.hasPrev
	next, hasNext := p.peek()
	if !hasNext || next != '*' {
		return p.pushToken(token{kind: tokZeroOrMore})
	}
	p.bump() // consume second '*'
	if !p.haveTokens() {
		after, hasAfter := p.peek()
		if hasAfter && !isPatternSep(after) {
			_ = p.pushToken(token{kind: tokZeroOrMore})
			return p.pushToken(token{kind: tokZeroOrMore})
		}
		_ = p.pushToken(token{kind: tokRecursivePrefix})
		if hasAfter {
			p.bump() // consume '/'
		}
		return nil
	}

	if !hasPrev || !isPatternSep(prev) {
		if len(p.branches) <= 1 || (!hasPrev || (prev != ',' && prev != '{')) {
			_ = p.pushToken(token{kind: tokZeroOrMore})
			return p.pushToken(token{kind: tokZeroOrMore})
		}
	}

	isSuffix := false
	after, hasAfter := p.peek()
	switch {
	case !hasAfter:
		isSuffix = true
	case (after == ',' || after == '}') && len(p.branches) >= 2:
		isSuffix = true
	case isPatternSep(after):
		p.bump() // consume '/'
		isSuffix = false
	default:
		_ = p.pushToken(token{kind: tokZeroOrMore})
		return p.pushToken(token{kind: tokZeroOrMore})
	}

	lastTok, err := p.popToken()
	if err != nil {
		return err
	}
	switch lastTok.kind {
	case tokRecursivePrefix:
		return p.pushToken(token{kind: tokRecursivePrefix})
	case tokRecursiveSuffix:
		return p.pushToken(token{kind: tokRecursiveSuffix})
	default:
		if isSuffix {
			return p.pushToken(token{kind: tokRecursiveSuffix})
		}
		return p.pushToken(token{kind: tokRecursiveZeroOrMore})
	}
}

func (p *globParser) parseClass() error {
	savedPos := p.pos
	savedPrev, savedHasPrev := p.prev, p.hasPrev
	savedCur, savedHasCur := p.cur, p.hasCur

	var ranges []charRange
	negated := false
	if next, ok := p.peek(); ok && (next == '!' || next == '^') {
		p.bump()
		negated = true
	}

	first := true
	inRange := false
	for {
		c, ok := p.bump()
		if !ok {
			if p.opts.allowUnclosedClass {
				p.pos = savedPos
				p.prev, p.hasPrev = savedPrev, savedHasPrev
				p.cur, p.hasCur = savedCur, savedHasCur
				p.foundUnclosedClass = true
				return p.pushToken(token{kind: tokLiteral, lit: '['})
			}
			return ErrUnclosedClass
		}
		switch c {
		case ']':
			if first {
				ranges = append(ranges, charRange{start: ']', end: ']'})
			} else {
				if inRange {
					ranges = append(ranges, charRange{start: '-', end: '-'})
				}
				return p.pushToken(token{kind: tokClass, negated: negated, ranges: ranges})
			}
		case '-':
			if first {
				ranges = append(ranges, charRange{start: '-', end: '-'})
			} else if inRange {
				r := &ranges[len(ranges)-1]
				r.end = '-'
				if r.end < r.start {
					return &InvalidRangeError{Start: r.start, End: r.end}
				}
				inRange = false
			} else {
				inRange = true
			}
		default:
			if inRange {
				r := &ranges[len(ranges)-1]
				r.end = c
				if r.end < r.start {
					return &InvalidRangeError{Start: r.start, End: r.end}
				}
			} else {
				ranges = append(ranges, charRange{start: c, end: c})
			}
			inRange = false
		}
		first = false
	}
}

func (g *compiledGlob) match(path string) bool {
	// Special case matching globset: single RecursivePrefix (`**`) matches everything.
	if len(g.tokens) == 1 && g.tokens[0].kind == tokRecursivePrefix {
		return true
	}
	return matchSeqMemo(g.tokens, path, g.opts)
}

type memoKey struct {
	tok int
	pos int
}

// matchSeqMemo executes tokens against path from position 0 to len(path) with
// memoization over (tokenIndex, byteOffset) for O(T * N) worst-case runtime.
func matchSeqMemo(tokens []token, path string, opts globOptions) bool {
	memo := make(map[memoKey]bool)
	var rec func(ti, pi int) bool
	rec = func(ti, pi int) bool {
		if ti == len(tokens) {
			return pi == len(path)
		}
		k := memoKey{ti, pi}
		if res, ok := memo[k]; ok {
			return res
		}
		tok := tokens[ti]
		res := false
		switch tok.kind {
		case tokLiteral:
			if pi < len(path) {
				r, sz := utf8.DecodeRuneInString(path[pi:])
				if runeEqual(r, tok.lit, opts.caseInsensitive) {
					res = rec(ti+1, pi+sz)
				}
			}
		case tokAny:
			if pi < len(path) {
				r, sz := utf8.DecodeRuneInString(path[pi:])
				if !opts.literalSeparator || r != '/' {
					res = rec(ti+1, pi+sz)
				}
			}
		case tokZeroOrMore:
			// Match 0..N runes (stopping at '/' if literalSeparator).
			for p := pi; ; {
				if rec(ti+1, p) {
					res = true
					break
				}
				if p >= len(path) {
					break
				}
				r, sz := utf8.DecodeRuneInString(path[p:])
				if opts.literalSeparator && r == '/' {
					break
				}
				p += sz
			}
		case tokRecursivePrefix:
			// (?:/?|.*/) -> matches "", "/", or anything ending in "/"
			if rec(ti+1, pi) {
				res = true
			} else {
				for p := pi; p < len(path); p++ {
					if path[p] == '/' && rec(ti+1, p+1) {
						res = true
						break
					}
				}
			}
		case tokRecursiveSuffix:
			// /.*
			if pi < len(path) && path[pi] == '/' {
				res = true
				if ti+1 < len(tokens) {
					res = false
					for p := pi + 1; ; p++ {
						if rec(ti+1, p) {
							res = true
							break
						}
						if p >= len(path) {
							break
						}
					}
				}
			}
		case tokRecursiveZeroOrMore:
			// (?:/|/.*/)
			if pi < len(path) && path[pi] == '/' {
				for p := pi + 1; ; p++ {
					if (p == pi+1 || path[p-1] == '/') && rec(ti+1, p) {
						res = true
						break
					}
					if p >= len(path) {
						break
					}
				}
			}
		case tokClass:
			if pi < len(path) {
				r, sz := utf8.DecodeRuneInString(path[pi:])
				if matchClass(r, tok.negated, tok.ranges, opts.caseInsensitive) {
					res = rec(ti+1, pi+sz)
				}
			}
		case tokAlternates:
			for _, alt := range tok.alternates {
				if len(alt) == 0 && !opts.emptyAlternates {
					continue
				}
				// Concatenate alt + remaining tokens so backtracking across the
				// alternation boundary works identically to regex `(?:alt1|alt2)rest`.
				combined := make([]token, 0, len(alt)+len(tokens)-ti-1)
				combined = append(combined, alt...)
				combined = append(combined, tokens[ti+1:]...)
				if matchSeqMemo(combined, path[pi:], opts) {
					res = true
					break
				}
			}
		}
		memo[k] = res
		return res
	}
	return rec(0, 0)
}

func runeEqual(a, b rune, caseInsensitive bool) bool {
	if a == b {
		return true
	}
	if !caseInsensitive {
		return false
	}
	return unicode.ToLower(a) == unicode.ToLower(b)
}

func matchClass(r rune, negated bool, ranges []charRange, caseInsensitive bool) bool {
	hit := false
	for _, cr := range ranges {
		if caseInsensitive {
			// Match globset (?i)(?-u) / Unicode simple case folding on ranges.
			if r >= cr.start && r <= cr.end {
				hit = true
				break
			}
			lr := unicode.ToLower(r)
			ls := unicode.ToLower(cr.start)
			le := unicode.ToLower(cr.end)
			if lr >= ls && lr <= le {
				hit = true
				break
			}
		} else {
			if r >= cr.start && r <= cr.end {
				hit = true
				break
			}
		}
	}
	if negated {
		return !hit
	}
	return hit
}
