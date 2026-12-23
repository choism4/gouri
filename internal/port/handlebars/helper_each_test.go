// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/helpers/helper_each.rs (tests).

package handlebars

import (
	"sort"
	"strings"
	"testing"
)

func TestEmptyEach(t *testing.T) {
	hbs := New()
	hbs.SetStrictMode(true)
	got, err := hbs.RenderTemplate("{{#each a}}each{{/each}}", map[string]any{"a": []any{}})
	if err != nil || got != "" {
		t.Fatalf("got %q err %v, want empty", got, err)
	}
}

func TestEach(t *testing.T) {
	hbs := New()
	got, err := hbs.RenderTemplate("{{#each this}}{{@first}}|{{@last}}|{{@index}}:{{this}}|{{/each}}", []int{1, 2, 3})
	if err != nil || got != "true|false|0:1|false|false|1:2|false|true|2:3|" {
		t.Fatalf("got %q err %v", got, err)
	}
	obj := NewObjectValue()
	obj.Set("ftp", NumberValue{Raw: "21", F64: 21})
	obj.Set("gopher", NumberValue{Raw: "70", F64: 70})
	obj.Set("http", NumberValue{Raw: "80", F64: 80})
	got, err = hbs.RenderTemplate("{{#each this}}{{@first}}|{{@last}}|{{@key}}:{{this}}|{{@index}}|{{/each}}", obj)
	if err != nil || got != "true|false|ftp:21|0|false|false|gopher:70|1|false|true|http:80|2|" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestEachWithParent(t *testing.T) {
	hbs := New()
	data, err := ParseJSON([]byte(`{"a":{"a":99,"c":[{"d":100},{"d":200}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := hbs.RenderTemplate("{{#each a.c}} d={{d}} b={{../a.a}} {{/each}}", data)
	if err != nil || got != " d=100 b=99  d=200 b=99 " {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestNestedEachWithParent(t *testing.T) {
	hbs := New()
	data, err := ParseJSON([]byte(`{"a": [{"b": [{"d": 100}], "c": 200}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := hbs.RenderTemplate("{{#each a}}{{#each b}}{{d}}:{{../c}}{{/each}}{{/each}}", data)
	if err != nil || got != "100:200" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestNestedEach(t *testing.T) {
	hbs := New()
	data, err := ParseJSON([]byte(`{"a": [{"b": true}], "b": [[1, 2, 3],[4, 5]]}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := hbs.RenderTemplate("{{#each b}}{{#if ../a}}{{#each this}}{{this}}{{/each}}{{/if}}{{/each}}", data)
	if err != nil || got != "12345" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestNestedArray(t *testing.T) {
	hbs := New()
	got, err := hbs.RenderTemplate("{{#each this.[0]}}{{this}}{{/each}}", [][]int{{1, 2, 3}})
	if err != nil || got != "123" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestEmptyKey(t *testing.T) {
	hbs := New()
	data, err := ParseJSON([]byte(`{"foo":{"value":"bar"},"":{"value":"baz"}}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := hbs.RenderTemplate("{{#each this}}{{@key}}-{{value}}\n{{/each}}", data)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(got, "\n")
	sort.Strings(parts)
	want := []string{"", "-baz", "foo-bar"}
	if strings.Join(parts, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", parts, want)
	}
}

func TestEachElse(t *testing.T) {
	hbs := New()
	got, err := hbs.RenderTemplate("{{#each a}}1{{else}}empty{{/each}}", map[string]any{"a": []any{}})
	if err != nil || got != "empty" {
		t.Fatalf("got %q err %v", got, err)
	}
	got, err = hbs.RenderTemplate("{{#each a}}1{{else}}empty{{/each}}", map[string]any{"b": []any{}})
	if err != nil || got != "empty" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestBlockParam(t *testing.T) {
	hbs := New()
	got, err := hbs.RenderTemplate("{{#each a as |i|}}{{i}}{{/each}}", map[string]any{"a": []int{1, 2, 3, 4, 5}})
	if err != nil || got != "12345" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestNewlineStrippingForEach(t *testing.T) {
	hbs := New()
	tpl := "<ul>\n  {{#each a}}\n    {{!-- comment --}}\n    <li>{{this}}</li>\n  {{/each}}\n</ul>"
	want := "<ul>\n    <li>0</li>\n    <li>1</li>\n</ul>"
	got, err := hbs.RenderTemplate(tpl, map[string]any{"a": []int{0, 1}})
	if err != nil || got != want {
		t.Fatalf("got %q err %v, want %q", got, err, want)
	}
}

func TestStrictEach(t *testing.T) {
	hbs := New()
	if _, err := hbs.RenderTemplate("{{#each data}}{{/each}}", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if _, err := hbs.RenderTemplate("{{#each data}}{{/each}}", map[string]any{"data": 24}); err != nil {
		t.Fatal(err)
	}
	hbs.SetStrictMode(true)
	if _, err := hbs.RenderTemplate("{{#each data}}{{/each}}", map[string]any{}); err == nil {
		t.Fatal("expected strict mode error")
	}
	if _, err := hbs.RenderTemplate("{{#each data}}{{/each}}", map[string]any{"data": 24}); err == nil {
		t.Fatal("expected strict mode error")
	}
	if _, err := hbs.RenderTemplate("{{#each data}}{{else}}food{{/each}}", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if _, err := hbs.RenderTemplate("{{#each data}}{{else}}food{{/each}}", map[string]any{"data": 24}); err != nil {
		t.Fatal(err)
	}
}
