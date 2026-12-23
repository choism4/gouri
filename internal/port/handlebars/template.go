// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/template.rs (subset used by mobile templates
// and user-supplied custom iOS project.yml templates).
//
// Not translated (all rejected with TemplateError, never silently ignored):
// partials ({{>}}, {{#>}}), decorators ({{*}}, {{#*}}, inline), raw blocks
// ({{{{...}}}}), subexpressions, and object literals.

package handlebars

import (
	"fmt"
	"strconv"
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
	seenElse          bool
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

// unescapeRaw mirrors handlebars::template::Template::raw_string escape removal
// for the grammar.pest `escape` rule:
//
//	escape = @{ ("\\" ~ "{{" ~ "{{"?) | ("\\" ~ "\\"+ ~ &"{{") }
//
// It inspects source[end:] for the `&"{{"` lookahead.
func unescapeRaw(source string, start, end int) string {
	var b strings.Builder
	b.Grow(end - start)
	for i := start; i < end; {
		if source[i] == '\\' {
			bs := i
			for bs < len(source) && source[bs] == '\\' {
				bs++
			}
			if bs+1 < len(source) && source[bs] == '{' && source[bs+1] == '{' {
				if bs-i == 1 {
					// Single backslash escapes `{{` (or `{{{`).
					b.WriteString("{{")
					i = bs + 2
					if i < end && source[i] == '{' {
						b.WriteByte('{')
						i++
					}
					continue
				}
				// Two or more backslashes followed by `{{`: drop one backslash.
				writeEnd := bs
				if writeEnd > end {
					writeEnd = end
				}
				b.WriteString(source[i+1 : writeEnd])
				i = writeEnd
				continue
			}
			writeEnd := bs
			if writeEnd > end {
				writeEnd = end
			}
			b.WriteString(source[i:writeEnd])
			i = writeEnd
			continue
		}
		b.WriteByte(source[i])
		i++
	}
	return b.String()
}

func rawStringElement(s string, trimStart, trimStartLine bool) TemplateElement {
	if trimStart {
		return TemplateElement{Kind: ElemRawString, Raw: strings.TrimLeftFunc(s, unicode.IsSpace)}
	}
	if trimStartLine {
		s = strings.TrimLeftFunc(s, whitespaceMatcher)
		return TemplateElement{Kind: ElemRawString, Raw: stripFirstNewline(s)}
	}
	return TemplateElement{Kind: ElemRawString, Raw: s}
}

func trimPestWS(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
}

func isPestWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func allPestWhitespace(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isPestWhitespace(s[i]) {
			return false
		}
	}
	return true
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

// findNextUnescapedTag returns the byte offset of the next unescaped `{{` starting
// at pos, or len(source) if none exists.
func findNextUnescapedTag(source string, pos int) int {
	for i := pos; i < len(source); {
		if source[i] == '\\' {
			bs := i
			for bs < len(source) && source[bs] == '\\' {
				bs++
			}
			if bs+1 < len(source) && source[bs] == '{' && source[bs+1] == '{' {
				if bs-i == 1 {
					// Single backslash escapes `{{` (or `{{{`); keep scanning after it.
					i = bs + 2
					if i < len(source) && source[i] == '{' {
						i++
					}
					continue
				}
				// Multiple backslashes: tag starts at `bs` (raw_text ends at `bs`).
				return bs
			}
			i = bs
			continue
		}
		if i+1 < len(source) && source[i] == '{' && source[i+1] == '{' {
			return i
		}
		i++
	}
	return len(source)
}

// Compile parses source into a Template matching handlebars 6.3.0 compile2
// for the subset of grammar used by tauri-cli mobile templates.
func Compile(source string) (*Template, error) {
	return CompileNamed("", source)
}

// CompileNamed parses source into a named Template.
// Follows the exact state machine of handlebars 6.3.0 src/template.rs::compile2:
//   - omitProWS is ONLY updated when an expression/block/invert/end tag is parsed;
//     never cleared by raw_text or comments.
//   - trimLineRequired is set by processStandaloneStatement and cleared ONLY by
//     raw_text or is_trailing_string; never cleared by expression/html_expression.
//   - Pure grammar.pest WHITESPACE between tags is handled by is_trailing_string.
//   - Remaining text after the last tag is appended verbatim at EOF.
func CompileNamed(name, source string) (*Template, error) {
	templateStack := []*Template{{Name: name}}
	var helperStack []*HelperTemplate

	omitProWS := false
	trimLineRequired := false
	prevEnd := 0

	pos := 0
	for pos < len(source) {
		nextTag := findNextUnescapedTag(source, pos)
		if nextTag > pos {
			chunk := source[pos:nextTag]
			if !allPestWhitespace(chunk) || nextTag == len(source) {
				// Matched Rule::raw_text (includes any leading whitespace from prevEnd).
				lineNo, colNo := lineColAt(source, pos)
				text := unescapeRaw(source, prevEnd, nextTag)
				templateStack[0].pushElement(rawStringElement(text, omitProWS, trimLineRequired), lineNo, colNo)
				// Reset standalone statement marker (NOT omitProWS).
				trimLineRequired = false
				prevEnd = nextTag
			}
			pos = nextTag
			if pos >= len(source) {
				break
			}
		}

		// We are at an unescaped `{{` at tagStart = pos.
		tagStart := pos
		lineNo, colNo := lineColAt(source, tagStart)

		// is_trailing_string check (template.rs lines 698-738) BEFORE match rule:
		// skipped if omitProWS is true (leaving trimLineRequired intact!).
		if tagStart != prevEnd && !omitProWS {
			templateStack[0].pushElement(
				rawStringElement(source[prevEnd:tagStart], false, trimLineRequired),
				lineNo,
				colNo,
			)
			trimLineRequired = false
		}

		// Reject raw blocks ({{{{ ... }}}}).
		if strings.HasPrefix(source[pos:], "{{{{") {
			return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "raw blocks are not supported"}
		}

		// Long comment: {{!-- ... --}}
		if strings.HasPrefix(source[pos:], "{{!--") {
			closeIdx := strings.Index(source[pos+5:], "--}}")
			if closeIdx < 0 {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "unclosed comment"}
			}
			tagEnd := pos + 5 + closeIdx + 4
			trimLineRequired = processStandaloneStatement(templateStack, source, tagStart, tagEnd, true, false)
			// Do NOT modify omitProWS on comments (matches template.rs).
			templateStack[0].pushElement(TemplateElement{Kind: ElemComment, Raw: source[pos+5 : pos+5+closeIdx]}, lineNo, colNo)
			prevEnd = tagEnd
			pos = tagEnd
			continue
		}

		// Short comment: {{! ... }}
		if strings.HasPrefix(source[pos:], "{{!") {
			closeIdx := strings.Index(source[pos+3:], "}}")
			if closeIdx < 0 {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "unclosed comment"}
			}
			tagEnd := pos + 3 + closeIdx + 2
			trimLineRequired = processStandaloneStatement(templateStack, source, tagStart, tagEnd, true, false)
			// Do NOT modify omitProWS on comments (matches template.rs).
			templateStack[0].pushElement(TemplateElement{Kind: ElemComment, Raw: source[pos+3 : pos+3+closeIdx]}, lineNo, colNo)
			prevEnd = tagEnd
			pos = tagEnd
			continue
		}

		// Triple-brace unescaped expression: {{{ ... }}}
		isTriple := strings.HasPrefix(source[pos:], "{{{")
		var inner string
		var tagEnd int
		if isTriple {
			closeIdx := findTagClose(source, pos+3, "}}}")
			if closeIdx < 0 {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "unclosed triple-brace expression"}
			}
			inner = source[pos+3 : closeIdx]
			tagEnd = closeIdx + 3
		} else {
			closeIdx := findTagClose(source, pos+2, "}}")
			if closeIdx < 0 {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "unclosed expression"}
			}
			inner = source[pos+2 : closeIdx]
			tagEnd = closeIdx + 2
		}

		omitPre := false
		omitPro := false
		s := inner
		if strings.HasPrefix(s, "~") {
			omitPre = true
			s = s[1:]
		}
		if strings.HasSuffix(s, "~") {
			omitPro = true
			s = s[:len(s)-1]
		}
		s = trimPestWS(s)

		// Handle `{ ... }` or `& ...` HTML expression inside double braces.
		isHTML := isTriple
		if !isTriple && strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
			isHTML = true
			s = trimPestWS(s[1 : len(s)-1])
		} else if !isTriple && strings.HasPrefix(s, "&") {
			isHTML = true
			s = trimPestWS(s[1:])
		}

		// Reject unimplemented tag forms explicitly.
		if !isHTML && (strings.HasPrefix(s, ">") || strings.HasPrefix(s, "*") || strings.HasPrefix(s, "#>") || strings.HasPrefix(s, "#*")) {
			return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "partials and decorators are not supported"}
		}

		// Block start: {{#...}}
		if !isHTML && strings.HasPrefix(s, "#") {
			exp, err := parseExpressionBody(s[1:], omitPre, omitPro, true)
			if err != nil {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: err.Error()}
			}
			if exp.BlockParam != nil {
				bn, _ := exp.Name.asName()
				if bn != "each" {
					return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "block parameters are only supported on #each"}
				}
			}
			if exp.OmitPreWS {
				removePreviousWhitespace(templateStack)
			}
			omitProWS = exp.OmitProWS
			trimLineRequired = processStandaloneStatement(templateStack, source, tagStart, tagEnd, true, false)
			indentBeforeWrite := trimLineRequired && !exp.OmitPreWS
			ht := newHelperTemplate(exp, true, indentBeforeWrite)
			helperStack = append([]*HelperTemplate{ht}, helperStack...)
			// Matches handlebars 6.3.0 src/template.rs: record mapping at helper_block_start.
			templateStack[0].Mapping = append(templateStack[0].Mapping, TemplateMapping{Line: lineNo, Col: colNo})
			templateStack = append([]*Template{{Name: name}}, templateStack...)
			prevEnd = tagEnd
			pos = tagEnd
			continue
		}

		// Block end: {{/...}}
		if !isHTML && strings.HasPrefix(s, "/") {
			if len(helperStack) == 0 {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "unexpected closing tag"}
			}
			closeName := trimPestWS(s[1:])
			if closeName == "" {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "empty closing tag"}
			}
			if omitPre {
				removePreviousWhitespace(templateStack)
			}
			omitProWS = omitPro
			trimLineRequired = processStandaloneStatement(templateStack, source, tagStart, tagEnd, true, false)

			h := helperStack[0]
			helperStack = helperStack[1:]
			openName, _ := h.Name.asName()
			if openName != closeName {
				return nil, &TemplateError{
					TemplateName: name,
					LineNo:       lineNo,
					ColumnNo:     colNo,
					Reason:       fmt.Sprintf("mismatching closed helper %q, expected %q", closeName, openName),
				}
			}
			prevT := templateStack[0]
			templateStack = templateStack[1:]
			h.revertChainAndSet(prevT)
			// Mapping was pushed at helper_block_start (matches template.rs).
			templateStack[0].Elements = append(templateStack[0].Elements, TemplateElement{Kind: ElemHelperBlock, Helper: h})
			prevEnd = tagEnd
			pos = tagEnd
			continue
		}

		// Invert tag / invert chain tag: matches grammar.pest
		//   invert_tag_item = { "else" | "^" }
		//   invert_tag = { !escape ~ "{{" ~ ~? ~ invert_tag_item ~ ~? ~ "}}" }
		//   invert_chain_tag = { !escape ~ "{{" ~ ~? ~ invert_tag_item ~ exp_line ~ ~? ~ "}}" }
		// Note: grammar.pest has NO word-boundary check after "else", so `{{elsewhere}}`
		// parses as invert_chain_tag with helper name `where`.
		if !isHTML && (strings.HasPrefix(s, "else") || strings.HasPrefix(s, "^")) {
			prefixLen := 1
			if strings.HasPrefix(s, "else") {
				prefixLen = 4
			}
			rest := strings.TrimSpace(s[prefixLen:])
			if len(helperStack) == 0 {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "unexpected else tag"}
			}
			h := helperStack[0]
			if h.seenElse {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "duplicate else tag in block"}
			}

			if omitPre {
				removePreviousWhitespace(templateStack)
			}
			omitProWS = omitPro
			trimLineRequired = processStandaloneStatement(templateStack, source, tagStart, tagEnd, true, false)
			indentBeforeWrite := trimLineRequired && !omitPre

			t := templateStack[0]
			templateStack = templateStack[1:]

			if rest == "" {
				h.seenElse = true
				h.setChainTemplate(t)
				templateStack = append([]*Template{{Name: name}}, templateStack...)
			} else {
				exp, err := parseExpressionBody(rest, omitPre, omitPro, true)
				if err != nil {
					return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: err.Error()}
				}
				if exp.BlockParam != nil {
					return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "block parameters are only supported on #each"}
				}
				h.Chain = true
				h.setChainTemplate(t)
				h.insertInverseNode(newChainHelperTemplate(exp, true, indentBeforeWrite))
				templateStack = append([]*Template{{Name: name}}, templateStack...)
			}
			prevEnd = tagEnd
			pos = tagEnd
			continue
		}

		// Regular expression or unescaped HTML expression.
		exp, err := parseExpressionBody(s, omitPre, omitPro, false)
		if err != nil {
			return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: err.Error()}
		}
		if isHTML && !isTriple && strings.HasPrefix(trimPestWS(strings.TrimPrefix(strings.TrimSuffix(inner, "~"), "~")), "&") && (len(exp.Params) > 0 || len(exp.Hash) > 0) {
			return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "amp expression does not accept arguments"}
		}
		if exp.OmitPreWS {
			removePreviousWhitespace(templateStack)
		}
		omitProWS = exp.OmitProWS
		// Do NOT reset trimLineRequired here (matches template.rs lines 875-895).
		ht := newHelperTemplate(exp, false, false)
		kind := ElemExpression
		if isHTML {
			kind = ElemHTMLExpression
		}
		templateStack[0].pushElement(TemplateElement{Kind: kind, Helper: ht}, lineNo, colNo)
		prevEnd = tagEnd
		pos = tagEnd
	}

	// Trailing text after the last tag is pushed verbatim (template.rs lines 1031-1039).
	if prevEnd < len(source) {
		lineNo, colNo := lineColAt(source, prevEnd)
		templateStack[0].pushElement(TemplateElement{Kind: ElemRawString, Raw: source[prevEnd:]}, lineNo, colNo)
	}
	if len(helperStack) > 0 {
		openName, _ := helperStack[0].Name.asName()
		return nil, &TemplateError{TemplateName: name, Reason: fmt.Sprintf("unclosed block helper %q", openName)}
	}
	return templateStack[0], nil
}

func findTagClose(source string, start int, closeSeq string) int {
	inSingle := false
	inDouble := false
	escaped := false
	for i := start; i <= len(source)-len(closeSeq); i++ {
		c := source[i]
		if escaped {
			escaped = false
			continue
		}
		if (inSingle || inDouble) && c == '\\' {
			escaped = true
			continue
		}
		if !inDouble && c == '\'' {
			inSingle = !inSingle
			continue
		}
		if !inSingle && c == '"' {
			inDouble = !inDouble
			continue
		}
		if !inSingle && !inDouble && source[i:i+len(closeSeq)] == closeSeq {
			return i
		}
	}
	return -1
}

func parseExpressionBody(s string, omitPre, omitPro, allowBlockParam bool) (ExpressionSpec, error) {
	s = trimPestWS(s)
	if s == "" {
		return ExpressionSpec{}, fmt.Errorf("empty expression")
	}
	if s[0] == '(' {
		return ExpressionSpec{}, fmt.Errorf("subexpressions are not supported")
	}
	spec := ExpressionSpec{
		Hash:      make(map[string]Parameter),
		OmitPreWS: omitPre,
		OmitProWS: omitPro,
	}

	namePath, n, ok := parsePathPrefix(s)
	if !ok {
		return ExpressionSpec{}, fmt.Errorf("invalid expression name in %q", s)
	}
	rawName := s[:n]
	s = trimPestWS(s[n:])
	if s == "" {
		// Name-only expression (could be helper or path).
		spec.Name = Parameter{Kind: ParamPath, Path: newPath(rawName, namePath)}
		return spec, nil
	}
	spec.Name = Parameter{Kind: ParamName, Name: rawName}

	for s != "" {
		// Block param: `as |v|` or `as |v k|`
		if strings.HasPrefix(s, "as") && len(s) > 2 && isPestWhitespace(s[2]) {
			if !allowBlockParam {
				return ExpressionSpec{}, fmt.Errorf("block parameters are only allowed on block helpers")
			}
			rest := trimPestWS(s[2:])
			if !strings.HasPrefix(rest, "|") {
				return ExpressionSpec{}, fmt.Errorf("expected '|' after 'as'")
			}
			end := strings.IndexByte(rest[1:], '|')
			if end < 0 {
				return ExpressionSpec{}, fmt.Errorf("unclosed block param")
			}
			fields := strings.Fields(rest[1 : 1+end])
			if len(fields) == 1 {
				spec.BlockParam = &BlockParam{First: fields[0]}
			} else if len(fields) == 2 {
				spec.BlockParam = &BlockParam{IsPair: true, First: fields[0], Second: fields[1]}
			} else {
				return ExpressionSpec{}, fmt.Errorf("invalid block param %q", rest[1:1+end])
			}
			s = trimPestWS(rest[1+end+1:])
			if rest[1+end+1:] != "" && !isPestWhitespace(rest[1+end+1]) {
				return ExpressionSpec{}, fmt.Errorf("unexpected trailing token after block param")
			}
			continue
		}

		// Reject subexpressions as parameters.
		if s[0] == '(' {
			return ExpressionSpec{}, fmt.Errorf("subexpressions are not supported")
		}

		// Check for hash parameter: `ident=value`.
		if key, rest, isHash := tryParseHashKey(s); isHash {
			val, rem, err := parseParamValue(rest)
			if err != nil {
				return ExpressionSpec{}, err
			}
			spec.Hash[key] = val
			s = trimPestWS(rem)
			continue
		}

		val, rem, err := parseParamValue(s)
		if err != nil {
			return ExpressionSpec{}, err
		}
		spec.Params = append(spec.Params, val)
		s = trimPestWS(rem)
	}

	return spec, nil
}

func tryParseHashKey(s string) (string, string, bool) {
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !isSymbolChar(r) {
			break
		}
		i += size
	}
	if i == 0 {
		return "", "", false
	}
	j := i
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		j++
	}
	if j < len(s) && s[j] == '=' {
		return s[:i], trimPestWS(s[j+1:]), true
	}
	return "", "", false
}

// parseLiteral parses a grammar.pest `literal` (string, array, number, null, bool).
// Object literals are explicitly rejected with an error.
func parseLiteral(s string) (Value, string, bool, error) {
	s = trimPestWS(s)
	if s == "" {
		return nil, "", false, fmt.Errorf("expected literal")
	}
	// Object literal (not implemented -> explicit error).
	if s[0] == '{' {
		return nil, "", false, fmt.Errorf("object literals are not supported")
	}
	// Array literal: `[` literal? (`,` literal)* `]`
	if s[0] == '[' {
		rest := trimPestWS(s[1:])
		arr := ArrayValue{}
		if strings.HasPrefix(rest, "]") {
			return arr, rest[1:], true, nil
		}
		for {
			elem, rem, ok, err := parseLiteral(rest)
			if err != nil {
				return nil, "", false, err
			}
			if !ok {
				return nil, "", false, fmt.Errorf("invalid array literal element in %q", rest)
			}
			arr = append(arr, elem)
			rest = trimPestWS(rem)
			if strings.HasPrefix(rest, ",") {
				rest = trimPestWS(rest[1:])
				continue
			}
			if strings.HasPrefix(rest, "]") {
				return arr, rest[1:], true, nil
			}
			return nil, "", false, fmt.Errorf("expected ',' or ']' in array literal")
		}
	}
	// String literal
	if s[0] == '"' || s[0] == '\'' {
		quote := s[0]
		var buf strings.Builder
		i := 1
		for i < len(s) {
			c := s[i]
			if c == '\\' && i+1 < len(s) {
				i++
				switch s[i] {
				case '"', '\'', '\\', '/':
					buf.WriteByte(s[i])
				case 'b':
					buf.WriteByte('\b')
				case 'f':
					buf.WriteByte('\f')
				case 'n':
					buf.WriteByte('\n')
				case 'r':
					buf.WriteByte('\r')
				case 't':
					buf.WriteByte('\t')
				case 'u':
					if i+4 < len(s) {
						cp, err := strconv.ParseUint(s[i+1:i+5], 16, 32)
						if err != nil {
							return nil, "", false, fmt.Errorf("invalid unicode escape")
						}
						buf.WriteRune(rune(cp))
						i += 4
					} else {
						return nil, "", false, fmt.Errorf("truncated unicode escape")
					}
				default:
					buf.WriteByte(s[i])
				}
				i++
				continue
			}
			if c == quote {
				return StringValue(buf.String()), s[i+1:], true, nil
			}
			buf.WriteByte(c)
			i++
		}
		return nil, "", false, fmt.Errorf("unterminated string literal")
	}

	// null / true / false literals
	for _, kw := range []string{"null", "true", "false"} {
		if strings.HasPrefix(s, kw) {
			if len(s) == len(kw) {
				return keywordLiteralValue(kw), "", true, nil
			}
			r, _ := utf8.DecodeRuneInString(s[len(kw):])
			if !isSymbolChar(r) {
				return keywordLiteralValue(kw), s[len(kw):], true, nil
			}
		}
	}

	// Number literal
	if (s[0] == '-' && len(s) > 1 && s[1] >= '0' && s[1] <= '9') || (s[0] >= '0' && s[0] <= '9') {
		i := 0
		if s[i] == '-' {
			i++
		}
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i < len(s) && s[i] == '.' {
			i++
			for i < len(s) && s[i] >= '0' && s[i] <= '9' {
				i++
			}
		}
		if i < len(s) && s[i] == 'E' {
			i++
			if i < len(s) && s[i] == '-' {
				i++
			}
			for i < len(s) && s[i] >= '0' && s[i] <= '9' {
				i++
			}
		}
		endOK := i == len(s)
		if !endOK {
			r, _ := utf8.DecodeRuneInString(s[i:])
			endOK = !isSymbolChar(r)
		}
		if endOK {
			raw := s[:i]
			f, _ := strconv.ParseFloat(raw, 64)
			return NumberValue{Raw: raw, F64: f}, s[i:], true, nil
		}
	}

	return nil, s, false, nil
}

func parseParamValue(s string) (Parameter, string, error) {
	s = trimPestWS(s)
	if s == "" {
		return Parameter{}, "", fmt.Errorf("expected parameter")
	}
	if s[0] == '(' {
		return Parameter{}, "", fmt.Errorf("subexpressions are not supported")
	}
	// Reject bare reserved keywords `as` / `else` as parameters (grammar.pest helper_parameter).
	for _, kw := range []string{"as", "else"} {
		if strings.HasPrefix(s, kw) {
			if len(s) == len(kw) {
				return Parameter{}, "", fmt.Errorf("reserved keyword %q cannot be used as parameter", kw)
			}
			r, _ := utf8.DecodeRuneInString(s[len(kw):])
			if !isSymbolChar(r) {
				return Parameter{}, "", fmt.Errorf("reserved keyword %q cannot be used as parameter", kw)
			}
		}
	}
	if s[0] == '[' {
		// Disambiguate array literal `[...]` vs bracketed path segment `[key]`.
		if val, rem, ok, err := parseLiteral(s); err == nil && ok {
			return Parameter{Kind: ParamLiteral, Literal: val}, rem, nil
		}
		segs, n, ok := parsePathPrefix(s)
		if !ok {
			return Parameter{}, "", fmt.Errorf("invalid array literal or path %q", s)
		}
		return Parameter{Kind: ParamPath, Path: newPath(s[:n], segs)}, s[n:], nil
	}
	if val, rem, ok, err := parseLiteral(s); err != nil {
		return Parameter{}, "", err
	} else if ok {
		return Parameter{Kind: ParamLiteral, Literal: val}, rem, nil
	}
	// Path reference
	segs, n, ok := parsePathPrefix(s)
	if !ok {
		return Parameter{}, "", fmt.Errorf("invalid parameter %q", s)
	}
	return Parameter{Kind: ParamPath, Path: newPath(s[:n], segs)}, s[n:], nil
}

func keywordLiteralValue(kw string) Value {
	switch kw {
	case "null":
		return NullValue{}
	case "true":
		return BoolValue(true)
	default:
		return BoolValue(false)
	}
}
