// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/grammar.pest and src/template.rs.
//
// Grammar rules are translated one-to-one with matching names and alternative
// order. Rules accepted by the grammar that this port does not implement are
// returned as TemplateError (never silently dropped or rendered as empty text):
//   - subexpression (`(...)`)
//   - decorator_expression (`{{* ...}}`)
//   - decorator_block (`{{#* ...}}...{{/ ...}}`)
//   - partial_expression (`{{> ...}}`)
//   - partial_block (`{{#> ...}}...{{/ ...}}`)
//   - raw_block (`{{{{ ... }}}}...{{{{/ ...}}}}`)
//
// Builtin helpers `with`, `lookup`, `log`, and `raw` are also rejected with
// RenderError via registry stubs.
//
// Note: upstream template.rs panics with unreachable!() on `{{~else <expr>}}`
// (leading_tilde_to_omit_whitespace before invert_tag_item in invert_chain_tag);
// this port handles that cleanly instead of panicking.

package handlebars

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TemplateMapping records a 1-based line and column in the template source.
type TemplateMapping struct {
	Line int
	Col  int
}

// Template is a compiled Handlebars template.
type Template struct {
	Name     string
	Elements []TemplateElement
	Mapping  []TemplateMapping
}

func (t *Template) pushElement(el TemplateElement, lineNo, colNo int) {
	t.Elements = append(t.Elements, el)
	t.Mapping = append(t.Mapping, TemplateMapping{Line: lineNo, Col: colNo})
}

// ElemKind tags a TemplateElement.
type ElemKind int

const (
	ElemRawString ElemKind = iota
	ElemExpression
	ElemHTMLExpression
	ElemHelperBlock
	ElemComment
)

// TemplateElement is a single AST element in a Template.
type TemplateElement struct {
	Kind   ElemKind
	Raw    string
	Helper *HelperTemplate
}

// ParamKind tags a Parameter.
type ParamKind int

const (
	ParamName ParamKind = iota
	ParamPath
	ParamLiteral
)

// Parameter mirrors handlebars::template::Parameter.
type Parameter struct {
	Kind    ParamKind
	Name    string
	Path    Path
	Literal Value
}

func (p Parameter) asName() (string, bool) {
	switch p.Kind {
	case ParamName:
		return p.Name, true
	case ParamPath:
		return p.Path.Raw, true
	default:
		return "", false
	}
}

func (p Parameter) debugName() string {
	if name, ok := p.asName(); ok {
		return name
	}
	return fmt.Sprintf("%+v", p)
}

// BlockParam mirrors handlebars::template::BlockParam.
type BlockParam struct {
	IsPair bool
	First  string
	Second string
}

// ExpressionSpec mirrors handlebars::template::ExpressionSpec.
type ExpressionSpec struct {
	Name       Parameter
	Params     []Parameter
	Hash       map[string]Parameter
	BlockParam *BlockParam
	OmitPreWS  bool
	OmitProWS  bool
}

// HelperTemplate mirrors handlebars::template::HelperTemplate.
type HelperTemplate struct {
	Name              Parameter
	Params            []Parameter
	Hash              map[string]Parameter
	BlockParam        *BlockParam
	Template          *Template
	Inverse           *Template
	Block             bool
	Chain             bool
	indentBeforeWrite bool
}

func newHelperTemplate(exp ExpressionSpec, block bool, indentBeforeWrite bool) *HelperTemplate {
	return &HelperTemplate{
		Name:              exp.Name,
		Params:            exp.Params,
		Hash:              exp.Hash,
		BlockParam:        exp.BlockParam,
		Block:             block,
		indentBeforeWrite: indentBeforeWrite,
	}
}

func newChainHelperTemplate(exp ExpressionSpec, block bool, indentBeforeWrite bool) *HelperTemplate {
	ht := newHelperTemplate(exp, block, indentBeforeWrite)
	ht.Chain = true
	return ht
}

func (ht *HelperTemplate) isNameOnly() bool {
	return !ht.Block && len(ht.Params) == 0 && len(ht.Hash) == 0
}

func (ht *HelperTemplate) insertInverseNode(node *HelperTemplate) {
	chainTmpl := &Template{}
	node.Inverse = ht.Inverse
	ht.Inverse = chainTmpl
	chainTmpl.Elements = append(chainTmpl.Elements, TemplateElement{
		Kind:   ElemHelperBlock,
		Helper: node,
	})
}

func (ht *HelperTemplate) refChainHead() *HelperTemplate {
	if ht.Chain && ht.Inverse != nil && len(ht.Inverse.Elements) == 1 && ht.Inverse.Elements[0].Kind == ElemHelperBlock {
		return ht.Inverse.Elements[0].Helper
	}
	return nil
}

func (ht *HelperTemplate) setChainTemplate(tmpl *Template) {
	if head := ht.refChainHead(); head != nil {
		head.Template = tmpl
	} else {
		ht.Template = tmpl
	}
}

func (ht *HelperTemplate) revertChainAndSet(inverse *Template) {
	if ht.Chain {
		var prev *Template
		if head := ht.refChainHead(); head != nil {
			if head.Template != nil {
				prev = inverse
			} else {
				head.Template = inverse
			}
		} else {
			prev = inverse
		}
		for ht.Inverse != nil {
			node := ht.Inverse
			if len(node.Elements) != 1 || node.Elements[0].Kind != ElemHelperBlock {
				break
			}
			c := node.Elements[0].Helper
			ht.Inverse = c.Inverse
			c.Inverse = prev
			c.Chain = false
			prev = node
		}
		ht.Chain = false
		ht.Inverse = prev
		return
	}
	if ht.Template == nil {
		ht.Template = inverse
	} else {
		ht.Inverse = inverse
	}
}

// --- Pest grammar (handlebars 6.3.0, src/grammar.pest) ---

type pestRule int

const (
	ruleTemplate pestRule = iota
	ruleEscape
	ruleRawText
	ruleRawBlockText
	ruleLiteral
	ruleNullLiteral
	ruleBooleanLiteral
	ruleNumberLiteral
	ruleStringInnerDoubleQuote
	ruleStringInnerSingleQuote
	ruleStringLiteral
	ruleArrayLiteral
	ruleObjectLiteral
	ruleIdentifier
	rulePartialIdentifier
	ruleReference
	ruleHelperParameter
	ruleHash
	ruleBlockParam
	ruleSubexpression
	ruleLeadingTilde
	ruleTrailingTilde
	ruleExpression
	ruleHTMLExpression
	ruleDecoratorExpression
	rulePartialExpression
	ruleInvertTagItem
	ruleInvertTag
	ruleInvertChainTag
	ruleHelperBlockStart
	ruleHelperBlockEnd
	ruleDecoratorBlockStart
	ruleDecoratorBlockEnd
	rulePartialBlockStart
	rulePartialBlockEnd
	ruleRawBlockStart
	ruleRawBlockEnd
	ruleHBSComment
	ruleHBSCommentCompact
)

type pestPair struct {
	rule     pestRule
	start    int
	end      int
	children []pestPair
}

type pestParser struct {
	src string
	pos int
}

// WHITESPACE = _{ " " | "\t" | "\n" | "\r" }
func isPestWS(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func (p *pestParser) skipWS() {
	for p.pos < len(p.src) && isPestWS(p.src[p.pos]) {
		p.pos++
	}
}

func (p *pestParser) matchLit(lit string) bool {
	if strings.HasPrefix(p.src[p.pos:], lit) {
		p.pos += len(lit)
		return true
	}
	return false
}

func (p *pestParser) atEOF() bool {
	return p.pos >= len(p.src)
}

func (p *pestParser) peekRune() (rune, int, bool) {
	if p.pos >= len(p.src) {
		return 0, 0, false
	}
	r, sz := utf8.DecodeRuneInString(p.src[p.pos:])
	return r, sz, true
}

// symbol_char = _{ ASCII_ALPHANUMERIC | "-" | "_" | "$" | '\u{80}'..'\u{10ffff}' }
// (implemented in path.go as isSymbolChar)

// partial_symbol_char = _{ ASCII_ALPHANUMERIC | "-" | "_" | '\u{80}'..'\u{10ffff}' | "/" | "." }
func isPartialSymbolChar(r rune) bool {
	if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
		return true
	}
	if r == '-' || r == '_' || r == '/' || r == '.' {
		return true
	}
	return r >= 0x80 && r <= 0x10ffff
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isASCIIHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

// keywords = { "as" | "else" }
func (p *pestParser) parseKeywords() bool {
	save := p.pos
	if p.matchLit("as") || p.matchLit("else") {
		return true
	}
	p.pos = save
	return false
}

// escape = @{ ("\\" ~ "{{" ~ "{{"?) | ("\\" ~ "\\"+ ~ &"{{") }
func (p *pestParser) parseEscape() (pestPair, bool) {
	start := p.pos
	if !p.matchLit(`\`) {
		return pestPair{}, false
	}
	if p.matchLit("{{") {
		// Greedy optional second "{{".
		p.matchLit("{{")
		return pestPair{rule: ruleEscape, start: start, end: p.pos}, true
	}
	bsStart := p.pos
	for p.pos < len(p.src) && p.src[p.pos] == '\\' {
		p.pos++
	}
	if p.pos > bsStart && strings.HasPrefix(p.src[p.pos:], "{{") {
		return pestPair{rule: ruleEscape, start: start, end: p.pos}, true
	}
	p.pos = start
	return pestPair{}, false
}

// raw_text = ${ ( escape | (!"{{" ~ ANY) )+ }
func (p *pestParser) parseRawText() (pestPair, bool) {
	start := p.pos
	var children []pestPair
	matched := false
	for !p.atEOF() {
		if esc, ok := p.parseEscape(); ok {
			children = append(children, esc)
			matched = true
			continue
		}
		if strings.HasPrefix(p.src[p.pos:], "{{") {
			break
		}
		_, sz, _ := p.peekRune()
		p.pos += sz
		matched = true
	}
	if !matched {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleRawText, start: start, end: p.pos, children: children}, true
}

// raw_block_text = ${ ( escape | (!"{{{{" ~ ANY) )* }
func (p *pestParser) parseRawBlockText() pestPair {
	start := p.pos
	var children []pestPair
	for !p.atEOF() {
		if esc, ok := p.parseEscape(); ok {
			children = append(children, esc)
			continue
		}
		if strings.HasPrefix(p.src[p.pos:], "{{{{") {
			break
		}
		_, sz, _ := p.peekRune()
		p.pos += sz
	}
	return pestPair{rule: ruleRawBlockText, start: start, end: p.pos, children: children}
}

// null_literal = @{ "null" ~ !symbol_char }
func (p *pestParser) parseNullLiteral() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("null") {
		return pestPair{}, false
	}
	if r, _, ok := p.peekRune(); ok && isSymbolChar(r) {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleNullLiteral, start: start, end: p.pos}, true
}

// boolean_literal = @{ ("true" | "false") ~ !symbol_char }
func (p *pestParser) parseBooleanLiteral() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("true") && !p.matchLit("false") {
		return pestPair{}, false
	}
	if r, _, ok := p.peekRune(); ok && isSymbolChar(r) {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleBooleanLiteral, start: start, end: p.pos}, true
}

// number_literal = @{ "-"? ~ ASCII_DIGIT+ ~ "."? ~ ASCII_DIGIT* ~ ("E" ~ "-"? ~ ASCII_DIGIT+)? ~ !symbol_char }
func (p *pestParser) parseNumberLiteral() (pestPair, bool) {
	start := p.pos
	if !p.atEOF() && p.src[p.pos] == '-' {
		p.pos++
	}
	dStart := p.pos
	for !p.atEOF() && isASCIIDigit(p.src[p.pos]) {
		p.pos++
	}
	if p.pos == dStart {
		p.pos = start
		return pestPair{}, false
	}
	if !p.atEOF() && p.src[p.pos] == '.' {
		p.pos++
	}
	for !p.atEOF() && isASCIIDigit(p.src[p.pos]) {
		p.pos++
	}
	if !p.atEOF() && p.src[p.pos] == 'E' {
		expSave := p.pos
		p.pos++
		if !p.atEOF() && p.src[p.pos] == '-' {
			p.pos++
		}
		edStart := p.pos
		for !p.atEOF() && isASCIIDigit(p.src[p.pos]) {
			p.pos++
		}
		if p.pos == edStart {
			p.pos = expSave
		}
	}
	if r, _, ok := p.peekRune(); ok && isSymbolChar(r) {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleNumberLiteral, start: start, end: p.pos}, true
}

// json_char_double_quote = {
//
//	!("\"" | "\\") ~ ANY
//	| "\\" ~ ("\"" | "\\" | "/" | "b" | "f" | "n" | "r" | "t")
//	| "\\" ~ ("u" ~ ASCII_HEX_DIGIT{4})
//
// }
func (p *pestParser) parseJSONCharDoubleQuote() bool {
	if p.atEOF() {
		return false
	}
	c := p.src[p.pos]
	if c != '"' && c != '\\' {
		_, sz, _ := p.peekRune()
		p.pos += sz
		return true
	}
	if c == '\\' && p.pos+1 < len(p.src) {
		n := p.src[p.pos+1]
		switch n {
		case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
			p.pos += 2
			return true
		case 'u':
			if p.pos+6 <= len(p.src) &&
				isASCIIHexDigit(p.src[p.pos+2]) &&
				isASCIIHexDigit(p.src[p.pos+3]) &&
				isASCIIHexDigit(p.src[p.pos+4]) &&
				isASCIIHexDigit(p.src[p.pos+5]) {
				p.pos += 6
				return true
			}
		}
	}
	return false
}

// json_char_single_quote = {
//
//	!("'" | "\\") ~ ANY
//	| "\\" ~ ("'" | "\\" | "/" | "b" | "f" | "n" | "r" | "t")
//	| "\\" ~ ("u" ~ ASCII_HEX_DIGIT{4})
//
// }
func (p *pestParser) parseJSONCharSingleQuote() bool {
	if p.atEOF() {
		return false
	}
	c := p.src[p.pos]
	if c != '\'' && c != '\\' {
		_, sz, _ := p.peekRune()
		p.pos += sz
		return true
	}
	if c == '\\' && p.pos+1 < len(p.src) {
		n := p.src[p.pos+1]
		switch n {
		case '\'', '\\', '/', 'b', 'f', 'n', 'r', 't':
			p.pos += 2
			return true
		case 'u':
			if p.pos+6 <= len(p.src) &&
				isASCIIHexDigit(p.src[p.pos+2]) &&
				isASCIIHexDigit(p.src[p.pos+3]) &&
				isASCIIHexDigit(p.src[p.pos+4]) &&
				isASCIIHexDigit(p.src[p.pos+5]) {
				p.pos += 6
				return true
			}
		}
	}
	return false
}

// string_literal = ${ ("\"" ~ string_inner_double_quote ~ "\"") | ("'" ~ string_inner_single_quote ~ "'") }
func (p *pestParser) parseStringLiteral() (pestPair, bool) {
	start := p.pos
	if p.matchLit(`"`) {
		inStart := p.pos
		for p.parseJSONCharDoubleQuote() {
		}
		inEnd := p.pos
		if p.matchLit(`"`) {
			return pestPair{
				rule:     ruleStringLiteral,
				start:    start,
				end:      p.pos,
				children: []pestPair{{rule: ruleStringInnerDoubleQuote, start: inStart, end: inEnd}},
			}, true
		}
		p.pos = start
		return pestPair{}, false
	}
	if p.matchLit(`'`) {
		inStart := p.pos
		for p.parseJSONCharSingleQuote() {
		}
		inEnd := p.pos
		if p.matchLit(`'`) {
			return pestPair{
				rule:     ruleStringLiteral,
				start:    start,
				end:      p.pos,
				children: []pestPair{{rule: ruleStringInnerSingleQuote, start: inStart, end: inEnd}},
			}, true
		}
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{}, false
}

// array_literal = { "[" ~ literal? ~ ("," ~ literal)* ~ "]" }
func (p *pestParser) parseArrayLiteral() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("[") {
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lit, ok := p.parseLiteral(); ok {
		children = append(children, lit)
	}
	for {
		save := p.pos
		p.skipWS()
		if !p.matchLit(",") {
			p.pos = save
			break
		}
		p.skipWS()
		lit, ok := p.parseLiteral()
		if !ok {
			p.pos = save
			break
		}
		children = append(children, lit)
	}
	p.skipWS()
	if !p.matchLit("]") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleArrayLiteral, start: start, end: p.pos, children: children}, true
}

// object_literal = { "{" ~ (string_literal ~ ":" ~ literal)? ~ ("," ~ string_literal ~ ":" ~ literal)* ~ "}" }
func (p *pestParser) parseObjectLiteral() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("{") {
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if k, ok := p.parseStringLiteral(); ok {
		p.skipWS()
		if p.matchLit(":") {
			p.skipWS()
			if v, ok := p.parseLiteral(); ok {
				children = append(children, k, v)
			} else {
				p.pos = start
				return pestPair{}, false
			}
		} else {
			p.pos = start
			return pestPair{}, false
		}
	}
	for {
		save := p.pos
		p.skipWS()
		if !p.matchLit(",") {
			p.pos = save
			break
		}
		p.skipWS()
		k, ok := p.parseStringLiteral()
		if !ok {
			p.pos = save
			break
		}
		p.skipWS()
		if !p.matchLit(":") {
			p.pos = save
			break
		}
		p.skipWS()
		v, ok := p.parseLiteral()
		if !ok {
			p.pos = save
			break
		}
		children = append(children, k, v)
	}
	p.skipWS()
	if !p.matchLit("}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleObjectLiteral, start: start, end: p.pos, children: children}, true
}

// literal = { string_literal | array_literal | object_literal | number_literal | null_literal | boolean_literal }
func (p *pestParser) parseLiteral() (pestPair, bool) {
	start := p.pos
	var child pestPair
	var ok bool
	if child, ok = p.parseStringLiteral(); !ok {
		if child, ok = p.parseArrayLiteral(); !ok {
			if child, ok = p.parseObjectLiteral(); !ok {
				if child, ok = p.parseNumberLiteral(); !ok {
					if child, ok = p.parseNullLiteral(); !ok {
						child, ok = p.parseBooleanLiteral()
					}
				}
			}
		}
	}
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleLiteral, start: start, end: p.pos, children: []pestPair{child}}, true
}

// identifier = @{ symbol_char+ }
func (p *pestParser) parseIdentifier() (pestPair, bool) {
	start := p.pos
	for {
		r, sz, ok := p.peekRune()
		if !ok || !isSymbolChar(r) {
			break
		}
		p.pos += sz
	}
	if p.pos == start {
		return pestPair{}, false
	}
	return pestPair{rule: ruleIdentifier, start: start, end: p.pos}, true
}

// partial_identifier = @{ partial_symbol_char+ | ("[" ~ ANY+ ~ "]") | ("'" ~ (!"'" ~ ("\\'" | ANY))+ ~ "'") }
func (p *pestParser) parsePartialIdentifier() (pestPair, bool) {
	start := p.pos
	for {
		r, sz, ok := p.peekRune()
		if !ok || !isPartialSymbolChar(r) {
			break
		}
		p.pos += sz
	}
	if p.pos > start {
		return pestPair{rule: rulePartialIdentifier, start: start, end: p.pos}, true
	}
	if p.matchLit("[") {
		if !p.atEOF() {
			// ANY+ is greedy in Pest; backtrack to last ']' before end if needed.
			if idx := strings.LastIndexByte(p.src[p.pos+1:], ']'); idx >= 0 {
				p.pos = p.pos + 1 + idx + 1
				return pestPair{rule: rulePartialIdentifier, start: start, end: p.pos}, true
			}
		}
		p.pos = start
		return pestPair{}, false
	}
	if p.matchLit("'") {
		matched := false
		for !p.atEOF() && p.src[p.pos] != '\'' {
			if p.matchLit(`\'`) {
				matched = true
				continue
			}
			_, sz, _ := p.peekRune()
			p.pos += sz
			matched = true
		}
		if matched && p.matchLit("'") {
			return pestPair{rule: rulePartialIdentifier, start: start, end: p.pos}, true
		}
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{}, false
}

// reference = ${ path_inline }
func (p *pestParser) parseReference() (pestPair, bool) {
	start := p.pos
	_, n, ok := parsePathPrefix(p.src[p.pos:])
	if !ok {
		return pestPair{}, false
	}
	p.pos += n
	return pestPair{rule: ruleReference, start: start, end: p.pos}, true
}

// name = _{ subexpression | reference }
func (p *pestParser) parseName() (pestPair, bool) {
	if sub, ok := p.parseSubexpression(); ok {
		return sub, true
	}
	return p.parseReference()
}

// helper_parameter = { !(keywords ~ !symbol_char) ~ (literal | reference | subexpression) }
// Because helper_parameter is non-atomic, Pest skips WHITESPACE between `keywords`
// and `!symbol_char`, so `as` / `else` followed by whitespace and a symbol_char
// (e.g. `{{#if as z=1}}`, `{{#each arr as x}}`) is accepted upstream.
func (p *pestParser) parseHelperParameter() (pestPair, bool) {
	start := p.pos
	// Negative lookahead: !(keywords ~ !symbol_char)
	kwSave := p.pos
	if p.parseKeywords() {
		p.skipWS()
		r, _, ok := p.peekRune()
		if !ok || !isSymbolChar(r) {
			p.pos = start
			return pestPair{}, false
		}
	}
	p.pos = kwSave

	var child pestPair
	var ok bool
	if child, ok = p.parseLiteral(); !ok {
		if child, ok = p.parseReference(); !ok {
			child, ok = p.parseSubexpression()
		}
	}
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleHelperParameter, start: start, end: p.pos, children: []pestPair{child}}, true
}

// hash = { identifier ~ "=" ~ helper_parameter }
func (p *pestParser) parseHash() (pestPair, bool) {
	start := p.pos
	id, ok := p.parseIdentifier()
	if !ok {
		return pestPair{}, false
	}
	p.skipWS()
	if !p.matchLit("=") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	val, ok := p.parseHelperParameter()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleHash, start: start, end: p.pos, children: []pestPair{id, val}}, true
}

// block_param = { "as" ~ "|" ~ identifier ~ identifier? ~ "|" }
func (p *pestParser) parseBlockParam() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("as") {
		return pestPair{}, false
	}
	p.skipWS()
	if !p.matchLit("|") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	id1, ok := p.parseIdentifier()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children := []pestPair{id1}
	save := p.pos
	p.skipWS()
	if id2, ok := p.parseIdentifier(); ok {
		children = append(children, id2)
	} else {
		p.pos = save
	}
	p.skipWS()
	if !p.matchLit("|") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleBlockParam, start: start, end: p.pos, children: children}, true
}

// exp_line = _{ identifier ~ (hash | helper_parameter)* ~ block_param? }
func (p *pestParser) parseExpLine() ([]pestPair, bool) {
	start := p.pos
	id, ok := p.parseIdentifier()
	if !ok {
		return nil, false
	}
	children := []pestPair{id}
	for {
		save := p.pos
		p.skipWS()
		if h, ok := p.parseHash(); ok {
			children = append(children, h)
			continue
		}
		if hp, ok := p.parseHelperParameter(); ok {
			children = append(children, hp)
			continue
		}
		p.pos = save
		break
	}
	save := p.pos
	p.skipWS()
	if bp, ok := p.parseBlockParam(); ok {
		children = append(children, bp)
	} else {
		p.pos = save
	}
	_ = start
	return children, true
}

// partial_exp_line = _{ (partial_identifier | name) ~ (hash | helper_parameter)* }
func (p *pestParser) parsePartialExpLine() ([]pestPair, bool) {
	var head pestPair
	var ok bool
	if head, ok = p.parsePartialIdentifier(); !ok {
		head, ok = p.parseName()
	}
	if !ok {
		return nil, false
	}
	children := []pestPair{head}
	for {
		save := p.pos
		p.skipWS()
		if h, ok := p.parseHash(); ok {
			children = append(children, h)
			continue
		}
		if hp, ok := p.parseHelperParameter(); ok {
			children = append(children, hp)
			continue
		}
		p.pos = save
		break
	}
	return children, true
}

// subexpression = { "(" ~ ((identifier ~ (hash | helper_parameter)+) | reference) ~ ")" }
func (p *pestParser) parseSubexpression() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("(") {
		return pestPair{}, false
	}
	p.skipWS()
	var children []pestPair
	if pair, ok := p.parseHelperCallOrName(); ok {
		children = pair
	} else {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	if !p.matchLit(")") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleSubexpression, start: start, end: p.pos, children: children}, true
}

// helper_call_or_name matches ((identifier ~ (hash | helper_parameter)+) | reference)
func (p *pestParser) parseHelperCallOrName() ([]pestPair, bool) {
	save := p.pos
	if id, ok := p.parseIdentifier(); ok {
		children := []pestPair{id}
		args := 0
		for {
			asave := p.pos
			p.skipWS()
			if h, ok := p.parseHash(); ok {
				children = append(children, h)
				args++
				continue
			}
			if hp, ok := p.parseHelperParameter(); ok {
				children = append(children, hp)
				args++
				continue
			}
			p.pos = asave
			break
		}
		if args > 0 {
			return children, true
		}
	}
	p.pos = save
	if ref, ok := p.parseReference(); ok {
		return []pestPair{ref}, true
	}
	p.pos = save
	return nil, false
}

// helper_call_or_full_name matches ((identifier ~ (hash | helper_parameter)+) | name)
func (p *pestParser) parseHelperCallOrFullName() ([]pestPair, bool) {
	save := p.pos
	if id, ok := p.parseIdentifier(); ok {
		children := []pestPair{id}
		args := 0
		for {
			asave := p.pos
			p.skipWS()
			if h, ok := p.parseHash(); ok {
				children = append(children, h)
				args++
				continue
			}
			if hp, ok := p.parseHelperParameter(); ok {
				children = append(children, hp)
				args++
				continue
			}
			p.pos = asave
			break
		}
		if args > 0 {
			return children, true
		}
	}
	p.pos = save
	if nm, ok := p.parseName(); ok {
		return []pestPair{nm}, true
	}
	p.pos = save
	return nil, false
}

// leading_tilde_to_omit_whitespace = { "~" }
func (p *pestParser) parseLeadingTilde() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("~") {
		return pestPair{}, false
	}
	return pestPair{rule: ruleLeadingTilde, start: start, end: p.pos}, true
}

// trailing_tilde_to_omit_whitespace = { "~" }
func (p *pestParser) parseTrailingTilde() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("~") {
		return pestPair{}, false
	}
	return pestPair{rule: ruleTrailingTilde, start: start, end: p.pos}, true
}

// invert_tag_item = { "else" | "^" }
func (p *pestParser) parseInvertTagItem() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("else") && !p.matchLit("^") {
		return pestPair{}, false
	}
	return pestPair{rule: ruleInvertTagItem, start: start, end: p.pos}, true
}

// invert_tag = { !escape ~ "{{" ~ leading_tilde? ~ invert_tag_item ~ trailing_tilde? ~ "}}" }
func (p *pestParser) parseInvertTag() (pestPair, bool) {
	start := p.pos
	if _, ok := p.parseEscape(); ok {
		p.pos = start
		return pestPair{}, false
	}
	if !p.matchLit("{{") {
		p.pos = start
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lt, ok := p.parseLeadingTilde(); ok {
		children = append(children, lt)
		p.skipWS()
	}
	item, ok := p.parseInvertTagItem()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, item)
	p.skipWS()
	if tt, ok := p.parseTrailingTilde(); ok {
		children = append(children, tt)
		p.skipWS()
	}
	if !p.matchLit("}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleInvertTag, start: start, end: p.pos, children: children}, true
}

// invert_chain_tag = { !escape ~ "{{" ~ leading_tilde? ~ invert_tag_item ~ exp_line ~ trailing_tilde? ~ "}}" }
func (p *pestParser) parseInvertChainTag() (pestPair, bool) {
	start := p.pos
	if _, ok := p.parseEscape(); ok {
		p.pos = start
		return pestPair{}, false
	}
	if !p.matchLit("{{") {
		p.pos = start
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lt, ok := p.parseLeadingTilde(); ok {
		children = append(children, lt)
		p.skipWS()
	}
	item, ok := p.parseInvertTagItem()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, item)
	p.skipWS()
	exp, ok := p.parseExpLine()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, exp...)
	p.skipWS()
	if tt, ok := p.parseTrailingTilde(); ok {
		children = append(children, tt)
		p.skipWS()
	}
	if !p.matchLit("}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleInvertChainTag, start: start, end: p.pos, children: children}, true
}

// expression = { !(invert_tag | invert_chain_tag) ~ "{{" ~ leading_tilde? ~ ((identifier ~ (hash | helper_parameter)+) | name) ~ trailing_tilde? ~ "}}" }
func (p *pestParser) parseExpression() (pestPair, bool) {
	start := p.pos
	if _, ok := p.parseInvertTag(); ok {
		p.pos = start
		return pestPair{}, false
	}
	if _, ok := p.parseInvertChainTag(); ok {
		p.pos = start
		return pestPair{}, false
	}
	if !p.matchLit("{{") {
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lt, ok := p.parseLeadingTilde(); ok {
		children = append(children, lt)
		p.skipWS()
	}
	body, ok := p.parseHelperCallOrFullName()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, body...)
	p.skipWS()
	if tt, ok := p.parseTrailingTilde(); ok {
		children = append(children, tt)
		p.skipWS()
	}
	if !p.matchLit("}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleExpression, start: start, end: p.pos, children: children}, true
}

// html_expression = { (html_expression_triple_bracket_legacy | html_expression_triple_bracket) | amp_expression }
func (p *pestParser) parseHTMLExpression() (pestPair, bool) {
	start := p.pos
	// html_expression_triple_bracket_legacy
	if p.matchLit("{{{") {
		var children []pestPair
		p.skipWS()
		if lt, ok := p.parseLeadingTilde(); ok {
			children = append(children, lt)
			p.skipWS()
		}
		if body, ok := p.parseHelperCallOrFullName(); ok {
			children = append(children, body...)
			p.skipWS()
			if tt, ok := p.parseTrailingTilde(); ok {
				children = append(children, tt)
				p.skipWS()
			}
			if p.matchLit("}}}") {
				return pestPair{rule: ruleHTMLExpression, start: start, end: p.pos, children: children}, true
			}
		}
		p.pos = start
	}
	// html_expression_triple_bracket
	if p.matchLit("{{") {
		var children []pestPair
		p.skipWS()
		if lt, ok := p.parseLeadingTilde(); ok {
			children = append(children, lt)
			p.skipWS()
		}
		if p.matchLit("{") {
			p.skipWS()
			if body, ok := p.parseHelperCallOrFullName(); ok {
				children = append(children, body...)
				p.skipWS()
				if p.matchLit("}") {
					p.skipWS()
					if tt, ok := p.parseTrailingTilde(); ok {
						children = append(children, tt)
						p.skipWS()
					}
					if p.matchLit("}}") {
						return pestPair{rule: ruleHTMLExpression, start: start, end: p.pos, children: children}, true
					}
				}
			}
		}
		p.pos = start
	}
	// amp_expression
	if p.matchLit("{{") {
		var children []pestPair
		p.skipWS()
		if lt, ok := p.parseLeadingTilde(); ok {
			children = append(children, lt)
			p.skipWS()
		}
		if p.matchLit("&") {
			p.skipWS()
			if nm, ok := p.parseName(); ok {
				children = append(children, nm)
				p.skipWS()
				if tt, ok := p.parseTrailingTilde(); ok {
					children = append(children, tt)
					p.skipWS()
				}
				if p.matchLit("}}") {
					return pestPair{rule: ruleHTMLExpression, start: start, end: p.pos, children: children}, true
				}
			}
		}
		p.pos = start
	}
	return pestPair{}, false
}

// helper_block_start = { "{{" ~ leading_tilde? ~ "#" ~ exp_line ~ trailing_tilde? ~ "}}" }
func (p *pestParser) parseHelperBlockStart() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("{{") {
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lt, ok := p.parseLeadingTilde(); ok {
		children = append(children, lt)
		p.skipWS()
	}
	if !p.matchLit("#") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	exp, ok := p.parseExpLine()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, exp...)
	p.skipWS()
	if tt, ok := p.parseTrailingTilde(); ok {
		children = append(children, tt)
		p.skipWS()
	}
	if !p.matchLit("}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleHelperBlockStart, start: start, end: p.pos, children: children}, true
}

// helper_block_end = { "{{" ~ leading_tilde? ~ "/" ~ identifier ~ trailing_tilde? ~ "}}" }
func (p *pestParser) parseHelperBlockEnd() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("{{") {
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lt, ok := p.parseLeadingTilde(); ok {
		children = append(children, lt)
		p.skipWS()
	}
	if !p.matchLit("/") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	id, ok := p.parseIdentifier()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, id)
	p.skipWS()
	if tt, ok := p.parseTrailingTilde(); ok {
		children = append(children, tt)
		p.skipWS()
	}
	if !p.matchLit("}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleHelperBlockEnd, start: start, end: p.pos, children: children}, true
}

// helper_block = _{ helper_block_start ~ template ~ (invert_chain_tag ~ template)* ~ (invert_tag ~ template)? ~ helper_block_end }
func (p *pestParser) parseHelperBlock() ([]pestPair, bool) {
	start := p.pos
	hs, ok := p.parseHelperBlockStart()
	if !ok {
		return nil, false
	}
	out := []pestPair{hs}
	out = append(out, p.parseTemplate())
	for {
		save := p.pos
		p.skipWS()
		ict, ok := p.parseInvertChainTag()
		if !ok {
			p.pos = save
			break
		}
		out = append(out, ict, p.parseTemplate())
	}
	{
		save := p.pos
		p.skipWS()
		if it, ok := p.parseInvertTag(); ok {
			out = append(out, it, p.parseTemplate())
		} else {
			p.pos = save
		}
	}
	p.skipWS()
	he, ok := p.parseHelperBlockEnd()
	if !ok {
		p.pos = start
		return nil, false
	}
	out = append(out, he)
	return out, true
}

// decorator_expression = { "{{" ~ leading_tilde? ~ "*" ~ exp_line ~ trailing_tilde? ~ "}}" }
func (p *pestParser) parseDecoratorExpression() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("{{") {
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lt, ok := p.parseLeadingTilde(); ok {
		children = append(children, lt)
		p.skipWS()
	}
	if !p.matchLit("*") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	exp, ok := p.parseExpLine()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, exp...)
	p.skipWS()
	if tt, ok := p.parseTrailingTilde(); ok {
		children = append(children, tt)
		p.skipWS()
	}
	if !p.matchLit("}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleDecoratorExpression, start: start, end: p.pos, children: children}, true
}

// partial_expression = { "{{" ~ leading_tilde? ~ ">" ~ partial_exp_line ~ trailing_tilde? ~ "}}" }
func (p *pestParser) parsePartialExpression() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("{{") {
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lt, ok := p.parseLeadingTilde(); ok {
		children = append(children, lt)
		p.skipWS()
	}
	if !p.matchLit(">") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	exp, ok := p.parsePartialExpLine()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, exp...)
	p.skipWS()
	if tt, ok := p.parseTrailingTilde(); ok {
		children = append(children, tt)
		p.skipWS()
	}
	if !p.matchLit("}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: rulePartialExpression, start: start, end: p.pos, children: children}, true
}

// decorator_block_start / decorator_block_end / decorator_block
func (p *pestParser) parseDecoratorBlockStart() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("{{") {
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lt, ok := p.parseLeadingTilde(); ok {
		children = append(children, lt)
		p.skipWS()
	}
	if !p.matchLit("#") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	if !p.matchLit("*") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	exp, ok := p.parseExpLine()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, exp...)
	p.skipWS()
	if tt, ok := p.parseTrailingTilde(); ok {
		children = append(children, tt)
		p.skipWS()
	}
	if !p.matchLit("}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleDecoratorBlockStart, start: start, end: p.pos, children: children}, true
}

func (p *pestParser) parseDecoratorBlockEnd() (pestPair, bool) {
	he, ok := p.parseHelperBlockEnd()
	if !ok {
		return pestPair{}, false
	}
	he.rule = ruleDecoratorBlockEnd
	return he, true
}

func (p *pestParser) parseDecoratorBlock() ([]pestPair, bool) {
	start := p.pos
	ds, ok := p.parseDecoratorBlockStart()
	if !ok {
		return nil, false
	}
	p.skipWS()
	body := p.parseTemplate()
	p.skipWS()
	de, ok := p.parseDecoratorBlockEnd()
	if !ok {
		p.pos = start
		return nil, false
	}
	return []pestPair{ds, body, de}, true
}

// partial_block_start / partial_block_end / partial_block
func (p *pestParser) parsePartialBlockStart() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("{{") {
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lt, ok := p.parseLeadingTilde(); ok {
		children = append(children, lt)
		p.skipWS()
	}
	if !p.matchLit("#") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	if !p.matchLit(">") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	exp, ok := p.parsePartialExpLine()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, exp...)
	p.skipWS()
	if tt, ok := p.parseTrailingTilde(); ok {
		children = append(children, tt)
		p.skipWS()
	}
	if !p.matchLit("}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: rulePartialBlockStart, start: start, end: p.pos, children: children}, true
}

func (p *pestParser) parsePartialBlockEnd() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("{{") {
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lt, ok := p.parseLeadingTilde(); ok {
		children = append(children, lt)
		p.skipWS()
	}
	if !p.matchLit("/") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	id, ok := p.parsePartialIdentifier()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, id)
	p.skipWS()
	if tt, ok := p.parseTrailingTilde(); ok {
		children = append(children, tt)
		p.skipWS()
	}
	if !p.matchLit("}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: rulePartialBlockEnd, start: start, end: p.pos, children: children}, true
}

func (p *pestParser) parsePartialBlock() ([]pestPair, bool) {
	start := p.pos
	ps, ok := p.parsePartialBlockStart()
	if !ok {
		return nil, false
	}
	p.skipWS()
	body := p.parseTemplate()
	p.skipWS()
	pe, ok := p.parsePartialBlockEnd()
	if !ok {
		p.pos = start
		return nil, false
	}
	return []pestPair{ps, body, pe}, true
}

// raw_block_start / raw_block_end / raw_block
func (p *pestParser) parseRawBlockStart() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("{{{{") {
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lt, ok := p.parseLeadingTilde(); ok {
		children = append(children, lt)
		p.skipWS()
	}
	exp, ok := p.parseExpLine()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, exp...)
	p.skipWS()
	if tt, ok := p.parseTrailingTilde(); ok {
		children = append(children, tt)
		p.skipWS()
	}
	if !p.matchLit("}}}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleRawBlockStart, start: start, end: p.pos, children: children}, true
}

func (p *pestParser) parseRawBlockEnd() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("{{{{") {
		return pestPair{}, false
	}
	var children []pestPair
	p.skipWS()
	if lt, ok := p.parseLeadingTilde(); ok {
		children = append(children, lt)
		p.skipWS()
	}
	if !p.matchLit("/") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	id, ok := p.parseIdentifier()
	if !ok {
		p.pos = start
		return pestPair{}, false
	}
	children = append(children, id)
	p.skipWS()
	if tt, ok := p.parseTrailingTilde(); ok {
		children = append(children, tt)
		p.skipWS()
	}
	if !p.matchLit("}}}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleRawBlockEnd, start: start, end: p.pos, children: children}, true
}

func (p *pestParser) parseRawBlock() ([]pestPair, bool) {
	start := p.pos
	rs, ok := p.parseRawBlockStart()
	if !ok {
		return nil, false
	}
	p.skipWS()
	txt := p.parseRawBlockText()
	p.skipWS()
	re, ok := p.parseRawBlockEnd()
	if !ok {
		p.pos = start
		return nil, false
	}
	return []pestPair{rs, txt, re}, true
}

// hbs_comment = { "{{!" ~ "--" ~ (!"--}}" ~ ANY)* ~ "--" ~ "}}" }
func (p *pestParser) parseHBSComment() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("{{!") {
		return pestPair{}, false
	}
	p.skipWS()
	if !p.matchLit("--") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	for !p.atEOF() {
		if strings.HasPrefix(p.src[p.pos:], "--}}") {
			break
		}
		_, sz, _ := p.peekRune()
		p.pos += sz
	}
	p.skipWS()
	if !p.matchLit("--") {
		p.pos = start
		return pestPair{}, false
	}
	p.skipWS()
	if !p.matchLit("}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleHBSComment, start: start, end: p.pos}, true
}

// hbs_comment_compact = { "{{!" ~ (!"}}" ~ ANY)* ~ "}}" }
func (p *pestParser) parseHBSCommentCompact() (pestPair, bool) {
	start := p.pos
	if !p.matchLit("{{!") {
		return pestPair{}, false
	}
	p.skipWS()
	for !p.atEOF() {
		if strings.HasPrefix(p.src[p.pos:], "}}") {
			break
		}
		_, sz, _ := p.peekRune()
		p.pos += sz
	}
	p.skipWS()
	if !p.matchLit("}}") {
		p.pos = start
		return pestPair{}, false
	}
	return pestPair{rule: ruleHBSCommentCompact, start: start, end: p.pos}, true
}

// template = { (raw_text | expression | html_expression | helper_block | raw_block |
//
//	hbs_comment | hbs_comment_compact | decorator_expression | decorator_block |
//	partial_expression | partial_block)* }
func (p *pestParser) parseTemplate() pestPair {
	start := p.pos
	var children []pestPair
	for {
		save := p.pos
		p.skipWS()
		if p.atEOF() {
			if p.pos > save {
				// Trailing whitespace at EOF matches raw_text so omitProWS/trimLineRequired apply.
				children = append(children, pestPair{rule: ruleRawText, start: save, end: p.pos})
			}
			break
		}
		if rt, ok := p.parseRawText(); ok {
			children = append(children, rt)
			continue
		}
		if ex, ok := p.parseExpression(); ok {
			children = append(children, ex)
			continue
		}
		if hx, ok := p.parseHTMLExpression(); ok {
			children = append(children, hx)
			continue
		}
		if hb, ok := p.parseHelperBlock(); ok {
			children = append(children, hb...)
			continue
		}
		if rb, ok := p.parseRawBlock(); ok {
			children = append(children, rb...)
			continue
		}
		if cm, ok := p.parseHBSComment(); ok {
			children = append(children, cm)
			continue
		}
		if cc, ok := p.parseHBSCommentCompact(); ok {
			children = append(children, cc)
			continue
		}
		if de, ok := p.parseDecoratorExpression(); ok {
			children = append(children, de)
			continue
		}
		if db, ok := p.parseDecoratorBlock(); ok {
			children = append(children, db...)
			continue
		}
		if pe, ok := p.parsePartialExpression(); ok {
			children = append(children, pe)
			continue
		}
		if pb, ok := p.parsePartialBlock(); ok {
			children = append(children, pb...)
			continue
		}
		p.pos = save
		break
	}
	return pestPair{rule: ruleTemplate, start: start, end: p.pos, children: children}
}

// --- compile2 (handlebars 6.3.0, src/template.rs) ---

func flattenPairs(pair pestPair, out *[]pestPair) {
	if pair.rule != ruleEscape {
		*out = append(*out, pair)
	}
	for _, ch := range pair.children {
		flattenPairs(ch, out)
	}
}

func lineColAt(source string, offset int) (int, int) {
	line := 1
	col := 1
	for i := 0; i < offset && i < len(source); i++ {
		if source[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

func removePreviousWhitespace(stack []*Template) {
	t := stack[0]
	if len(t.Elements) == 0 {
		return
	}
	last := &t.Elements[len(t.Elements)-1]
	if last.Kind == ElemRawString {
		last.Raw = strings.TrimRightFunc(last.Raw, unicode.IsSpace)
	}
}

func processStandaloneStatement(stack []*Template, source string, start, end int, preventIndent, isPartial bool) bool {
	continuation := source[end:]
	withTrailingNewline := startsWithEmptyLine(continuation) || (!isPartial && continuation == "")
	if withTrailingNewline {
		withLeadingNewline := endsWithEmptyLine(source[:start])
		if preventIndent && withLeadingNewline {
			t := stack[0]
			if len(t.Elements) > 0 {
				last := &t.Elements[len(t.Elements)-1]
				if last.Kind == ElemRawString {
					last.Raw = strings.TrimRightFunc(last.Raw, whitespaceMatcher)
				}
			}
		}
		return start == 0 || withLeadingNewline
	}
	return false
}

// rawString mirrors Template::raw_string in src/template.rs.
// Each Rule::escape child removes the single backslash at its start position.
func rawString(source string, pair *pestPair, trimStart, trimStartLine bool) TemplateElement {
	s := source
	if pair != nil && len(pair.children) > 0 {
		b := []byte(s)
		currentStart := pair.start
		spanLen := pair.end - currentStart
		leadingSpaceOffset := len(b) - spanLen
		for i := len(pair.children) - 1; i >= 0; i-- {
			sub := pair.children[i]
			if sub.rule == ruleEscape {
				relPos := leadingSpaceOffset + sub.start - currentStart
				if relPos >= 0 && relPos < len(b) {
					b = append(b[:relPos], b[relPos+1:]...)
				}
			}
		}
		s = string(b)
	}
	if trimStart {
		return TemplateElement{Kind: ElemRawString, Raw: strings.TrimLeftFunc(s, unicode.IsSpace)}
	}
	if trimStartLine {
		s = strings.TrimLeftFunc(s, whitespaceMatcher)
		return TemplateElement{Kind: ElemRawString, Raw: stripFirstNewline(s)}
	}
	return TemplateElement{Kind: ElemRawString, Raw: s}
}

type pairIter struct {
	pairs []pestPair
	idx   int
}

func (it *pairIter) next() (pestPair, bool) {
	if it.idx >= len(it.pairs) {
		return pestPair{}, false
	}
	p := it.pairs[it.idx]
	it.idx++
	return p, true
}

func (it *pairIter) peek() (pestPair, bool) {
	if it.idx >= len(it.pairs) {
		return pestPair{}, false
	}
	return it.pairs[it.idx], true
}

func parseParamFromIter(name, source string, it *pairIter) (Parameter, error) {
	param, _ := it.next()
	if param.rule == ruleHelperParameter {
		param, _ = it.next()
	}
	raw := source[param.start:param.end]
	var res Parameter
	switch param.rule {
	case ruleReference:
		segs, _, ok := parsePathPrefix(raw)
		if !ok {
			lineNo, colNo := lineColAt(source, param.start)
			return Parameter{}, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: fmt.Sprintf("invalid json path %q", raw)}
		}
		res = Parameter{Kind: ParamPath, Path: newPath(raw, segs)}
	case ruleLiteral:
		lit, _ := it.next()
		var jsonStr string
		if lit.rule == ruleStringLiteral {
			inner, ok := it.peek()
			if ok && inner.rule == ruleStringInnerSingleQuote {
				it.next()
				s := source[inner.start:inner.end]
				s = strings.ReplaceAll(s, `\'`, `'`)
				s = strings.ReplaceAll(s, `"`, `\"`)
				jsonStr = `"` + s + `"`
			} else {
				jsonStr = raw
			}
		} else {
			jsonStr = raw
		}
		v, err := parseSerdeJSON(jsonStr)
		if err != nil {
			lineNo, colNo := lineColAt(source, param.start)
			return Parameter{}, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: fmt.Sprintf("invalid parameter %q: %v", raw, err)}
		}
		res = Parameter{Kind: ParamLiteral, Literal: v}
	case ruleSubexpression:
		lineNo, colNo := lineColAt(source, param.start)
		return Parameter{}, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "subexpressions are not supported"}
	default:
		lineNo, colNo := lineColAt(source, param.start)
		return Parameter{}, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "unsupported parameter"}
	}
	for {
		n, ok := it.peek()
		if !ok || n.end > param.end {
			break
		}
		it.next()
	}
	return res, nil
}

func parseNameFromIter(name, source string, it *pairIter) (Parameter, error) {
	node, _ := it.next()
	raw := source[node.start:node.end]
	switch node.rule {
	case ruleIdentifier, rulePartialIdentifier, ruleInvertTagItem:
		return Parameter{Kind: ParamName, Name: raw}, nil
	case ruleReference:
		segs, _, ok := parsePathPrefix(raw)
		if !ok {
			lineNo, colNo := lineColAt(source, node.start)
			return Parameter{}, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: fmt.Sprintf("invalid json path %q", raw)}
		}
		return Parameter{Kind: ParamPath, Path: newPath(raw, segs)}, nil
	case ruleSubexpression:
		lineNo, colNo := lineColAt(source, node.start)
		return Parameter{}, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "subexpressions are not supported"}
	default:
		lineNo, colNo := lineColAt(source, node.start)
		return Parameter{}, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "unsupported expression name"}
	}
}

func parseHashFromIter(name, source string, it *pairIter) (string, Parameter, error) {
	keyNode, _ := it.next()
	key := source[keyNode.start:keyNode.end]
	val, err := parseParamFromIter(name, source, it)
	return key, val, err
}

func parseBlockParamFromIter(source string, it *pairIter, limit int) *BlockParam {
	p1Node, _ := it.next()
	p1 := source[p1Node.start:p1Node.end]
	if p2Node, ok := it.peek(); ok && p2Node.end <= limit {
		it.next()
		p2 := source[p2Node.start:p2Node.end]
		return &BlockParam{IsPair: true, First: p1, Second: p2}
	}
	return &BlockParam{First: p1}
}

func parseExpressionFromIter(name, source string, it *pairIter, limit int) (ExpressionSpec, error) {
	spec := ExpressionSpec{Hash: make(map[string]Parameter)}
	if p, ok := it.peek(); ok && p.rule == ruleLeadingTilde {
		spec.OmitPreWS = true
		it.next()
	}
	nm, err := parseNameFromIter(name, source, it)
	if err != nil {
		return ExpressionSpec{}, err
	}
	spec.Name = nm
	for {
		p, ok := it.peek()
		if !ok || p.end >= limit {
			break
		}
		it.next()
		switch p.rule {
		case ruleHelperParameter:
			val, err := parseParamFromIter(name, source, it)
			if err != nil {
				return ExpressionSpec{}, err
			}
			spec.Params = append(spec.Params, val)
		case ruleHash:
			k, v, err := parseHashFromIter(name, source, it)
			if err != nil {
				return ExpressionSpec{}, err
			}
			spec.Hash[k] = v
		case ruleBlockParam:
			spec.BlockParam = parseBlockParamFromIter(source, it, p.end)
		case ruleTrailingTilde:
			spec.OmitProWS = true
		}
	}
	return spec, nil
}

// Compile parses source into a Template matching handlebars 6.3.0.
func Compile(source string) (*Template, error) {
	return CompileNamed("", source)
}

// CompileNamed parses source into a named Template following handlebars 6.3.0
// src/grammar.pest and src/template.rs::compile2.
func CompileNamed(name, source string) (*Template, error) {
	p := &pestParser{src: source}
	p.skipWS()
	rootPair := p.parseTemplate()
	p.skipWS()
	if !p.atEOF() {
		lineNo, colNo := lineColAt(source, p.pos)
		return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "invalid syntax"}
	}

	var flat []pestPair
	flattenPairs(rootPair, &flat)
	it := &pairIter{pairs: flat}

	var helperStack []*HelperTemplate
	var templateStack []*Template
	omitProWS := false
	trimLineRequired := false
	hasEndPos := false
	endPos := 0

	for {
		pair, ok := it.next()
		if !ok {
			if endPos < len(source) {
				lineNo, colNo := lineColAt(source, endPos)
				templateStack[0].pushElement(TemplateElement{Kind: ElemRawString, Raw: source[endPos:]}, lineNo, colNo)
			}
			return &Template{
				Name:     name,
				Elements: templateStack[0].Elements,
				Mapping:  templateStack[0].Mapping,
			}, nil
		}

		prevEnd := 0
		if hasEndPos {
			prevEnd = endPos
		}
		isTrailingString := pair.rule != ruleTemplate &&
			pair.start != prevEnd &&
			!omitProWS &&
			pair.rule != ruleRawText &&
			pair.rule != ruleRawBlockText

		if isTrailingString {
			lineNo, colNo := lineColAt(source, pair.start)
			templateStack[0].pushElement(
				rawString(source[prevEnd:pair.start], nil, false, trimLineRequired),
				lineNo,
				colNo,
			)
			trimLineRequired = false
		}

		lineNo, colNo := lineColAt(source, pair.start)
		switch pair.rule {
		case ruleTemplate:
			templateStack = append([]*Template{{Name: name}}, templateStack...)

		case ruleRawText:
			start := pair.start
			if pair.start != prevEnd {
				start = prevEnd
			}
			templateStack[0].pushElement(
				rawString(source[start:pair.end], &pair, omitProWS, trimLineRequired),
				lineNo,
				colNo,
			)
			trimLineRequired = false

		case ruleRawBlockStart, ruleDecoratorBlockStart, rulePartialBlockStart:
			return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "raw blocks, decorators, and partials are not supported"}

		case ruleHelperBlockStart:
			exp, err := parseExpressionFromIter(name, source, it, pair.end)
			if err != nil {
				return nil, err
			}
			if exp.OmitPreWS {
				removePreviousWhitespace(templateStack)
			}
			omitProWS = exp.OmitProWS
			trimLineRequired = processStandaloneStatement(templateStack, source, pair.start, pair.end, true, false)
			indentBeforeWrite := trimLineRequired && !exp.OmitPreWS
			ht := newHelperTemplate(exp, true, indentBeforeWrite)
			helperStack = append([]*HelperTemplate{ht}, helperStack...)
			templateStack[0].Mapping = append(templateStack[0].Mapping, TemplateMapping{Line: lineNo, Col: colNo})

		case ruleInvertTag, ruleInvertChainTag:
			// Upstream template.rs panics with unreachable!() on leading_tilde before
			// invert_tag_item in invert_chain_tag; consume it cleanly here instead.
			preOmit := false
			if pair.rule == ruleInvertChainTag {
				if next, ok := it.peek(); ok && next.rule == ruleLeadingTilde {
					preOmit = true
					it.next()
				}
				if _, err := parseNameFromIter(name, source, it); err != nil {
					return nil, err
				}
			}
			exp, err := parseExpressionFromIter(name, source, it, pair.end)
			if err != nil {
				return nil, err
			}
			if preOmit {
				exp.OmitPreWS = true
			}
			if exp.OmitPreWS {
				removePreviousWhitespace(templateStack)
			}
			omitProWS = exp.OmitProWS
			trimLineRequired = processStandaloneStatement(templateStack, source, pair.start, pair.end, true, false)
			indentBeforeWrite := trimLineRequired && !exp.OmitPreWS

			t := templateStack[0]
			templateStack = templateStack[1:]
			h := helperStack[0]
			if pair.rule == ruleInvertChainTag {
				h.Chain = true
			}
			h.setChainTemplate(t)
			if pair.rule == ruleInvertChainTag {
				h.insertInverseNode(newChainHelperTemplate(exp, true, indentBeforeWrite))
			}

		case ruleExpression, ruleHTMLExpression:
			exp, err := parseExpressionFromIter(name, source, it, pair.end)
			if err != nil {
				return nil, err
			}
			if exp.OmitPreWS {
				removePreviousWhitespace(templateStack)
			}
			omitProWS = exp.OmitProWS
			ht := newHelperTemplate(exp, false, false)
			kind := ElemExpression
			if pair.rule == ruleHTMLExpression {
				kind = ElemHTMLExpression
			}
			templateStack[0].pushElement(TemplateElement{Kind: kind, Helper: ht}, lineNo, colNo)

		case ruleDecoratorExpression, rulePartialExpression:
			return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "decorators and partials are not supported"}

		case ruleHelperBlockEnd:
			exp, err := parseExpressionFromIter(name, source, it, pair.end)
			if err != nil {
				return nil, err
			}
			if exp.OmitPreWS {
				removePreviousWhitespace(templateStack)
			}
			omitProWS = exp.OmitProWS
			trimLineRequired = processStandaloneStatement(templateStack, source, pair.start, pair.end, true, false)

			h := helperStack[0]
			helperStack = helperStack[1:]
			openName, _ := h.Name.asName()
			closeName, _ := exp.Name.asName()
			if openName == closeName {
				prevT := templateStack[0]
				templateStack = templateStack[1:]
				h.revertChainAndSet(prevT)
				templateStack[0].Elements = append(templateStack[0].Elements, TemplateElement{Kind: ElemHelperBlock, Helper: h})
			} else {
				return nil, &TemplateError{
					TemplateName: name,
					LineNo:       lineNo,
					ColumnNo:     colNo,
					Reason:       fmt.Sprintf("mismatching closed helper %q, expected %q", h.Name.debugName(), exp.Name.debugName()),
				}
			}

		case ruleHBSCommentCompact:
			trimLineRequired = processStandaloneStatement(templateStack, source, pair.start, pair.end, true, false)
			text := strings.TrimSuffix(strings.TrimPrefix(source[pair.start:pair.end], "{{!"), "}}")
			templateStack[0].pushElement(TemplateElement{Kind: ElemComment, Raw: text}, lineNo, colNo)

		case ruleHBSComment:
			trimLineRequired = processStandaloneStatement(templateStack, source, pair.start, pair.end, true, false)
			text := strings.TrimSuffix(strings.TrimPrefix(source[pair.start:pair.end], "{{!--"), "--}}")
			templateStack[0].pushElement(TemplateElement{Kind: ElemComment, Raw: text}, lineNo, colNo)
		}

		if pair.rule != ruleTemplate {
			endPos = pair.end
			hasEndPos = true
		}
	}
}
