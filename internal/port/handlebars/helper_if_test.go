// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/helpers/helper_if.rs (tests).

package handlebars

import (
	"math"
	"testing"
)

func TestIf(t *testing.T) {
	hbs := New()
	if got, err := hbs.RenderTemplate("{{#if this}}hello{{/if}}", true); err != nil || got != "hello" {
		t.Fatalf("got %q err %v, want hello", got, err)
	}
	if got, err := hbs.RenderTemplate("{{#unless this}}hello{{else}}world{{/unless}}", true); err != nil || got != "world" {
		t.Fatalf("got %q err %v, want world", got, err)
	}
	if got, err := hbs.RenderTemplate("{{#if this}}hello{{/if}}", false); err != nil || got != "" {
		t.Fatalf("got %q err %v, want empty", got, err)
	}
}

func TestIfElseChain(t *testing.T) {
	hbs := New()
	cases := []struct {
		tmpl string
		data map[string]any
		want string
	}{
		{"{{#if a}}1{{else if b}}2{{else}}0{{/if}}", map[string]any{"d": 1}, "0"},
		{"{{#if a}}1{{else if b}}2{{else if c}}3{{else if d}}4{{else}}0{{/if}}", map[string]any{"c": 1, "d": 1}, "3"},
		{"{{#if a}}1{{else if b}}2{{else if c}}3{{else if d}}4{{/if}}", map[string]any{"d": 1}, "4"},
		{"{{#if a}}1{{else if b}}2{{else if c}}3{{else if d}}4{{/if}}", map[string]any{"a": 1}, "1"},
	}
	for _, tc := range cases {
		got, err := hbs.RenderTemplate(tc.tmpl, tc.data)
		if err != nil {
			t.Fatalf("%s: unexpected err: %v", tc.tmpl, err)
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.tmpl, got, tc.want)
		}
	}
}

func TestIfIncludeZero(t *testing.T) {
	hbs := New()
	if got, err := hbs.RenderTemplate("{{#if a}}1{{else}}0{{/if}}", map[string]any{"a": 0}); err != nil || got != "0" {
		t.Fatalf("got %q err %v, want 0", got, err)
	}
	if got, err := hbs.RenderTemplate("{{#if a includeZero=true}}1{{else}}0{{/if}}", map[string]any{"a": 0}); err != nil || got != "1" {
		t.Fatalf("got %q err %v, want 1", got, err)
	}
	if got, err := hbs.RenderTemplate("{{#if a includeZero=true}}1{{else}}0{{/if}}", map[string]any{"a": math.NaN()}); err != nil || got != "0" {
		t.Fatalf("got %q err %v, want 0", got, err)
	}
}

func TestInvisibleLineStripping(t *testing.T) {
	hbs := New()
	cases := []struct {
		tmpl string
		data map[string]any
		want string
	}{
		{"{{#if a}}\nyes\n{{/if}}\n", map[string]any{"a": true}, "yes\n"},
		{"{{#if a}}\r\nyes\r\n{{/if}}\r\n", map[string]any{"a": true}, "yes\r\n"},
		{"{{#if a}}x{{/if}}\ny", map[string]any{"a": true}, "x\ny"},
		{"{{#if a}}\nx\n{{^}}\ny\n{{/if}}\nz", map[string]any{"a": false}, "y\nz"},
		{"yes\n  {{#if true}}\n  foo\n  bar\n  {{/if}}\n  baz", map[string]any{}, "yes\n  foo\n  bar\n  baz"},
		{"  {{#if true}}\n  foo\n  bar\n  {{/if}}\n  baz", map[string]any{}, "  foo\n  bar\n  baz"},
	}
	for i, tc := range cases {
		got, err := hbs.RenderTemplate(tc.tmpl, tc.data)
		if err != nil {
			t.Fatalf("case %d: unexpected err: %v", i, err)
		}
		if got != tc.want {
			t.Errorf("case %d: got %q, want %q", i, got, tc.want)
		}
	}
}
