// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/template.rs (subset used by mobile templates).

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

// Compile parses source into a Template matching handlebars 6.3.0 compile2
// for the subset of grammar used by tauri-cli mobile templates.
func Compile(source string) (*Template, error) {
	return CompileNamed("", source)
}

// CompileNamed parses source into a named Template.
func CompileNamed(name, source string) (*Template, error) {
	templateStack := []*Template{{Name: name}}
	var helperStack []*HelperTemplate

	omitProWS := false
	trimLineRequired := false
	var rawBuf strings.Builder
	rawStart := 0

	flushRaw := func(end int) {
		if rawBuf.Len() == 0 && rawStart == end {
			return
		}
		text := rawBuf.String()
		rawBuf.Reset()
		if text != "" {
			lineNo, colNo := lineColAt(source, rawStart)
			templateStack[0].pushElement(rawStringElement(text, omitProWS, trimLineRequired), lineNo, colNo)
			trimLineRequired = false
			omitProWS = false
		}
		rawStart = end
	}

	pos := 0
	for pos < len(source) {
		// Handle backslash escape before `{{` (matches grammar.pest `escape`).
		if source[pos] == '\\' {
			// Count consecutive backslashes.
			bs := pos
			for bs < len(source) && source[bs] == '\\' {
				bs++
			}
			if bs+1 < len(source) && source[bs] == '{' && source[bs+1] == '{' {
				if rawBuf.Len() == 0 {
					rawStart = pos
				}
				if bs-pos == 1 {
					// Single backslash escapes `{{` (or `{{{`).
					rawBuf.WriteString("{{")
					pos = bs + 2
					if pos < len(source) && source[pos] == '{' {
						rawBuf.WriteByte('{')
						pos++
					}
					continue
				}
				// Multiple backslashes: drop one backslash and leave remaining literal,
				// letting the following `{{` be parsed as a tag.
				rawBuf.WriteString(source[pos+1 : bs])
				pos = bs
				continue
			}
		}

		if pos+1 >= len(source) || source[pos] != '{' || source[pos+1] != '{' {
			if rawBuf.Len() == 0 {
				rawStart = pos
			}
			rawBuf.WriteByte(source[pos])
			pos++
			continue
		}

		// We are at `{{`.
		flushRaw(pos)
		tagStart := pos
		lineNo, colNo := lineColAt(source, tagStart)

		// Long comment: {{!-- ... --}}
		if strings.HasPrefix(source[pos:], "{{!--") {
			closeIdx := strings.Index(source[pos+5:], "--}}")
			if closeIdx < 0 {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "unclosed comment"}
			}
			tagEnd := pos + 5 + closeIdx + 4
			trimLineRequired = processStandaloneStatement(templateStack, source, tagStart, tagEnd, true, false)
			omitProWS = false
			templateStack[0].pushElement(TemplateElement{Kind: ElemComment, Raw: source[pos+5 : pos+5+closeIdx]}, lineNo, colNo)
			pos = tagEnd
			rawStart = pos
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
			omitProWS = false
			templateStack[0].pushElement(TemplateElement{Kind: ElemComment, Raw: source[pos+3 : pos+3+closeIdx]}, lineNo, colNo)
			pos = tagEnd
			rawStart = pos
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
		s = strings.TrimSpace(s)

		if omitPre {
			removePreviousWhitespace(templateStack)
		}

		// Handle `{ ... }` inside double braces: `{{ {expr} }}` / `{{{expr}}}`
		isHTML := isTriple
		if !isTriple && strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
			isHTML = true
			s = strings.TrimSpace(s[1 : len(s)-1])
		} else if !isTriple && strings.HasPrefix(s, "&") {
			isHTML = true
			s = strings.TrimSpace(s[1:])
		}

		// Block start: {{#...}}
		if !isHTML && strings.HasPrefix(s, "#") {
			exp, err := parseExpressionBody(s[1:], omitPre, omitPro)
			if err != nil {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: err.Error()}
			}
			omitProWS = exp.OmitProWS
			trimLineRequired = processStandaloneStatement(templateStack, source, tagStart, tagEnd, true, false)
			indentBeforeWrite := trimLineRequired && !exp.OmitPreWS
			ht := newHelperTemplate(exp, true, indentBeforeWrite)
			helperStack = append([]*HelperTemplate{ht}, helperStack...)
			templateStack = append([]*Template{{Name: name}}, templateStack...)
			pos = tagEnd
			rawStart = pos
			continue
		}

		// Block end: {{/...}}
		if !isHTML && strings.HasPrefix(s, "/") {
			if len(helperStack) == 0 {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "unexpected closing tag"}
			}
			closeName := strings.TrimSpace(s[1:])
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
			templateStack[0].pushElement(TemplateElement{Kind: ElemHelperBlock, Helper: h}, lineNo, colNo)
			pos = tagEnd
			rawStart = pos
			continue
		}

		// Invert / else / else-if: {{else}}, {{^}}, {{else if ...}}
		if !isHTML && (s == "else" || s == "^" || strings.HasPrefix(s, "else ") || strings.HasPrefix(s, "else\t") || strings.HasPrefix(s, "^ ") || strings.HasPrefix(s, "^\t")) {
			if len(helperStack) == 0 {
				return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: "unexpected else tag"}
			}
			var rest string
			if strings.HasPrefix(s, "else") {
				rest = strings.TrimSpace(s[4:])
			} else {
				rest = strings.TrimSpace(s[1:])
			}
			omitProWS = omitPro
			trimLineRequired = processStandaloneStatement(templateStack, source, tagStart, tagEnd, true, false)
			indentBeforeWrite := trimLineRequired && !omitPre

			t := templateStack[0]
			templateStack = templateStack[1:]
			h := helperStack[0]

			if rest == "" {
				h.setChainTemplate(t)
				templateStack = append([]*Template{{Name: name}}, templateStack...)
			} else {
				exp, err := parseExpressionBody(rest, omitPre, omitPro)
				if err != nil {
					return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: err.Error()}
				}
				h.Chain = true
				h.setChainTemplate(t)
				h.insertInverseNode(newChainHelperTemplate(exp, true, indentBeforeWrite))
				templateStack = append([]*Template{{Name: name}}, templateStack...)
			}
			pos = tagEnd
			rawStart = pos
			continue
		}

		// Regular expression or unescaped HTML expression.
		exp, err := parseExpressionBody(s, omitPre, omitPro)
		if err != nil {
			return nil, &TemplateError{TemplateName: name, LineNo: lineNo, ColumnNo: colNo, Reason: err.Error()}
		}
		omitProWS = exp.OmitProWS
		trimLineRequired = false
		ht := newHelperTemplate(exp, false, false)
		kind := ElemExpression
		if isHTML {
			kind = ElemHTMLExpression
		}
		templateStack[0].pushElement(TemplateElement{Kind: kind, Helper: ht}, lineNo, colNo)
		pos = tagEnd
		rawStart = pos
	}

	flushRaw(len(source))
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

func parseExpressionBody(s string, omitPre, omitPro bool) (ExpressionSpec, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return ExpressionSpec{}, fmt.Errorf("empty expression")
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
	s = strings.TrimSpace(s[n:])
	if s == "" {
		// Name-only expression (could be helper or path).
		spec.Name = Parameter{Kind: ParamPath, Path: newPath(rawName, namePath)}
		return spec, nil
	}
	spec.Name = Parameter{Kind: ParamName, Name: rawName}

	for s != "" {
		// Block param: `as |v|` or `as |v k|`
		if strings.HasPrefix(s, "as") && len(s) > 2 && unicode.IsSpace(rune(s[2])) {
			rest := strings.TrimSpace(s[2:])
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
			s = strings.TrimSpace(rest[1+end+1:])
			continue
		}

		// Check for hash parameter: `ident=value`.
		if key, rest, isHash := tryParseHashKey(s); isHash {
			val, rem, err := parseParamValue(rest)
			if err != nil {
				return ExpressionSpec{}, err
			}
			spec.Hash[key] = val
			s = strings.TrimSpace(rem)
			continue
		}

		val, rem, err := parseParamValue(s)
		if err != nil {
			return ExpressionSpec{}, err
		}
		spec.Params = append(spec.Params, val)
		s = strings.TrimSpace(rem)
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
		return s[:i], strings.TrimSpace(s[j+1:]), true
	}
	return "", "", false
}

func parseParamValue(s string) (Parameter, string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Parameter{}, "", fmt.Errorf("expected parameter")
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
				default:
					buf.WriteByte(s[i])
				}
				i++
				continue
			}
			if c == quote {
				return Parameter{Kind: ParamLiteral, Literal: StringValue(buf.String())}, s[i+1:], nil
			}
			buf.WriteByte(c)
			i++
		}
		return Parameter{}, "", fmt.Errorf("unterminated string literal")
	}

	// null / true / false literals
	for _, kw := range []string{"null", "true", "false"} {
		if strings.HasPrefix(s, kw) {
			if len(s) == len(kw) {
				return keywordParam(kw), "", nil
			}
			r, _ := utf8.DecodeRuneInString(s[len(kw):])
			if !isSymbolChar(r) {
				return keywordParam(kw), s[len(kw):], nil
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
			return Parameter{Kind: ParamLiteral, Literal: NumberValue{Raw: raw, F64: f}}, s[i:], nil
		}
	}

	// Path reference
	segs, n, ok := parsePathPrefix(s)
	if !ok {
		return Parameter{}, "", fmt.Errorf("invalid parameter %q", s)
	}
	return Parameter{Kind: ParamPath, Path: newPath(s[:n], segs)}, s[n:], nil
}

func keywordParam(kw string) Parameter {
	switch kw {
	case "null":
		return Parameter{Kind: ParamLiteral, Literal: NullValue{}}
	case "true":
		return Parameter{Kind: ParamLiteral, Literal: BoolValue(true)}
	default:
		return Parameter{Kind: ParamLiteral, Literal: BoolValue(false)}
	}
}
