// Copyright (c) 2015 Andrew Gallant
// SPDX-License-Identifier: MIT
//
// Translated from globset 0.4.20, src/glob.rs and src/lib.rs.
//
// Matching uses a byte-level Thompson NFA matching globset's `(?-u)` regex
// semantics (one `?` or class matches one byte, ASCII-only case folding when
// enabled, empty alternations elided while retaining surrounding tokens, and
// shared continuation states across alternatives for O(states * len(path))
// worst-case time and O(states) memory).
//
// Compilation uses an arena-backed singly-linked patch list so nested
// alternatives compile in O(tokens) time and memory without recopying child
// patch lists. Regex-build limits (syntax nesting depth <= 100 and combined
// pre-compile cost <= 10 MiB) fail at the set boundary in Builder.Build(),
// returning an empty matcher (fail-closed) matching ignore 0.4.33 and globset 0.4.20.

package gitignore

import (
	"errors"
	"fmt"
	"unicode/utf8"
)

const (
	// maxRegexNestDepth is a conservative cap on the AST depth of the regex
	// that globset::Tokens::to_regex_with would emit (counting groups,
	// alternation, concatenation, repetition, classes, and outer wrappers).
	// Refusing above 100 stays well below regex-syntax's nest_limit of 250.
	maxRegexNestDepth = 100

	// maxCombinedNFABytes mirrors globset 0.4.20's nfa_size_limit of 10 MiB
	// across the combined regex set (src/lib.rs:289-297), charged using a
	// conservative pre-compile cost model measured at >= 2x Rust's implied
	// bytes per rule/operator (single-line and multi-line).
	maxCombinedNFABytes = 10 * (1 << 20)

	// Conservative pre-compile cost weights (bytes) derived from binary
	// searching ignore 0.4.33 / globset 0.4.20:
	//   - rule fixed:       1024  (measured empty-alt multi-line: 484 B/rule, 2x = 968)
	//   - literal byte:       32  (measured single-line: < 11 B/byte)
	//   - '?' (any):         320  (measured multi-line a?b minus rule: ~144 B, 2x = 288)
	//   - '*' (zeroOrMore):  320  (measured single-line *: 120 B, multi-line a*b minus rule: ~184 B)
	//   - '**' (any form):   640  (measured single-line a/**/: 312 B, 2x = 624)
	//   - class base:        128  (plus 64 per single byte or byte range)
	//   - class entry:        64  (16-range class: 128+16*64=1152 vs 2*312=624)
	//   - alt non-empty:     256  (measured {ab,cd}: 252 B, 2*256+4*32=640 vs 2*252=504)
	//   - alt empty:          64
	costPerRule        = 1024
	costPerLiteralByte = 32
	costPerAny         = 320
	costPerStar        = 320
	costPerDoubleStar  = 640
	costClassBase      = 128
	costClassEntry     = 64
	costAltBranch      = 256
	costAltEmpty       = 64
)

// Glob syntax errors matching globset::ErrorKind.
var (
	ErrUnclosedClass      = errors.New("unclosed character class; missing ']'")
	ErrUnclosedAlternates = errors.New("unclosed alternate group; missing '}'")
	ErrUnopenedAlternates = errors.New("unopened alternate group; missing '{'")
	ErrDanglingEscape     = errors.New("dangling '\\'")
	ErrRegexNestLimit     = errors.New("regex parse error: pattern nesting limit exceeded")
	ErrNFASizeLimit       = errors.New("regex build error: compiled NFA exceeds 10 MiB limit")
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
	glob                  string
	opts                  globOptions
	matchAll              bool
	usesCandidateFileName bool
	prog                  []nfaInst
	start                 int
	nfaBytes              int64
}

// estimateRuleCost computes the conservative pre-compile byte cost of a
// parsed glob token sequence (plus costPerRule overhead) before any NFA
// instructions are allocated.
func estimateRuleCost(tokens []token, emptyAlternates bool) int64 {
	return costPerRule + estimateTokensCost(tokens, emptyAlternates)
}

func estimateTokensCost(tokens []token, emptyAlternates bool) int64 {
	var total int64
	for _, tok := range tokens {
		switch tok.kind {
		case tokLiteral:
			rl := utf8.RuneLen(tok.lit)
			if rl < 1 {
				rl = 1
			}
			total += int64(rl) * costPerLiteralByte
		case tokAny:
			total += costPerAny
		case tokZeroOrMore:
			total += costPerStar
		case tokRecursivePrefix, tokRecursiveSuffix, tokRecursiveZeroOrMore:
			total += costPerDoubleStar
		case tokClass:
			total += costClassBase + int64(len(tok.ranges))*costClassEntry
		case tokAlternates:
			for _, alt := range tok.alternates {
				if altEmitsGroup(alt, emptyAlternates) {
					total += costAltBranch + estimateTokensCost(alt, emptyAlternates)
				} else {
					total += costAltEmpty
				}
			}
		}
	}
	return total
}

// regexSyntaxDepth computes a conservative upper bound on the AST nesting depth
// of the regex emitted by globset::Tokens::to_regex_with (including outer
// wrapper, groups, alternation, concatenation, repetition, and classes).
func regexSyntaxDepth(tokens []token, emptyAlternates bool) int {
	// Outer `^...$` wrapper adds 1 level around the sequence.
	return 1 + seqSyntaxDepth(tokens, emptyAlternates)
}

func seqSyntaxDepth(tokens []token, emptyAlternates bool) int {
	emitted := 0
	maxChild := 0
	for _, tok := range tokens {
		d, ok := tokSyntaxDepth(tok, emptyAlternates)
		if !ok {
			continue
		}
		emitted++
		if d > maxChild {
			maxChild = d
		}
	}
	if emitted >= 2 {
		return 1 + maxChild
	}
	return maxChild
}

func tokSyntaxDepth(tok token, emptyAlternates bool) (int, bool) {
	switch tok.kind {
	case tokLiteral:
		return 0, true
	case tokAny:
		return 1, true
	case tokZeroOrMore:
		return 2, true
	case tokRecursivePrefix, tokRecursiveZeroOrMore:
		// (?:/?|.*/) or (?:/|/.*/): group + alternation + concat + repetition
		return 4, true
	case tokRecursiveSuffix:
		// /.*: concat + repetition
		return 2, true
	case tokClass:
		return 1, true
	case tokAlternates:
		emittedBranches := 0
		maxBranch := 0
		for _, alt := range tok.alternates {
			if !altEmitsGroup(alt, emptyAlternates) && !emptyAlternates {
				continue
			}
			emittedBranches++
			bd := seqSyntaxDepth(alt, emptyAlternates)
			if bd > maxBranch {
				maxBranch = bd
			}
		}
		if emittedBranches == 0 {
			return 0, false
		}
		d := maxBranch + 1 // non-capturing group (?:...)
		if emittedBranches >= 2 {
			d++ // alternation |
		}
		return d, true
	default:
		return 0, false
	}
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
	return parseGlobWithBudget(pattern, opts, maxCombinedNFABytes)
}

func parseGlobWithBudget(pattern string, opts globOptions, remaining int64) (*compiledGlob, error) {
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
		glob:                  pattern,
		opts:                  opts,
		usesCandidateFileName: globUsesCandidateFileName(tokens, opts),
	}
	// Check generated regex AST nesting depth BEFORE expanding or compiling.
	if regexSyntaxDepth(tokens, opts.emptyAlternates) > maxRegexNestDepth {
		return nil, ErrRegexNestLimit
	}
	// Charge conservative pre-compile cost BEFORE allocating any NFA instructions.
	cost := estimateRuleCost(tokens, opts.emptyAlternates)
	if cost > remaining {
		return nil, ErrNFASizeLimit
	}
	// Special case matching globset::Tokens::to_regex_with: single `**` matches everything.
	if len(tokens) == 1 && tokens[0].kind == tokRecursivePrefix {
		cg.matchAll = true
		cg.nfaBytes = cost
		return cg, nil
	}
	c := &nfaCompiler{opts: opts}
	start, _, pend, err := c.emitSeq(tokens)
	if err != nil {
		return nil, err
	}
	matchIdx := c.add(nfaInst{op: opMatch})
	c.patchList(pend, matchIdx)
	cg.prog = c.prog
	cg.start = start
	cg.nfaBytes = cost
	return cg, nil
}

// isBuildError reports errors that globset/ignore raise during regex-set
// compilation (Builder.Build) rather than per-line glob token parsing.
func isBuildError(err error) bool {
	return errors.Is(err, ErrRegexNestLimit) || errors.Is(err, ErrNFASizeLimit)
}

// globsetFileNameEmpty mirrors globset::pathutil::file_name returning None
// (empty candidate basename and extension) for "" and any path whose final
// component is "..".
func globsetFileNameEmpty(path string) bool {
	if len(path) == 0 {
		return true
	}
	last := path
	if i := len(path) - 1; i >= 0 {
		for i >= 0 && path[i] != '/' {
			i--
		}
		last = path[i+1:]
	}
	return last == ".."
}

// globUsesCandidateFileName mirrors globset::MatchStrategy::new
// (src/glob.rs:51-67): BasenameLiteral, Extension, and RequiredExtension match
// against Candidate::basename/ext (derived from pathutil::file_name), whereas
// Literal, Prefix, Suffix, and Regex match against Candidate::path.
func globUsesCandidateFileName(tokens []token, opts globOptions) bool {
	if opts.caseInsensitive {
		return false
	}
	if isBasenameLiteral(tokens) {
		return true
	}
	if isLiteral(tokens) {
		return false
	}
	if isExt(tokens, opts) {
		return true
	}
	if isPrefix(tokens, opts) || isSuffix(tokens, opts) {
		return false
	}
	return hasRequiredExt(tokens)
}

func isBasenameLiteral(tokens []token) bool {
	if len(tokens) < 2 || tokens[0].kind != tokRecursivePrefix {
		return false
	}
	for _, t := range tokens[1:] {
		if t.kind != tokLiteral || t.lit == '/' {
			return false
		}
	}
	return true
}

func isLiteral(tokens []token) bool {
	if len(tokens) == 0 {
		return false
	}
	for _, t := range tokens {
		if t.kind != tokLiteral {
			return false
		}
	}
	return true
}

func isExt(tokens []token, opts globOptions) bool {
	if len(tokens) == 0 {
		return false
	}
	start := 0
	if tokens[0].kind == tokRecursivePrefix {
		start = 1
	}
	if start >= len(tokens) || tokens[start].kind != tokZeroOrMore {
		return false
	}
	if start == 0 && opts.literalSeparator {
		return false
	}
	if start+1 >= len(tokens) || tokens[start+1].kind != tokLiteral || tokens[start+1].lit != '.' {
		return false
	}
	for _, t := range tokens[start+2:] {
		if t.kind != tokLiteral || t.lit == '.' || t.lit == '/' {
			return false
		}
	}
	return true
}

func isPrefix(tokens []token, opts globOptions) bool {
	if len(tokens) == 0 {
		return false
	}
	end := len(tokens)
	needSep := false
	switch tokens[len(tokens)-1].kind {
	case tokZeroOrMore:
		if opts.literalSeparator {
			return false
		}
		end--
	case tokRecursiveSuffix:
		end--
		needSep = true
	}
	for _, t := range tokens[:end] {
		if t.kind != tokLiteral {
			return false
		}
	}
	return end > 0 || needSep
}

func isSuffix(tokens []token, opts globOptions) bool {
	if len(tokens) == 0 {
		return false
	}
	start := 0
	hasLit := false
	if tokens[0].kind == tokRecursivePrefix {
		start = 1
		if len(tokens) > 1 && tokens[1].kind == tokLiteral {
			hasLit = true
		}
	}
	if start >= len(tokens) {
		return false
	}
	if tokens[start].kind == tokZeroOrMore {
		if opts.literalSeparator {
			return false
		}
		start++
	}
	for _, t := range tokens[start:] {
		if t.kind != tokLiteral {
			return false
		}
		hasLit = true
	}
	if !hasLit {
		return false
	}
	if len(tokens)-start == 1 && tokens[start].lit == '/' && !(tokens[0].kind == tokRecursivePrefix && len(tokens) > 1 && tokens[1].kind == tokLiteral) {
		return false
	}
	return true
}

func hasRequiredExt(tokens []token) bool {
	for i := len(tokens) - 1; i >= 0; i-- {
		t := tokens[i]
		if t.kind != tokLiteral || t.lit == '/' {
			return false
		}
		if t.lit == '.' {
			return true
		}
	}
	return false
}

func altEmitsGroup(tokens []token, emptyAlternates bool) bool {
	if len(tokens) == 0 {
		return emptyAlternates
	}
	for _, tok := range tokens {
		if tok.kind != tokAlternates {
			return true
		}
		for _, alt := range tok.alternates {
			if altEmitsGroup(alt, emptyAlternates) {
				return true
			}
		}
	}
	return false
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

// patchNode and patchList form an arena-backed singly-linked list so
// concatenating pending patch lists across nested alternatives is O(1).
type patchNode struct {
	idx  int
	slot uint8 // 1 = out1, 2 = out2
	next int   // -1 = end
}

type patchList struct {
	head int
	tail int
}

var emptyPatchList = patchList{head: -1, tail: -1}

type nfaCompiler struct {
	opts    globOptions
	prog    []nfaInst
	patches []patchNode
}

func (c *nfaCompiler) add(inst nfaInst) int {
	idx := len(c.prog)
	c.prog = append(c.prog, inst)
	return idx
}

func (c *nfaCompiler) newPatch(idx int, slot uint8) patchList {
	id := len(c.patches)
	c.patches = append(c.patches, patchNode{idx: idx, slot: slot, next: -1})
	return patchList{head: id, tail: id}
}

func (c *nfaCompiler) appendList(a, b patchList) patchList {
	if a.head < 0 {
		return b
	}
	if b.head < 0 {
		return a
	}
	c.patches[a.tail].next = b.head
	return patchList{head: a.head, tail: b.tail}
}

func (c *nfaCompiler) patchList(pl patchList, target int) {
	for id := pl.head; id >= 0; id = c.patches[id].next {
		node := c.patches[id]
		if node.slot == 1 {
			c.prog[node.idx].out1 = target
		} else {
			c.prog[node.idx].out2 = target
		}
	}
}

func (c *nfaCompiler) emitSeq(tokens []token) (start int, nonEmpty bool, pend patchList, err error) {
	start = -1
	pend = emptyPatchList
	emitFrag := func(fragStart int, fragOut patchList) {
		if start < 0 {
			start = fragStart
		} else {
			c.patchList(pend, fragStart)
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
			litPend := emptyPatchList
			for i := 0; i < n; i++ {
				idx := c.add(nfaInst{op: opByte, b: buf[i], ci: c.opts.caseInsensitive})
				if i == 0 {
					litStart = idx
				} else {
					c.patchList(litPend, idx)
				}
				litPend = c.newPatch(idx, 1)
			}
			emitFrag(litStart, litPend)

		case tokAny:
			op := opAny
			if c.opts.literalSeparator {
				op = opAnyNoSlash
			}
			idx := c.add(nfaInst{op: op})
			emitFrag(idx, c.newPatch(idx, 1))

		case tokZeroOrMore:
			op := opAny
			if c.opts.literalSeparator {
				op = opAnyNoSlash
			}
			sp := c.add(nfaInst{op: opSplit})
			body := c.add(nfaInst{op: op, out1: sp})
			c.prog[sp].out1 = body
			emitFrag(sp, c.newPatch(sp, 2))

		case tokRecursivePrefix:
			// (?:/?|.*/) -> matches "", "/", or <any bytes>/
			slash := c.add(nfaInst{op: opByte, b: '/'})
			anyOp := c.add(nfaInst{op: opAny})
			anySplit := c.add(nfaInst{op: opSplit, out1: anyOp, out2: slash})
			c.prog[anyOp].out1 = anySplit
			top := c.add(nfaInst{op: opSplit, out1: anySplit})
			emitFrag(top, c.appendList(c.newPatch(top, 2), c.newPatch(slash, 1)))

		case tokRecursiveSuffix:
			// /.*
			slash := c.add(nfaInst{op: opByte, b: '/'})
			sp := c.add(nfaInst{op: opSplit})
			body := c.add(nfaInst{op: opAny, out1: sp})
			c.prog[slash].out1 = sp
			c.prog[sp].out1 = body
			emitFrag(slash, c.newPatch(sp, 2))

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
			emitFrag(slash1, c.appendList(c.newPatch(sp, 2), c.newPatch(slash2, 1)))

		case tokClass:
			bm, err := compileByteClass(tok.negated, tok.ranges, c.opts.caseInsensitive)
			if err != nil {
				return 0, false, emptyPatchList, err
			}
			idx := c.add(nfaInst{op: opClass, cls: bm})
			emitFrag(idx, c.newPatch(idx, 1))

		case tokAlternates:
			// Match globset::tokens_to_regex: empty alternatives are dropped
			// unless opts.emptyAlternates is true. All alternatives link their
			// pending patch lists in O(1) to the single shared continuation.
			type altFrag struct {
				start int
				pend  patchList
				empty bool
			}
			var frags []altFrag
			for _, alt := range tok.alternates {
				savedLen := len(c.prog)
				aStart, aNonEmpty, aPend, err := c.emitSeq(alt)
				if err != nil {
					return 0, false, emptyPatchList, err
				}
				if !aNonEmpty {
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
			allPend := emptyPatchList
			entry := -1
			prevSplit := -1
			for i, f := range frags {
				if i < len(frags)-1 {
					sp := c.add(nfaInst{op: opSplit})
					if f.empty {
						allPend = c.appendList(allPend, c.newPatch(sp, 1))
					} else {
						c.prog[sp].out1 = f.start
						allPend = c.appendList(allPend, f.pend)
					}
					if entry < 0 {
						entry = sp
					} else {
						c.prog[prevSplit].out2 = sp
					}
					prevSplit = sp
				} else {
					if f.empty {
						allPend = c.appendList(allPend, c.newPatch(prevSplit, 2))
					} else {
						c.prog[prevSplit].out2 = f.start
						allPend = c.appendList(allPend, f.pend)
					}
				}
			}
			emitFrag(entry, allPend)
		}
	}

	if !nonEmpty {
		return -1, false, emptyPatchList, nil
	}
	return start, true, pend, nil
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
	if g.usesCandidateFileName && globsetFileNameEmpty(path) {
		return false
	}
	if g.matchAll {
		return true
	}
	if len(g.prog) == 0 || g.start < 0 {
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
