// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/registry.rs (tests for translated subset).
// Omitted upstream tests (feature not implemented):
//   - test_registry_operations (named template map)
//   - test_register_templates_directory (dir_source feature)
//   - test_render_context (RenderContext::context copy-on-write / decorators)
//   - test_dev_mode_template_reload (dev_mode feature)
//   - test_script_helper, test_script_helper_dev_mode (script_helper / rhai feature)
//   - test_engine_access (script_helper / rhai feature)

package handlebars

import (
	"bytes"
	"testing"
)

func TestRenderToWrite(t *testing.T) {
	r := New()
	var buf bytes.Buffer
	if err := r.RenderTemplateToWrite("<h1>{{world}}</h1>", map[string]string{"world": "hi"}, &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "<h1>hi</h1>" {
		t.Fatalf("got %q", buf.String())
	}
}

func TestEscapeFn(t *testing.T) {
	r := New()
	input := "\"<>&"
	got, err := r.RenderTemplate("{{this}}", input)
	if err != nil || got != "&quot;&lt;&gt;&amp;" {
		t.Fatalf("escaped: got %q err %v", got, err)
	}
	r.RegisterEscapeFn(NoEscape)
	got, err = r.RenderTemplate("{{this}}", input)
	if err != nil || got != input {
		t.Fatalf("unescaped: got %q err %v", got, err)
	}
	r.RegisterEscapeFn(EscapeHTML)
	got, err = r.RenderTemplate("{{this}}", input)
	if err != nil || got != "&quot;&lt;&gt;&amp;" {
		t.Fatalf("restored: got %q err %v", got, err)
	}
}

func TestEscapeBackslash(t *testing.T) {
	r := New()
	data := map[string]string{"hello": "world"}
	cases := []struct {
		tmpl string
		want string
	}{
		{`\{{hello}}`, "{{hello}}"},
		{` \{{hello}}`, " {{hello}}"},
		{`\\{{hello}}`, `\world`},
	}
	for _, tc := range cases {
		got, err := r.RenderTemplate(tc.tmpl, data)
		if err != nil || got != tc.want {
			t.Errorf("%q = %q err=%v, want %q", tc.tmpl, got, err, tc.want)
		}
	}
}

func TestStrictMode(t *testing.T) {
	r := New()
	r.SetStrictMode(true)
	data := map[string]string{"the_only_key": "the_only_value"}
	if _, err := r.RenderTemplate("accessing the_only_key {{the_only_key}}", data); err != nil {
		t.Fatal(err)
	}
	_, err := r.RenderTemplate("accessing non-exists key {{the_key_never_exists}}", data)
	if err == nil {
		t.Fatal("expected strict mode error")
	}
	re, ok := err.(*RenderError)
	if !ok || re.Kind != ErrMissingVariable || re.ColumnNo != 26 {
		t.Errorf("unexpected error: %+v", err)
	}

	arr := []int{1, 2, 3}
	if _, err := r.RenderTemplate("{{this.[2]}}", arr); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RenderTemplate("{{this.[3]}}", arr); err == nil {
		t.Fatal("expected error for out-of-range index in strict mode")
	}
}

func TestHTMLExpressionRestoresEscaping(t *testing.T) {
	r := New()
	data := map[string]string{"a": "<b>&"}
	got, err := r.RenderTemplate("{{{a}}}|{{a}}", data)
	if err != nil {
		t.Fatal(err)
	}
	if got != "<b>&|&lt;b&gt;&amp;" {
		t.Fatalf("got %q, want %q", got, "<b>&|&lt;b&gt;&amp;")
	}
}

func TestKeysStartsWithNull(t *testing.T) {
	r := New()
	data := map[string]string{"nullable": "ok"}
	got, err := r.RenderTemplate("{{nullable}}", data)
	if err != nil || got != "ok" {
		t.Fatalf("got %q err %v, want ok", got, err)
	}
}
