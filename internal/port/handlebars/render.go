// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/render.rs (subset used by mobile templates).

package handlebars

import (
	"io"
	"strings"
)

// RenderContext mirrors handlebars::RenderContext.
type RenderContext struct {
	blocks            []*BlockContext
	rootTemplate      string
	disableEscape     bool
	trailingNewline   bool
	contentProduced   bool
	indentBeforeWrite bool
	indentString      string
	hasIndentString   bool
}

func newRenderContext(rootTemplate string) *RenderContext {
	return &RenderContext{
		blocks:       []*BlockContext{newBlockContext()},
		rootTemplate: rootTemplate,
	}
}

func (rc *RenderContext) pushBlock(b *BlockContext) {
	rc.blocks = append([]*BlockContext{b}, rc.blocks...)
}

func (rc *RenderContext) popBlock() {
	if len(rc.blocks) > 0 {
		rc.blocks = rc.blocks[1:]
	}
}

func (rc *RenderContext) block() *BlockContext {
	if len(rc.blocks) == 0 {
		return nil
	}
	return rc.blocks[0]
}

func (rc *RenderContext) getLocalVar(level int, name string) (Value, bool) {
	if level < 0 || level >= len(rc.blocks) {
		return nil, false
	}
	return rc.blocks[level].getLocalVar(name)
}

func (rc *RenderContext) evaluate2(ctx *Context, path Path) (ScopedValue, error) {
	if path.IsLocal {
		v, ok := rc.getLocalVar(path.Level, path.Name)
		if !ok {
			return ScopedValue{Kind: ScopedMissing}, nil
		}
		return ScopedValue{Kind: ScopedDerived, Val: v}, nil
	}
	return ctx.navigate(path.Segs, rc.blocks)
}

func doEscape(r *Registry, rc *RenderContext, content string) string {
	if !rc.disableEscape && r.escapeFn != nil {
		return r.escapeFn(content)
	}
	return content
}

func indentAwareWrite(v string, rc *RenderContext, out io.Writer) error {
	if v == "" {
		return nil
	}
	rc.contentProduced = true

	if !newlineMatcher(rune(v[0])) && rc.indentBeforeWrite && rc.hasIndentString {
		if _, err := io.WriteString(out, rc.indentString); err != nil {
			return err
		}
	}

	if rc.hasIndentString {
		if err := writeIndented(v, rc.indentString, out); err != nil {
			return err
		}
	} else {
		if _, err := io.WriteString(out, v); err != nil {
			return err
		}
	}

	tn := newlineMatcher(rune(v[len(v)-1]))
	rc.trailingNewline = tn
	rc.indentBeforeWrite = tn
	return nil
}

func (p Parameter) expandAsName() (string, error) {
	switch p.Kind {
	case ParamName:
		return p.Name, nil
	case ParamPath:
		return p.Path.Raw, nil
	default:
		return "", ErrOtherMessage("expected name or path parameter")
	}
}

func (p Parameter) expand(r *Registry, ctx *Context, rc *RenderContext) (PathAndValue, error) {
	switch p.Kind {
	case ParamPath:
		sv, err := rc.evaluate2(ctx, p.Path)
		if err != nil {
			return PathAndValue{}, err
		}
		return PathAndValue{
			RelativePath: p.Path.Raw,
			HasRelPath:   true,
			Scoped:       sv,
		}, nil
	case ParamLiteral:
		return PathAndValue{
			Scoped: ScopedValue{Kind: ScopedConstant, Val: p.Literal},
		}, nil
	case ParamName:
		parsed, err := ParsePath(p.Name)
		if err != nil {
			return PathAndValue{}, err
		}
		sv, err := rc.evaluate2(ctx, parsed)
		if err != nil {
			return PathAndValue{}, err
		}
		return PathAndValue{
			RelativePath: p.Name,
			HasRelPath:   true,
			Scoped:       sv,
		}, nil
	default:
		return PathAndValue{}, ErrOtherMessage("unsupported parameter kind")
	}
}

func buildHelper(ht *HelperTemplate, r *Registry, ctx *Context, rc *RenderContext) (*Helper, error) {
	name, err := ht.Name.expandAsName()
	if err != nil {
		return nil, err
	}
	params := make([]PathAndValue, 0, len(ht.Params))
	for _, p := range ht.Params {
		pv, err := p.expand(r, ctx, rc)
		if err != nil {
			return nil, err
		}
		params = append(params, pv)
	}
	var hash map[string]PathAndValue
	if len(ht.Hash) > 0 {
		hash = make(map[string]PathAndValue, len(ht.Hash))
		for k, p := range ht.Hash {
			pv, err := p.expand(r, ctx, rc)
			if err != nil {
				return nil, err
			}
			hash[k] = pv
		}
	}
	return &Helper{
		name:       name,
		params:     params,
		hash:       hash,
		blockParam: ht.BlockParam,
		template:   ht.Template,
		inverse:    ht.Inverse,
		isBlock:    ht.Block,
	}, nil
}

func renderHelper(ht *HelperTemplate, r *Registry, ctx *Context, rc *RenderContext, out io.Writer) error {
	h, err := buildHelper(ht, r, ctx, rc)
	if err != nil {
		return err
	}
	helperFn, ok := r.helpers[h.name]
	if !ok {
		return &RenderError{
			Kind:    ErrHelperNotFound,
			Message: "Helper not found " + h.name,
		}
	}

	indentBefore := rc.indentBeforeWrite
	contentBefore := rc.contentProduced
	rc.contentProduced = false
	rc.indentBeforeWrite = indentBefore || (ht.indentBeforeWrite && rc.trailingNewline)

	if err := helperFn(h, r, ctx, rc, out); err != nil {
		return err
	}

	if rc.contentProduced {
		rc.indentBeforeWrite = rc.trailingNewline
	} else {
		rc.contentProduced = contentBefore
		rc.indentBeforeWrite = indentBefore
	}
	return nil
}

func (t *Template) render(r *Registry, ctx *Context, rc *RenderContext, out io.Writer) error {
	for i := range t.Elements {
		el := &t.Elements[i]
		if err := el.render(r, ctx, rc, out); err != nil {
			if re, ok := err.(*RenderError); ok && re.LineNo == 0 {
				re.TemplateName = t.Name
				if i < len(t.Mapping) {
					re.LineNo = t.Mapping[i].Line
					re.ColumnNo = t.Mapping[i].Col
				}
			}
			return err
		}
	}
	return nil
}

func (el *TemplateElement) render(r *Registry, ctx *Context, rc *RenderContext, out io.Writer) error {
	switch el.Kind {
	case ElemRawString:
		return indentAwareWrite(el.Raw, rc, out)
	case ElemExpression, ElemHTMLExpression:
		isHTML := el.Kind == ElemHTMLExpression
		if isHTML {
			prevDisable := rc.disableEscape
			rc.disableEscape = true
			defer func() { rc.disableEscape = prevDisable }()
		}
		ht := el.Helper
		if ht.isNameOnly() {
			helperName, err := ht.Name.expandAsName()
			if err != nil {
				return err
			}
			if _, exists := r.helpers[helperName]; exists {
				return renderHelper(ht, r, ctx, rc, out)
			}
			pv, err := ht.Name.expand(r, ctx, rc)
			if err != nil {
				return err
			}
			if pv.IsValueMissing() {
				if r.strictMode {
					rel := ""
					if pv.HasRelPath {
						rel = pv.RelativePath
					}
					return errStrict(rel)
				}
				return nil
			}
			rendered := Render(pv.Value())
			escaped := doEscape(r, rc, rendered)
			return indentAwareWrite(escaped, rc, out)
		}
		return renderHelper(ht, r, ctx, rc, out)
	case ElemHelperBlock:
		return renderHelper(el.Helper, r, ctx, rc, out)
	case ElemComment:
		return nil
	default:
		return nil
	}
}

// HelperOutputWriter wraps io.Writer for helper calls that write directly to output.
func WriteString(out io.Writer, s string) error {
	_, err := io.WriteString(out, s)
	return err
}

// Unused import guard for strings kept for future expansions.
var _ = strings.Builder{}
