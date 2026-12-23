// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/render.rs (tests for translated subset).
// Omitted upstream tests (feature not implemented):
//   - test_render_context_promotion_and_demotion (partials)
//   - test_render_subexpression_issue_115 (subexpressions)
//   - test_partial_failback_render (partials / inline decorators)

package handlebars

import (
	"bytes"
	"io"
	"testing"
)

func TestRawString(t *testing.T) {
	r := New()
	var buf bytes.Buffer
	el := TemplateElement{Kind: ElemRawString, Raw: "<h1>hello world</h1>"}
	if err := el.render(r, NewContext(nil), newRenderContext(""), &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "<h1>hello world</h1>" {
		t.Fatalf("got %q", buf.String())
	}
}

func TestExpressionAndHTMLExpression(t *testing.T) {
	r := New()
	got, err := r.RenderTemplate("{{hello}}", map[string]string{"hello": "<world>"})
	if err != nil || got != "&lt;world&gt;" {
		t.Fatalf("expr got %q err %v", got, err)
	}
	got, err = r.RenderTemplate("{{{hello}}}", map[string]string{"hello": "<world>"})
	if err != nil || got != "<world>" {
		t.Fatalf("html expr got %q err %v", got, err)
	}
}

func TestTemplateRender(t *testing.T) {
	r := New()
	got, err := r.RenderTemplate("<h1>{{hello}}</h1>{{! c }}", map[string]string{"hello": "world"})
	if err != nil || got != "<h1>world</h1>" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestRenderErrorLineNo(t *testing.T) {
	r := New()
	tmpl, err := CompileNamed("invalid_template", "<h1>\n{{#if true}}\n  {{#each}}{{/each}}\n{{/if}}")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	err = tmpl.render(r, NewContext(map[string]string{}), newRenderContext(tmpl.Name), &buf)
	if err == nil {
		t.Fatal("expected error")
	}
	re, ok := err.(*RenderError)
	if !ok || re.LineNo != 3 || re.ColumnNo != 3 || re.TemplateName != "invalid_template" {
		t.Errorf("got %+v", err)
	}
}

func TestKeyWithSlash(t *testing.T) {
	r := New()
	data, err := ParseJSON([]byte(`{"/foo":"bar"}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.RenderTemplate("{{#each this}}{{@key}}: {{this}}\n{{/each}}", data)
	if err != nil || got != "/foo: bar\n" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestComment(t *testing.T) {
	r := New()
	got, err := r.RenderTemplate("Hello {{this}} {{! test me }}", 0)
	if err != nil || got != "Hello 0 " {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestZeroArgsHelper(t *testing.T) {
	r := New()
	r.RegisterHelper("name", func(_ *Helper, _ *Registry, _ *Context, _ *RenderContext, out io.Writer) error {
		return WriteString(out, "N/A")
	})
	got, err := r.RenderTemplate("{{name}}", map[string]string{"name": "ignored"})
	if err != nil || got != "N/A" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestIdentifiersStartingWithNumbers(t *testing.T) {
	r := New()
	data, err := ParseJSON([]byte(`{"0":"zero","1a":"one-a"}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.RenderTemplate("{{0}}-{{1a}}", data)
	if err != nil || got != "zero-one-a" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestRenderNullAndOutOfRangeArrayIndex(t *testing.T) {
	r := New()
	got, err := r.RenderTemplate("x{{nu}}y", map[string]any{"nu": nil})
	if err != nil || got != "xy" {
		t.Fatalf("null got %q err %v, want xy", got, err)
	}
	got, err = r.RenderTemplate("{{arr.[9]}}", map[string]any{"arr": []string{"a"}})
	if err != nil || got != "" {
		t.Fatalf("oob got %q err %v, want empty", got, err)
	}
}

func TestUnknownHelperReturnsError(t *testing.T) {
	r := New()
	_, err := r.RenderTemplate("{{no_such_helper 1}}", map[string]any{})
	if err == nil {
		t.Fatal("expected helper-not-found error")
	}
	re, ok := err.(*RenderError)
	if !ok || re.Kind != ErrHelperNotFound || re.Message != "Helper not found no_such_helper" {
		t.Fatalf("got %+v, want ErrHelperNotFound with message", err)
	}
}
