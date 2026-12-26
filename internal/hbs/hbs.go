// Package hbs renders Handlebars templates the way tauri-bundler's handlebars (Rust)
// instance does, so templates written for tauri-bundler (custom .desktop entries, NSIS
// installer scripts, WiX sources) render the same under gouri.
//
// Supported: {{path}} and {{{path}}} (with a configurable escape function), comments,
// \{{ escapes, ~ whitespace control, standalone-line removal, paths with this, ., ../,
// @root, @key, @index, @first, @last, a.b and a.[seg], string, number, boolean and null
// literals, subexpressions, hash arguments, block parameters (as |a b|), {{else}} and
// {{else if ...}} chains, {{^}}, and the built-in helpers if, unless, each, with and
// lookup. Missing values render as empty, like handlebars' non-strict mode; an unknown
// helper or malformed template is an error.
package hbs

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// Helper is a custom helper: params are the evaluated positional arguments, hash the
// named ones. Its result is rendered (and escaped in a double-stash) like a value.
type Helper func(params []any, hash map[string]any) (any, error)

// SafeString is helper output a double-stash writes without escaping, like a
// handlebars-rust helper writing to its output or a Handlebars.js SafeString. Used as a
// subexpression argument it is an ordinary string.
type SafeString string

// Template is a parsed template.
type Template struct {
	root    []node
	helpers map[string]Helper
	escape  func(string) string
}

// Option configures a Template.
type Option func(*Template)

// WithHelper registers a custom helper.
func WithHelper(name string, h Helper) Option {
	return func(t *Template) { t.helpers[name] = h }
}

// WithEscape sets the function applied to {{double-stash}} output; the default leaves
// it unchanged (tauri-bundler's desktop templates use no_escape).
func WithEscape(f func(string) string) Option {
	return func(t *Template) { t.escape = f }
}

// Parse parses src.
func Parse(src string, opts ...Option) (*Template, error) {
	t := &Template{helpers: map[string]Helper{}, escape: func(s string) string { return s }}
	for _, o := range opts {
		o(t)
	}
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	nodes, end, err := p.parseUntil()
	if err != nil {
		return nil, err
	}
	if end != nil {
		return nil, fmt.Errorf("unexpected {{%s}}", end.raw)
	}
	t.root = nodes
	return t, nil
}

// Render renders the template with data, which is first normalized through JSON so
// structs, maps and slices behave like serde_json values.
func (t *Template) Render(data any) (string, error) {
	v, err := normalize(data)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	f := &frame{this: v}
	f.root = f
	if err := t.renderNodes(&b, t.root, f); err != nil {
		return "", err
	}
	return b.String(), nil
}

// Render parses and renders src in one step.
func Render(src string, data any, opts ...Option) (string, error) {
	t, err := Parse(src, opts...)
	if err != nil {
		return "", err
	}
	return t.Render(data)
}

func normalize(data any) (any, error) {
	if data == nil {
		return nil, nil
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// ---- lexer ----

type tokKind int

const (
	tokText        tokKind = iota
	tokVar                 // {{x}} or {{{x}}}
	tokOpen                // {{#x}}
	tokInverseOpen         // {{^x}}
	tokClose               // {{/x}}
	tokElse                // {{else ...}} or {{^}}
	tokComment
)

type token struct {
	kind       tokKind
	text       string // literal text for tokText
	body       string // tag body without sigils and ~
	raw        string // tag as written, for errors
	triple     bool
	stripLeft  bool
	stripRight bool
}

func lex(src string) ([]token, error) {
	var toks []token
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			toks = append(toks, token{kind: tokText, text: text.String()})
			text.Reset()
		}
	}
	for len(src) > 0 {
		i := strings.Index(src, "{{")
		if i < 0 {
			text.WriteString(src)
			break
		}
		// \{{ is a literal mustache; \\{{ is a literal backslash and a real mustache.
		if i > 0 && src[i-1] == '\\' && !(i > 1 && src[i-2] == '\\') {
			text.WriteString(src[:i-1])
			end := strings.Index(src[i:], "}}")
			if end < 0 {
				text.WriteString(src[i:])
				break
			}
			text.WriteString(src[i : i+end+2])
			src = src[i+end+2:]
			continue
		}
		if i > 1 && src[i-1] == '\\' && src[i-2] == '\\' {
			text.WriteString(src[:i-1])
		} else {
			text.WriteString(src[:i])
		}
		rest := src[i:]
		var tagLen int
		var inner string
		triple := false
		switch {
		case strings.HasPrefix(rest, "{{!--"):
			end := strings.Index(rest, "--}}")
			if end < 0 {
				return nil, errors.New("unclosed {{!-- comment")
			}
			inner, tagLen = rest[2:end+2], end+4
		case strings.HasPrefix(rest, "{{{") || strings.HasPrefix(rest, "{{~{"):
			end := strings.Index(rest, "}}}")
			if end < 0 {
				return nil, fmt.Errorf("unclosed %q", clip(rest))
			}
			inner, tagLen, triple = rest[2:end+1], end+3, true
		default:
			end := strings.Index(rest, "}}")
			if end < 0 {
				return nil, fmt.Errorf("unclosed %q", clip(rest))
			}
			inner, tagLen = rest[2:end], end+2
		}
		raw := rest[:tagLen]
		src = rest[tagLen:]
		flush()
		t := token{raw: strings.TrimSuffix(strings.TrimPrefix(raw, "{{"), "}}"), triple: triple}
		if strings.HasPrefix(inner, "~") {
			t.stripLeft = true
			inner = inner[1:]
		}
		if strings.HasSuffix(inner, "~") {
			t.stripRight = true
			inner = inner[:len(inner)-1]
		}
		if triple {
			// inner is "{x}" or "{x}~" (the ~ of "}}}~" is not valid handlebars).
			if !strings.HasPrefix(inner, "{") || !strings.HasSuffix(inner, "}") {
				return nil, fmt.Errorf("malformed triple-stash {{%s}}", t.raw)
			}
			inner = inner[1 : len(inner)-1]
			if strings.HasSuffix(inner, "~") {
				t.stripRight = true
				inner = inner[:len(inner)-1]
			}
		}
		inner = strings.TrimSpace(inner)
		switch {
		case triple:
			t.kind, t.body = tokVar, inner
		case strings.HasPrefix(inner, "!"):
			t.kind = tokComment
		case strings.HasPrefix(inner, "#"):
			t.kind, t.body = tokOpen, strings.TrimSpace(strings.TrimPrefix(inner[1:], "*"))
		case inner == "^":
			t.kind = tokElse
		case strings.HasPrefix(inner, "^"):
			t.kind, t.body = tokInverseOpen, strings.TrimSpace(inner[1:])
		case strings.HasPrefix(inner, "/"):
			t.kind, t.body = tokClose, strings.TrimSpace(inner[1:])
		case inner == "else" || strings.HasPrefix(inner, "else "):
			t.kind, t.body = tokElse, strings.TrimSpace(strings.TrimPrefix(inner, "else"))
		case strings.HasPrefix(inner, ">"):
			return nil, fmt.Errorf("partials are not supported: {{%s}}", t.raw)
		case strings.HasPrefix(inner, "&"):
			t.kind, t.body, t.triple = tokVar, strings.TrimSpace(inner[1:]), true
		default:
			t.kind, t.body = tokVar, inner
		}
		toks = append(toks, t)
	}
	flush()
	applyWhitespaceControl(toks)
	return toks, nil
}

func clip(s string) string {
	if len(s) > 24 {
		return s[:24] + "..."
	}
	return s
}

// applyWhitespaceControl applies ~ stripping and handlebars' standalone rule.
func applyWhitespaceControl(toks []token) {
	standalone := make([]bool, len(toks))
	for k, t := range toks {
		switch t.kind {
		case tokOpen, tokInverseOpen, tokClose, tokElse, tokComment:
		default:
			continue
		}
		prevOK := k == 0
		if k > 0 && toks[k-1].kind == tokText {
			prev := toks[k-1].text
			line := prev[strings.LastIndex(prev, "\n")+1:]
			prevOK = strings.TrimLeft(line, " \t") == "" && (strings.Contains(prev, "\n") || k == 1)
		}
		nextOK := k == len(toks)-1
		if k+1 < len(toks) && toks[k+1].kind == tokText {
			next := toks[k+1].text
			if nl := strings.Index(next, "\n"); nl >= 0 {
				nextOK = strings.TrimRight(strings.TrimSuffix(next[:nl], "\r"), " \t") == ""
			} else {
				nextOK = k+2 == len(toks) && strings.TrimSpace(next) == ""
			}
		}
		standalone[k] = prevOK && nextOK
	}
	for k, t := range toks {
		if standalone[k] {
			if k > 0 && toks[k-1].kind == tokText {
				prev := toks[k-1].text
				toks[k-1].text = prev[:strings.LastIndex(prev, "\n")+1]
			}
			if k+1 < len(toks) && toks[k+1].kind == tokText {
				next := toks[k+1].text
				if nl := strings.Index(next, "\n"); nl >= 0 {
					toks[k+1].text = next[nl+1:]
				} else {
					toks[k+1].text = ""
				}
			}
		}
		if t.stripLeft && k > 0 && toks[k-1].kind == tokText {
			toks[k-1].text = strings.TrimRight(toks[k-1].text, " \t\r\n")
		}
		if t.stripRight && k+1 < len(toks) && toks[k+1].kind == tokText {
			toks[k+1].text = strings.TrimLeft(toks[k+1].text, " \t\r\n")
		}
	}
}

// ---- parser ----

type exprKind int

const (
	exprPath exprKind = iota
	exprLiteral
	exprCall // helper call or subexpression
)

type expr struct {
	kind   exprKind
	path   []string // path segments; may start with "@", ".." or "this"
	data   bool     // @-variable
	parent int      // number of ../
	lit    any
	name   string // helper name for exprCall
	params []*expr
	hash   map[string]*expr
}

type node struct {
	text      string
	isText    bool
	expr      *expr // variable or block call
	triple    bool
	block     bool
	inverted  bool // {{^x}}
	blockArgs []string
	body      []node
	inverse   []node
}

type parser struct {
	toks []token
	pos  int
}

// parseUntil parses nodes until a close or else token, which it returns (nil at EOF).
func (p *parser) parseUntil() ([]node, *token, error) {
	var out []node
	for p.pos < len(p.toks) {
		t := p.toks[p.pos]
		p.pos++
		switch t.kind {
		case tokText:
			if t.text != "" {
				out = append(out, node{isText: true, text: t.text})
			}
		case tokComment:
		case tokVar:
			e, err := parseExpr(t.body)
			if err != nil {
				return nil, nil, fmt.Errorf("{{%s}}: %w", t.raw, err)
			}
			out = append(out, node{expr: e, triple: t.triple})
		case tokOpen, tokInverseOpen:
			n, err := p.parseBlock(t)
			if err != nil {
				return nil, nil, err
			}
			out = append(out, n)
		case tokClose, tokElse:
			tt := t
			return out, &tt, nil
		}
	}
	return out, nil, nil
}

func (p *parser) parseBlock(open token) (node, error) {
	body, args, err := splitBlockParams(open.body)
	if err != nil {
		return node{}, fmt.Errorf("{{%s}}: %w", open.raw, err)
	}
	e, err := parseExpr(body)
	if err != nil {
		return node{}, fmt.Errorf("{{%s}}: %w", open.raw, err)
	}
	n := node{block: true, expr: e, blockArgs: args, inverted: open.kind == tokInverseOpen}
	name := blockName(e)
	nodes, end, err := p.parseUntil()
	if err != nil {
		return node{}, err
	}
	n.body = nodes
	for end != nil && end.kind == tokElse {
		if end.body == "" {
			inv, e2, err := p.parseUntil()
			if err != nil {
				return node{}, err
			}
			n.inverse, end = inv, e2
			if end != nil && end.kind == tokElse {
				return node{}, fmt.Errorf("{{else}} after {{else}} in {{#%s}}", name)
			}
			break
		}
		// {{else if x}}: a nested block that shares this block's close tag.
		chained := token{kind: tokOpen, body: end.body, raw: end.raw}
		inner, err := p.parseChained(chained, name)
		if err != nil {
			return node{}, err
		}
		n.inverse = []node{inner}
		end = &token{kind: tokClose, body: name}
	}
	if end == nil {
		return node{}, fmt.Errorf("{{#%s}} is not closed", name)
	}
	if end.body != name {
		return node{}, fmt.Errorf("{{/%s}} does not close {{#%s}}", end.body, name)
	}
	return n, nil
}

// parseChained parses an {{else helper ...}} section up to the outer block's close tag.
func (p *parser) parseChained(open token, outer string) (node, error) {
	body, args, err := splitBlockParams(open.body)
	if err != nil {
		return node{}, err
	}
	e, err := parseExpr(body)
	if err != nil {
		return node{}, fmt.Errorf("{{%s}}: %w", open.raw, err)
	}
	n := node{block: true, expr: e, blockArgs: args}
	nodes, end, err := p.parseUntil()
	if err != nil {
		return node{}, err
	}
	n.body = nodes
	if end != nil && end.kind == tokElse {
		if end.body == "" {
			inv, e2, err := p.parseUntil()
			if err != nil {
				return node{}, err
			}
			n.inverse = inv
			end = e2
		} else {
			inner, err := p.parseChained(token{kind: tokOpen, body: end.body, raw: end.raw}, outer)
			if err != nil {
				return node{}, err
			}
			n.inverse = []node{inner}
			return n, nil
		}
	}
	if end == nil || end.kind != tokClose || end.body != outer {
		return node{}, fmt.Errorf("{{#%s}} is not closed", outer)
	}
	return n, nil // the outer block's close tag is consumed here
}

func blockName(e *expr) string {
	if e.kind == exprCall {
		return e.name
	}
	return strings.Join(e.path, ".")
}

func splitBlockParams(body string) (string, []string, error) {
	i := strings.Index(body, " as |")
	if i < 0 {
		return body, nil, nil
	}
	rest := body[i+5:]
	j := strings.Index(rest, "|")
	if j < 0 || strings.TrimSpace(rest[j+1:]) != "" {
		return "", nil, errors.New("malformed block parameters")
	}
	return body[:i], strings.Fields(rest[:j]), nil
}

// parseExpr parses "name arg1 arg2 k=v" or a single path/literal.
func parseExpr(s string) (*expr, error) {
	items, err := splitArgs(s)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("empty expression")
	}
	head, err := parseValue(items[0])
	if err != nil {
		return nil, err
	}
	if len(items) == 1 && head.kind != exprCall {
		if head.kind == exprPath && len(head.path) == 1 && !head.data && head.parent == 0 {
			// A lone identifier may be a helper without arguments; decided at render time.
			return &expr{kind: exprPath, path: head.path, name: head.path[0]}, nil
		}
		return head, nil
	}
	if head.kind != exprPath || len(head.path) != 1 || head.data || head.parent != 0 {
		return nil, fmt.Errorf("%q is not a helper name", items[0])
	}
	call := &expr{kind: exprCall, name: head.path[0], hash: map[string]*expr{}}
	for _, it := range items[1:] {
		if k, v, ok := splitHash(it); ok {
			ve, err := parseValue(v)
			if err != nil {
				return nil, err
			}
			call.hash[k] = ve
			continue
		}
		ve, err := parseValue(it)
		if err != nil {
			return nil, err
		}
		call.params = append(call.params, ve)
	}
	return call, nil
}

func splitHash(s string) (string, string, bool) {
	if strings.HasPrefix(s, "(") || strings.HasPrefix(s, `"`) || strings.HasPrefix(s, "'") {
		return "", "", false
	}
	i := strings.Index(s, "=")
	if i <= 0 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

// splitArgs splits on whitespace outside quotes, brackets and parentheses.
func splitArgs(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	depth := 0
	var quote byte
	bracket := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			cur.WriteByte(c)
			if c == '\\' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			} else if c == quote {
				quote = 0
			}
		case bracket:
			cur.WriteByte(c)
			if c == ']' {
				bracket = false
			}
		case c == '"' || c == '\'':
			quote = c
			cur.WriteByte(c)
		case c == '[':
			bracket = true
			cur.WriteByte(c)
		case c == '(':
			depth++
			cur.WriteByte(c)
		case c == ')':
			depth--
			if depth < 0 {
				return nil, errors.New("unbalanced parentheses")
			}
			cur.WriteByte(c)
		case (c == ' ' || c == '\t' || c == '\n' || c == '\r') && depth == 0:
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if quote != 0 || depth != 0 || bracket {
		return nil, errors.New("unterminated string, bracket or parenthesis")
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out, nil
}

func parseValue(s string) (*expr, error) {
	switch {
	case strings.HasPrefix(s, "("):
		if !strings.HasSuffix(s, ")") {
			return nil, fmt.Errorf("malformed subexpression %q", s)
		}
		e, err := parseExpr(s[1 : len(s)-1])
		if err != nil {
			return nil, err
		}
		if e.kind == exprPath && e.name != "" {
			e = &expr{kind: exprCall, name: e.name, hash: map[string]*expr{}}
		}
		if e.kind != exprCall {
			return nil, fmt.Errorf("subexpression %q is not a helper call", s)
		}
		return e, nil
	case strings.HasPrefix(s, `"`) || strings.HasPrefix(s, "'"):
		if len(s) < 2 || s[len(s)-1] != s[0] {
			return nil, fmt.Errorf("malformed string %q", s)
		}
		body := s[1 : len(s)-1]
		body = strings.ReplaceAll(body, `\`+string(s[0]), string(s[0]))
		return &expr{kind: exprLiteral, lit: body}, nil
	case s == "true" || s == "false":
		return &expr{kind: exprLiteral, lit: s == "true"}, nil
	case s == "null" || s == "undefined":
		return &expr{kind: exprLiteral, lit: nil}, nil
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil && (s[0] == '-' || (s[0] >= '0' && s[0] <= '9')) {
		return &expr{kind: exprLiteral, lit: json.Number(strconv.FormatFloat(n, 'f', -1, 64))}, nil
	}
	return parsePath(s)
}

func parsePath(s string) (*expr, error) {
	e := &expr{kind: exprPath}
	if strings.HasPrefix(s, "@") {
		e.data = true
		s = s[1:]
	}
	for strings.HasPrefix(s, "../") {
		e.parent++
		s = s[3:]
	}
	if s == "this" || s == "." || s == "" {
		if s == "" && !e.data && e.parent == 0 {
			return nil, errors.New("empty path")
		}
		return e, nil
	}
	s = strings.TrimPrefix(s, "this.")
	s = strings.TrimPrefix(s, "./")
	for len(s) > 0 {
		var seg string
		if strings.HasPrefix(s, "[") {
			end := strings.Index(s, "]")
			if end < 0 {
				return nil, fmt.Errorf("unclosed [ in path")
			}
			seg, s = s[1:end], s[end+1:]
		} else {
			end := strings.IndexAny(s, "./")
			if end < 0 {
				end = len(s)
			}
			seg, s = s[:end], s[end:]
			if seg == "" {
				return nil, fmt.Errorf("malformed path")
			}
		}
		e.path = append(e.path, seg)
		if strings.HasPrefix(s, ".") || strings.HasPrefix(s, "/") {
			s = s[1:]
			if s == "" {
				return nil, fmt.Errorf("path ends with a separator")
			}
		}
	}
	return e, nil
}

// ---- render ----

type frame struct {
	this   any
	parent *frame
	root   *frame
	data   map[string]any
	locals map[string]any // block parameters
}

func (f *frame) child(this any) *frame {
	return &frame{this: this, parent: f, root: f.root}
}

func (t *Template) renderNodes(b *strings.Builder, nodes []node, f *frame) error {
	for _, n := range nodes {
		if n.isText {
			b.WriteString(n.text)
			continue
		}
		if n.block {
			if err := t.renderBlock(b, n, f); err != nil {
				return err
			}
			continue
		}
		v, err := t.eval(n.expr, f)
		if err != nil {
			return err
		}
		s := stringify(v)
		if _, safe := v.(SafeString); !safe && !n.triple {
			s = t.escape(s)
		}
		b.WriteString(s)
	}
	return nil
}

func (t *Template) renderBlock(b *strings.Builder, n node, f *frame) error {
	name := ""
	var params []any
	hash := map[string]any{}
	if n.expr.kind == exprCall {
		name = n.expr.name
		for _, p := range n.expr.params {
			v, err := t.evalArg(p, f)
			if err != nil {
				return err
			}
			params = append(params, v)
		}
		for k, p := range n.expr.hash {
			v, err := t.evalArg(p, f)
			if err != nil {
				return err
			}
			hash[k] = v
		}
	} else if n.expr.name != "" && isBuiltinBlock(n.expr.name) {
		return fmt.Errorf("{{#%s}} needs an argument", n.expr.name)
	}
	withLocals := func(fr *frame, vals ...any) *frame {
		if len(n.blockArgs) == 0 {
			return fr
		}
		fr.locals = map[string]any{}
		for i, a := range n.blockArgs {
			if i < len(vals) {
				fr.locals[a] = vals[i]
			}
		}
		return fr
	}
	switch name {
	case "if", "unless":
		if len(params) != 1 {
			return fmt.Errorf("{{#%s}} takes one argument", name)
		}
		cond := truthy(params[0])
		if _, isNum := params[0].(json.Number); isNum && hash["includeZero"] == true {
			cond = true
		}
		if name == "unless" {
			cond = !cond
		}
		if cond {
			return t.renderNodes(b, n.body, f)
		}
		return t.renderNodes(b, n.inverse, f)
	case "with":
		if len(params) != 1 {
			return errors.New("{{#with}} takes one argument")
		}
		if !truthy(params[0]) {
			return t.renderNodes(b, n.inverse, f)
		}
		return t.renderNodes(b, n.body, withLocals(f.child(params[0]), params[0]))
	case "each":
		if len(params) != 1 {
			return errors.New("{{#each}} takes one argument")
		}
		rendered := false
		switch c := params[0].(type) {
		case []any:
			for i, item := range c {
				fr := f.child(item)
				fr.data = map[string]any{"index": json.Number(strconv.Itoa(i)), "first": i == 0, "last": i == len(c)-1, "key": json.Number(strconv.Itoa(i))}
				if err := t.renderNodes(b, n.body, withLocals(fr, item, json.Number(strconv.Itoa(i)))); err != nil {
					return err
				}
				rendered = true
			}
		case map[string]any:
			keys := make([]string, 0, len(c))
			for k := range c {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for i, k := range keys {
				fr := f.child(c[k])
				fr.data = map[string]any{"index": json.Number(strconv.Itoa(i)), "first": i == 0, "last": i == len(keys)-1, "key": k}
				if err := t.renderNodes(b, n.body, withLocals(fr, c[k], k)); err != nil {
					return err
				}
				rendered = true
			}
		}
		if !rendered {
			return t.renderNodes(b, n.inverse, f)
		}
		return nil
	case "":
		// {{#path}} section: iterate arrays, enter objects, test everything else.
		v, err := t.eval(n.expr, f)
		if err != nil {
			return err
		}
		if n.inverted {
			if !truthy(v) {
				return t.renderNodes(b, n.body, f)
			}
			return t.renderNodes(b, n.inverse, f)
		}
		switch c := v.(type) {
		case []any:
			if len(c) == 0 {
				return t.renderNodes(b, n.inverse, f)
			}
			for _, item := range c {
				if err := t.renderNodes(b, n.body, f.child(item)); err != nil {
					return err
				}
			}
			return nil
		case map[string]any:
			if len(c) == 0 {
				return t.renderNodes(b, n.inverse, f)
			}
			return t.renderNodes(b, n.body, f.child(c))
		}
		if truthy(v) {
			return t.renderNodes(b, n.body, f)
		}
		return t.renderNodes(b, n.inverse, f)
	}
	h, ok := t.helpers[name]
	if !ok {
		return fmt.Errorf("unknown block helper {{#%s}}", name)
	}
	v, err := h(params, hash)
	if err != nil {
		return fmt.Errorf("{{#%s}}: %w", name, err)
	}
	if truthy(v) {
		return t.renderNodes(b, n.body, f)
	}
	return t.renderNodes(b, n.inverse, f)
}

func isBuiltinBlock(name string) bool {
	switch name {
	case "if", "unless", "each", "with":
		return true
	}
	return false
}

// evalArg evaluates a helper or block argument. Like a handlebars-rust subexpression,
// whose output is captured as a string value, a SafeString argument is an ordinary string.
func (t *Template) evalArg(e *expr, f *frame) (any, error) {
	v, err := t.eval(e, f)
	if s, ok := v.(SafeString); ok {
		return string(s), err
	}
	return v, err
}

// eval evaluates e. A lone name that is a registered helper calls it without arguments.
func (t *Template) eval(e *expr, f *frame) (any, error) {
	switch e.kind {
	case exprLiteral:
		return e.lit, nil
	case exprCall:
		return t.call(e, f)
	}
	if e.name != "" {
		if h, ok := t.helpers[e.name]; ok {
			return h(nil, map[string]any{})
		}
		if isBuiltinBlock(e.name) || e.name == "lookup" {
			return nil, fmt.Errorf("{{%s}} needs arguments", e.name)
		}
	}
	return resolvePath(e, f), nil
}

func (t *Template) call(e *expr, f *frame) (any, error) {
	var params []any
	for _, p := range e.params {
		v, err := t.evalArg(p, f)
		if err != nil {
			return nil, err
		}
		params = append(params, v)
	}
	hash := map[string]any{}
	for k, p := range e.hash {
		v, err := t.evalArg(p, f)
		if err != nil {
			return nil, err
		}
		hash[k] = v
	}
	switch e.name {
	case "lookup":
		if len(params) != 2 {
			return nil, errors.New("lookup takes two arguments")
		}
		return index(params[0], stringify(params[1])), nil
	case "if", "unless", "each", "with":
		return nil, fmt.Errorf("%s is a block helper; use {{#%s}}", e.name, e.name)
	}
	h, ok := t.helpers[e.name]
	if !ok {
		return nil, fmt.Errorf("unknown helper %q", e.name)
	}
	v, err := h(params, hash)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", e.name, err)
	}
	return v, nil
}

func resolvePath(e *expr, f *frame) any {
	cur := f
	for i := 0; i < e.parent && cur.parent != nil; i++ {
		cur = cur.parent
	}
	if e.data {
		if len(e.path) == 0 {
			return nil
		}
		if e.path[0] == "root" {
			return walk(cur.root.this, e.path[1:])
		}
		for fr := cur; fr != nil; fr = fr.parent {
			if fr.data != nil {
				if v, ok := fr.data[e.path[0]]; ok {
					return walk(v, e.path[1:])
				}
			}
		}
		return nil
	}
	if len(e.path) > 0 && e.parent == 0 {
		for fr := cur; fr != nil; fr = fr.parent {
			if fr.locals != nil {
				if v, ok := fr.locals[e.path[0]]; ok {
					return walk(v, e.path[1:])
				}
			}
		}
	}
	return walk(cur.this, e.path)
}

func walk(v any, path []string) any {
	for _, seg := range path {
		v = index(v, seg)
		if v == nil {
			return nil
		}
	}
	return v
}

func index(v any, key string) any {
	switch c := v.(type) {
	case map[string]any:
		return c[key]
	case []any:
		i, err := strconv.Atoi(key)
		if err != nil || i < 0 || i >= len(c) {
			return nil
		}
		return c[i]
	}
	return nil
}

func truthy(v any) bool {
	switch c := v.(type) {
	case nil:
		return false
	case bool:
		return c
	case string:
		return c != ""
	case json.Number:
		f, err := c.Float64()
		return err == nil && f != 0 && !math.IsNaN(f)
	case float64:
		return c != 0
	case int:
		return c != 0
	case []any:
		return len(c) > 0
	case map[string]any:
		return len(c) > 0
	}
	rv := reflect.ValueOf(v)
	return !rv.IsZero()
}

func stringify(v any) string {
	switch c := v.(type) {
	case nil:
		return ""
	case string:
		return c
	case SafeString:
		return string(c)
	case bool:
		return strconv.FormatBool(c)
	case json.Number:
		return c.String()
	case float64:
		return strconv.FormatFloat(c, 'f', -1, 64)
	case int:
		return strconv.Itoa(c)
	case []any:
		parts := make([]string, len(c))
		for i, x := range c {
			parts[i] = stringify(x)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(raw)
}

// Stringify renders a helper argument the way a mustache would, for helpers.
func Stringify(v any) string { return stringify(v) }
