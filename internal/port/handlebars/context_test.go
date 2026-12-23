// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/context.rs (tests for translated subset).
// Omitted upstream tests:
//   - test_merge_json (merge_json not translated; only used by partials)
//   - test_serialize_error (serde::Serialize custom error; Go ToJSON takes any value)

package handlebars

import "testing"

func navigateFromRoot(t *testing.T, ctx *Context, raw string) ScopedValue {
	t.Helper()
	p, err := ParsePath(raw)
	if err != nil {
		t.Fatal(err)
	}
	sv, err := ctx.navigate(p.Segs, nil)
	if err != nil {
		t.Fatal(err)
	}
	return sv
}

func TestContextRender(t *testing.T) {
	ctx := NewContext("hello")
	if got := navigateFromRoot(t, ctx, "this").Render(); got != "hello" {
		t.Fatalf("got %q", got)
	}
}

func TestContextNavigation(t *testing.T) {
	data, err := ParseJSON([]byte(`{"name":"Ning Sun","age":27,"addr":{"city":"Beijing","country":"China"},"titles":["programmer","cartographer"]}`))
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewContext(data)
	if got := navigateFromRoot(t, ctx, "./addr/country").Render(); got != "China" {
		t.Errorf("./addr/country = %q", got)
	}
	if got := navigateFromRoot(t, ctx, "addr.[country]").Render(); got != "China" {
		t.Errorf("addr.[country] = %q", got)
	}
	if got := navigateFromRoot(t, NewContext(true), "this").Render(); got != "true" {
		t.Errorf("bool this = %q", got)
	}
	if got := navigateFromRoot(t, ctx, "titles.[0]").Render(); got != "programmer" {
		t.Errorf("titles.[0] = %q", got)
	}
	if got := navigateFromRoot(t, ctx, "age").Render(); got != "27" {
		t.Errorf("age = %q", got)
	}
}

func TestContextThis(t *testing.T) {
	ctx1 := NewContext(map[string]any{"this": "hello", "age": 5})
	if got := navigateFromRoot(t, ctx1, "this").Render(); got != "[object]" {
		t.Errorf("this on object = %q", got)
	}
	ctx2 := NewContext(map[string]any{"age": 4})
	if got := navigateFromRoot(t, ctx2, "age").Render(); got != "4" {
		t.Errorf("age = %q", got)
	}
}

func TestContextKeyNameWithThis(t *testing.T) {
	ctx := NewContext(map[string]any{"this_name": "the_value"})
	if got := navigateFromRoot(t, ctx, "this_name").Render(); got != "the_value" {
		t.Fatalf("got %q", got)
	}
}

func TestContextRoot(t *testing.T) {
	data, err := ParseJSON([]byte(`{"a":{"b":{"c":{"d":1}}},"b":2}`))
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewContext(data)
	blk := newBlockContext()
	blk.basePath = []string{"a", "b"}
	p, err := ParsePath("@root/b")
	if err != nil {
		t.Fatal(err)
	}
	sv, err := ctx.navigate(p.Segs, []*BlockContext{blk})
	if err != nil {
		t.Fatal(err)
	}
	if sv.Render() != "2" {
		t.Fatalf("got %q, want 2", sv.Render())
	}
}

func TestContextBlockParams(t *testing.T) {
	data, err := ParseJSON([]byte(`[{"a":[1,2]},{"b":[2,3]}]`))
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewContext(data)
	blk := newBlockContext()
	blk.setBlockParamPath("z", []string{"0", "a"})
	blk.setBlockParamValue("t", StringValue("good"))
	p, _ := ParsePath("z.[1]")
	sv, err := ctx.navigate(p.Segs, []*BlockContext{blk})
	if err != nil || sv.Render() != "2" {
		t.Fatalf("z.[1] got %q err %v", sv.Render(), err)
	}
	pt, _ := ParsePath("t")
	svt, err := ctx.navigate(pt.Segs, []*BlockContext{blk})
	if err != nil || svt.Render() != "good" {
		t.Fatalf("t got %q err %v", svt.Render(), err)
	}
}
