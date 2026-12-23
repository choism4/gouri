// Copyright (c) 2015 Andrew Gallant
// SPDX-License-Identifier: MIT
//
// Translated from globset 0.4.20, src/glob.rs.
//
// Matching uses a byte-level Thompson NFA matching globset's `(?-u)` regex
// semantics (one `?` or class matches one byte, ASCII-only case folding when
// enabled, empty alternations elided while retaining surrounding tokens, and
// shared continuation states across alternatives for O(states * len(path))
// worst-case time and O(states) memory).

package gitignore

import (
	"errors"
	"fmt"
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

type opKind uint8

const (
	opByte opKind = iota
	opAny
	opAnyNoSlash
	opClass
	opSplit
	opJump
	opMatch
)

type nfaInst struct {
	op   opKind
	b    byte
	ci   bool
	cls  *[256]bool
	out1 int
	out2 int
}

type compiledGlob struct {
	glob     string
	opts     globOptions
	matchAll bool
	prog     []nfaInst
	start    int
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
	tokens := p.branches[0]
	cg := &compiledGlob{
		glob: pattern,
		opts: opts,
	}
	// Special case matching globset::Tokens::to_regex_with: single `**` matches everything.
	if len(tokens) == 1 && tokens[0].kind == tokRecursivePrefix {
		cg.matchAll = true
		return cg, nil
	}
	c := &nfaCompiler{opts: opts}
	start, _, err := c.emitSeq(tokens)
	if err != nil {
		return nil, err
	}
	matchIdx := c.add(nfaInst{op: opMatch})
	c.patchAll(c.pending, matchIdx)
	cg.prog = c.prog
	cg.start = start
	return cg, nil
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

// patchRef points at either out1 (slot 1) or out2 (slot 2) of prog[idx].
type patchRef struct {
	idx  int
	slot uint8
}

type nfaCompiler struct {
	opts    globOptions
	prog    []nfaInst
	pending []patchRef
}

func (c *nfaCompiler) add(inst nfaInst) int {
	idx := len(c.prog)
	c.prog = append(c.prog, inst)
	return idx
}

func (c *nfaCompiler) patchAll(refs []patchRef, target int) {
	for _, r := range refs {
		if r.slot == 1 {
			c.prog[r.idx].out1 = target
		} else {
			c.prog[r.idx].out2 = target
		}
	}
}

func (c *nfaCompiler) emitSeq(tokens []token) (start int, nonEmpty bool, err error) {
	start = -1
	var pend []patchRef
	emitFrag := func(fragStart int, fragOut []patchRef) {
		if start < 0 {
			start = fragStart
		} else {
			c.patchAll(pend, fragStart)
		}
		pend = fragOut
		nonEmpty = true
	}

	for _, tok := range tokens {
		switch tok.kind {
		case tokLiteral:
			var buf [utf8.UTFMax]byte
			n := utf8.EncodeRune(buf[:], tok.lit)
			var litStart int
			var litPend []patchRef
			for i := 0; i < n; i++ {
				idx := c.add(nfaInst{op: opByte, b: buf[i], ci: c.opts.caseInsensitive})
				if i == 0 {
					litStart = idx
				} else {
					c.patchAll(litPend, idx)
				}
				litPend = []patchRef{{idx: idx, slot: 1}}
			}
			emitFrag(litStart, litPend)

		case tokAny:
			op := opAny
			if c.opts.literalSeparator {
				op = opAnyNoSlash
			}
			idx := c.add(nfaInst{op: op})
			emitFrag(idx, []patchRef{{idx: idx, slot: 1}})

		case tokZeroOrMore:
			// (?:[^/]*|.*)
			op := opAny
			if c.opts.literalSeparator {
				op = opAnyNoSlash
			}
			sp := c.add(nfaInst{op: opSplit})
			body := c.add(nfaInst{op: op, out1: sp})
			c.prog[sp].out1 = body
			emitFrag(sp, []patchRef{{idx: sp, slot: 2}})

		case tokRecursivePrefix:
			// (?:/?|.*/) -> matches "", "/", or <any bytes>/
			slash := c.add(nfaInst{op: opByte, b: '/'})
			anyOp := c.add(nfaInst{op: opAny})
			anySplit := c.add(nfaInst{op: opSplit, out1: anyOp, out2: slash})
			c.prog[anyOp].out1 = anySplit
			top := c.add(nfaInst{op: opSplit, out1: anySplit})
			// Match empty string via top.out2, or "/" via anySplit->slash, or .*/ via anySplit->anyOp->slash.
			emitFrag(top, []patchRef{{idx: top, slot: 2}, {idx: slash, slot: 1}})

		case tokRecursiveSuffix:
			// /.*
			slash := c.add(nfaInst{op: opByte, b: '/'})
			sp := c.add(nfaInst{op: opSplit})
			body := c.add(nfaInst{op: opAny, out1: sp})
			c.prog[slash].out1 = sp
			c.prog[sp].out1 = body
			emitFrag(slash, []patchRef{{idx: sp, slot: 2}})

		case tokRecursiveZeroOrMore:
			// (?:/|/.*/)
			slash1 := c.add(nfaInst{op: opByte, b: '/'})
			sp := c.add(nfaInst{op: opSplit})
			slash2 := c.add(nfaInst{op: opByte, b: '/'})
			anyLoop := c.add(nfaInst{op: opSplit})
			anyBody := c.add(nfaInst{op: opAny, out1: anyLoop})
			c.prog[slash1].out1 = sp
			c.prog[sp].out1 = anyLoop
			c.prog[anyLoop].out1 = anyBody
			c.prog[anyLoop].out2 = slash2
			emitFrag(slash1, []patchRef{{idx: sp, slot: 2}, {idx: slash2, slot: 1}})

		case tokClass:
			bm, err := compileByteClass(tok.negated, tok.ranges, c.opts.caseInsensitive)
			if err != nil {
				return 0, false, err
			}
			idx := c.add(nfaInst{op: opClass, cls: bm})
			emitFrag(idx, []patchRef{{idx: idx, slot: 1}})

		case tokAlternates:
			// Compile each alternative; match globset::tokens_to_regex:
			// empty alternatives are dropped unless opts.emptyAlternates is true.
			// If no alternative remains, emit nothing (preserving surrounding tokens).
			type altFrag struct {
				start int
				pend  []patchRef
				empty bool
			}
			var frags []altFrag
			for _, alt := range tok.alternates {
				savedLen := len(c.prog)
				savedPend := c.pending
				c.pending = nil
				aStart, aNonEmpty, err := c.emitSeq(alt)
				if err != nil {
					return 0, false, err
				}
				aPend := c.pending
				c.pending = savedPend
				if !aNonEmpty {
					// Discard nothing emitted.
					c.prog = c.prog[:savedLen]
					if c.opts.emptyAlternates {
						frags = append(frags, altFrag{empty: true})
					}
					continue
				}
				frags = append(frags, altFrag{start: aStart, pend: aPend})
			}
			if len(frags) == 0 {
				continue
			}
			if len(frags) == 1 {
				if frags[0].empty {
					continue
				}
				emitFrag(frags[0].start, frags[0].pend)
				continue
			}
			// Chain split nodes so all alternatives share the single continuation state.
			var allPend []patchRef
			entry := -1
			prevSplit := -1
			for i, f := range frags {
				if i < len(frags)-1 {
					sp := c.add(nfaInst{op: opSplit})
					if f.empty {
						allPend = append(allPend, patchRef{idx: sp, slot: 1})
					} else {
						c.prog[sp].out1 = f.start
						allPend = append(allPend, f.pend...)
					}
					if entry < 0 {
						entry = sp
					} else {
						c.prog[prevSplit].out2 = sp
					}
					prevSplit = sp
				} else {
					if f.empty {
						allPend = append(allPend, patchRef{idx: prevSplit, slot: 2})
					} else {
						c.prog[prevSplit].out2 = f.start
						allPend = append(allPend, f.pend...)
					}
				}
			}
			emitFrag(entry, allPend)
		}
	}

	if !nonEmpty {
		return -1, false, nil
	}
	c.pending = pend
	return start, true, nil
}

// compileByteClass mirrors globset's `(?-u)` regex class emission:
// non-ASCII chars are encoded to raw UTF-8 bytes inside `[...]`, and ASCII-only
// case folding applies when ci is true.
func compileByteClass(negated bool, ranges []charRange, ci bool) (*[256]bool, error) {
	var bm [256]bool
	mark := func(b byte) {
		bm[b] = true
		if ci {
			if b >= 'a' && b <= 'z' {
				bm[b-('a'-'A')] = true
			} else if b >= 'A' && b <= 'Z' {
				bm[b+('a'-'A')] = true
			}
		}
	}
	for _, r := range ranges {
		var b0, b1 [utf8.UTFMax]byte
		n0 := utf8.EncodeRune(b0[:], r.start)
		if r.start == r.end {
			for i := 0; i < n0; i++ {
				mark(b0[i])
			}
			continue
		}
		n1 := utf8.EncodeRune(b1[:], r.end)
		for i := 0; i < n0-1; i++ {
			mark(b0[i])
		}
		lo, hi := b0[n0-1], b1[0]
		if lo > hi {
			return nil, &InvalidRangeError{Start: r.start, End: r.end}
		}
		for b := int(lo); b <= int(hi); b++ {
			mark(byte(b))
		}
		for i := 1; i < n1; i++ {
			mark(b1[i])
		}
	}
	if negated {
		for i := 0; i < 256; i++ {
			bm[i] = !bm[i]
		}
	}
	return &bm, nil
}

func (g *compiledGlob) match(path string) bool {
	if g.matchAll {
		return true
	}
	if len(g.prog) == 0 {
		return len(path) == 0
	}
	if g.start < 0 {
		return len(path) == 0
	}
	n := len(g.prog)
	seen := make([]int, n)
	curr := make([]int, 0, n)
	next := make([]int, 0, n)
	stack := make([]int, 0, n)
	gen := 1
	addState := func(dst *[]int, s int) {
		stack = append(stack[:0], s)
		for len(stack) > 0 {
			st := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[st] == gen {
				continue
			}
			seen[st] = gen
			inst := g.prog[st]
			switch inst.op {
			case opSplit:
				stack = append(stack, inst.out2, inst.out1)
			case opJump:
				stack = append(stack, inst.out1)
			default:
				*dst = append(*dst, st)
			}
		}
	}

	addState(&curr, g.start)
	for i := 0; i < len(path); i++ {
		if len(curr) == 0 {
			return false
		}
		b := path[i]
		gen++
		next = next[:0]
		for _, st := range curr {
			inst := g.prog[st]
			switch inst.op {
			case opByte:
				if byteEqual(b, inst.b, inst.ci) {
					addState(&next, inst.out1)
				}
			case opAny:
				addState(&next, inst.out1)
			case opAnyNoSlash:
				if b != '/' {
					addState(&next, inst.out1)
				}
			case opClass:
				if inst.cls[b] {
					addState(&next, inst.out1)
				}
			}
		}
		curr, next = next, curr
	}
	for _, st := range curr {
		if g.prog[st].op == opMatch {
			return true
		}
	}
	return false
}

func byteEqual(a, b byte, ci bool) bool {
	if a == b {
		return true
	}
	if !ci {
		return false
	}
	return asciiToLower(a) == asciiToLower(b)
}

func asciiToLower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}
