// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/registry.rs (subset used by mobile templates).

package handlebars

import (
	"fmt"
	"io"
	"strings"
)

// EscapeFunc escapes rendered expression output.
type EscapeFunc func(string) string

// Registry mirrors handlebars::Registry (Handlebars).
type Registry struct {
	helpers    map[string]HelperFunc
	escapeFn   EscapeFunc
	strictMode bool
}

// New mirrors Handlebars::new.
func New() *Registry {
	r := &Registry{
		helpers:  make(map[string]HelperFunc),
		escapeFn: EscapeHTML,
	}
	r.setupBuiltins()
	return r
}

func unimplementedBuiltin(name string) HelperFunc {
	return func(_ *Helper, _ *Registry, _ *Context, _ *RenderContext, _ io.Writer) error {
		return &RenderError{
			Kind:    ErrUnimplemented,
			Message: fmt.Sprintf("builtin helper %q is not implemented in this subset", name),
		}
	}
}

func (r *Registry) setupBuiltins() {
	r.RegisterHelper("if", IfHelper)
	r.RegisterHelper("unless", UnlessHelper)
	r.RegisterHelper("each", EachHelper)
	// Fail explicitly instead of silently falling back to context lookup.
	r.RegisterHelper("with", unimplementedBuiltin("with"))
	r.RegisterHelper("lookup", unimplementedBuiltin("lookup"))
	r.RegisterHelper("log", unimplementedBuiltin("log"))
	r.RegisterHelper("raw", unimplementedBuiltin("raw"))
}

// RegisterEscapeFn mirrors Handlebars::register_escape_fn.
func (r *Registry) RegisterEscapeFn(fn EscapeFunc) {
	r.escapeFn = fn
}

// RegisterHelper mirrors Handlebars::register_helper.
func (r *Registry) RegisterHelper(name string, fn HelperFunc) {
	r.helpers[name] = fn
}

// SetStrictMode mirrors Handlebars::set_strict_mode.
func (r *Registry) SetStrictMode(enabled bool) {
	r.strictMode = enabled
}

// RenderTemplateToWrite mirrors Handlebars::render_template_to_write.
func (r *Registry) RenderTemplateToWrite(tmplStr string, data any, w io.Writer) error {
	tmpl, err := Compile(tmplStr)
	if err != nil {
		return &RenderError{
			Kind:    ErrTemplateError,
			Message: "Failed to parse template " + err.Error(),
			Cause:   err,
		}
	}
	ctx := NewContext(data)
	rc := newRenderContext(tmpl.Name)
	return tmpl.render(r, ctx, rc, w)
}

// RenderTemplate mirrors Handlebars::render_template.
func (r *Registry) RenderTemplate(tmplStr string, data any) (string, error) {
	var buf strings.Builder
	if err := r.RenderTemplateToWrite(tmplStr, data, &buf); err != nil {
		return "", err
	}
	return buf.String(), nil
}
