// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/template.rs (tests for translated subset).
// Omitted upstream tests (feature not implemented):
//   - test_parse_block_partial_path_identifier (partials)
//   - test_subexpression (subexpressions)
//   - test_raw_helper (raw blocks)
//   - test_whitespace_elements (raw blocks)
//   - test_decorator (decorators and partials)
//   - test_panic_with_tag_name (partial block + subexpression)

package handlebars

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestParseEscapedTagRawString(t *testing.T) {
	tmpl, err := Compile(`foo \{{bar}}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(tmpl.Elements) != 1 || tmpl.Elements[0].Kind != ElemRawString || tmpl.Elements[0].Raw != "foo {{bar}}" {
		t.Fatalf("got %+v", tmpl.Elements)
	}
}

func TestPureBackslashRawString(t *testing.T) {
	source := `\\\\`
	tmpl, err := Compile(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(tmpl.Elements) != 1 || tmpl.Elements[0].Raw != source {
		t.Fatalf("got %+v", tmpl.Elements)
	}
}

func TestParseEscapedBlockRawString(t *testing.T) {
	tmpl, err := Compile(`\{{{{foo}}}} bar`)
	if err != nil {
		t.Fatal(err)
	}
	if len(tmpl.Elements) != 1 || tmpl.Elements[0].Raw != "{{{{foo}}}} bar" {
		t.Fatalf("got %+v", tmpl.Elements)
	}
}

func TestParseTemplate(t *testing.T) {
	source := "<h1>{{title}} 你好</h1> {{{content}}}\n{{#if date}}<p>good</p>{{else}}<p>bad</p>{{/if}}<img>{{foo bar}}中文你好\n{{#unless true}}kitkat{{^}}lollipop{{/unless}}"
	tmpl, err := Compile(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(tmpl.Elements) != 10 {
		t.Fatalf("elements = %d, want 10", len(tmpl.Elements))
	}
	if tmpl.Elements[0].Kind != ElemRawString || tmpl.Elements[0].Raw != "<h1>" {
		t.Errorf("el[0] = %+v", tmpl.Elements[0])
	}
	if tmpl.Elements[1].Kind != ElemExpression || tmpl.Elements[1].Helper.Name.Path.Raw != "title" {
		t.Errorf("el[1] = %+v", tmpl.Elements[1])
	}
	if tmpl.Elements[3].Kind != ElemHTMLExpression || tmpl.Elements[3].Helper.Name.Path.Raw != "content" {
		t.Errorf("el[3] = %+v", tmpl.Elements[3])
	}
	if tmpl.Elements[5].Kind != ElemHelperBlock || tmpl.Elements[5].Helper.Name.Name != "if" || len(tmpl.Elements[5].Helper.Template.Elements) != 1 {
		t.Errorf("el[5] = %+v", tmpl.Elements[5])
	}
	if tmpl.Elements[7].Kind != ElemExpression || tmpl.Elements[7].Helper.Name.Name != "foo" || len(tmpl.Elements[7].Helper.Params) != 1 {
		t.Errorf("el[7] = %+v", tmpl.Elements[7])
	}
	if tmpl.Elements[9].Kind != ElemHelperBlock || tmpl.Elements[9].Helper.Name.Name != "unless" || len(tmpl.Elements[9].Helper.Inverse.Elements) != 1 {
		t.Errorf("el[9] = %+v", tmpl.Elements[9])
	}
}

func TestParseError(t *testing.T) {
	source := "{{#ifequals name compare=\"hello\"}}\nhello\n\t{{else}}\ngood"
	if _, err := Compile(source); err == nil {
		t.Fatal("expected parse error for unclosed block")
	}
}

func TestWhiteSpaceOmitter(t *testing.T) {
	source := "hello~     {{~world~}} \n  !{{~#if true}}else{{/if~}}"
	tmpl, err := Compile(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(tmpl.Elements) != 4 {
		t.Fatalf("elements = %d, want 4: %+v", len(tmpl.Elements), tmpl.Elements)
	}
	if tmpl.Elements[0].Raw != "hello~" {
		t.Errorf("el[0] = %q, want %q", tmpl.Elements[0].Raw, "hello~")
	}
	if tmpl.Elements[1].Kind != ElemExpression || tmpl.Elements[1].Helper.Name.Path.Raw != "world" {
		t.Errorf("el[1] = %+v", tmpl.Elements[1])
	}
	if tmpl.Elements[2].Raw != "!" {
		t.Errorf("el[2] = %q, want %q", tmpl.Elements[2].Raw, "!")
	}

	tmpl2, err := Compile("{{#if true}}1  {{~ else ~}} 2 {{~/if}}")
	if err != nil {
		t.Fatal(err)
	}
	h := tmpl2.Elements[0].Helper
	if h.Template.Elements[0].Raw != "1" || h.Inverse.Elements[0].Raw != "2" {
		t.Errorf("t2 got %q / %q, want 1 / 2", h.Template.Elements[0].Raw, h.Inverse.Elements[0].Raw)
	}
}

func TestUnclosedExpression(t *testing.T) {
	for _, s := range []string{"{{invalid", "{{{invalid", "{{invalid}", "{{!hello"} {
		if _, err := Compile(s); err == nil {
			t.Errorf("expected syntax error for %q", s)
		}
	}
}

func TestMismatchedClosingTag(t *testing.T) {
	if _, err := Compile("{{#if true}}x{{/each}}"); err == nil {
		t.Error("expected mismatching closed helper error")
	}
}

func TestLiteralParameterParser(t *testing.T) {
	tmpl, err := Compile(`{{hello 1 name="value" valid=false ref=someref}}`)
	if err != nil {
		t.Fatal(err)
	}
	ht := tmpl.Elements[0].Helper
	if n, ok := ht.Params[0].Literal.(NumberValue); !ok || n.Raw != "1" {
		t.Errorf("param[0] = %+v", ht.Params[0])
	}
	if s, ok := ht.Hash["name"].Literal.(StringValue); !ok || string(s) != "value" {
		t.Errorf("hash[name] = %+v", ht.Hash["name"])
	}
	if b, ok := ht.Hash["valid"].Literal.(BoolValue); !ok || bool(b) {
		t.Errorf("hash[valid] = %+v", ht.Hash["valid"])
	}
	if ht.Hash["ref"].Kind != ParamPath || ht.Hash["ref"].Path.Raw != "someref" {
		t.Errorf("hash[ref] = %+v", ht.Hash["ref"])
	}
}

func TestTemplateMapping(t *testing.T) {
	tmpl, err := Compile("hello\n  {{~world}}\n{{#if nice}}\n\thello\n{{/if}}")
	if err != nil {
		t.Fatal(err)
	}
	if len(tmpl.Mapping) != len(tmpl.Elements) {
		t.Fatalf("mapping len %d != elements len %d", len(tmpl.Mapping), len(tmpl.Elements))
	}
	if tmpl.Mapping[0] != (TemplateMapping{Line: 1, Col: 1}) {
		t.Errorf("mapping[0] = %+v", tmpl.Mapping[0])
	}
	if tmpl.Mapping[1] != (TemplateMapping{Line: 2, Col: 3}) {
		t.Errorf("mapping[1] = %+v", tmpl.Mapping[1])
	}
}

func TestTemplateBlockParam(t *testing.T) {
	tmpl, err := Compile("{{#each people as |person|}}{{person}}{{/each}}")
	if err != nil {
		t.Fatal(err)
	}
	bp := tmpl.Elements[0].Helper.BlockParam
	if bp == nil || bp.IsPair || bp.First != "person" {
		t.Fatalf("got bp=%+v", bp)
	}

	tmpl2, err := Compile("{{#each people as |val key|}}{{val}}{{/each}}")
	if err != nil {
		t.Fatal(err)
	}
	bp2 := tmpl2.Elements[0].Helper.BlockParam
	if bp2 == nil || !bp2.IsPair || bp2.First != "val" || bp2.Second != "key" {
		t.Fatalf("got bp2=%+v", bp2)
	}
}

func TestReviewEdgeCasesAndOmittedConstructErrors(t *testing.T) {
	hbs := New()
	hbs.RegisterEscapeFn(NoEscape)
	data, err := ParseJSON([]byte(`{"a":"A","t":true,"f":false,"arr":["x","y"]}`))
	if err != nil {
		t.Fatal(err)
	}

	renderCases := []struct {
		tmpl string
		want string
	}{
		{"{{a~}}{{! c }}\nZ", "AZ"},
		{"{{a~}} {{! c }} Z", "AZ"},
		{"{{#if t}}\nx\n{{/if~}}\n{{a}}\nZ", "x\nAZ"},
		{"{{#each arr~}}\n{{this}} {{this}}{{/each}}", "xxyy"},
		{"{{#each arr~}}\n{{this}} {{this}} {{/each}}", "xx yy "},
		{`{{#each ["arm64","x86_64"]}}{{this}} {{/each}}`, "arm64 x86_64 "},
		{"{{#if [1,2]}}y{{/if}}", "y"},
		{"{{#if []}}y{{else}}n{{/if}}", "n"},
		{"{{#if t}}y{{elsewhere}}z{{/if}}", "y"},
		{"{{#if f}}a{{^if t}}b{{/if}}", "b"},
		{"{{#if t~}}\n{{! c }}\n x{{/if}}", "x"},
		{"  {{!-- x --}}\n\n", "\n"},
		{"{{a~}}\n{{b}}\nZ", "A\nZ"},
		{`{{#each [{"name":"a"}]}}{{this.name}}{{else}}none{{/each}}`, "a"},
		{`{{#each [{"name":"a"},{"name":"b"}] as |f|}}{{f.name}},{{/each}}`, "a,b,"},
		{`{{#if [{}]}}y{{else}}n{{/if}}`, "y"},
		{`{{#if {"a":1}}}y{{/if}}`, "y"},
		{"{{#if t as |x|}}y{{/if}}", "y"},
		{"{{#if t as |x|}}{{x}}{{/if}}", ""},
		{`\{{{{{a}}`, `{{{{{a}}`},
		{"{{#each arr as |x\u00a0i|}}[{{x}},{{i}}]{{/each}}", "[,][,]"},
		{"{{else.x}}", ""},
		{"{{#if f}}1{{else if/t}}2{{/if}}", ""},
		{"{{!-- a }}b", "b"},
		{"{{~{a}~}}", "A"},
		{"{{~{a}}}", "A"},
		{"{{{a}~}}", "A"},
		{"{{a~ }}b", "Ab"},
	}
	for _, tc := range renderCases {
		got, err := hbs.RenderTemplate(tc.tmpl, data)
		if err != nil {
			t.Errorf("%q unexpected error: %v", tc.tmpl, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%q = %q, want %q", tc.tmpl, got, tc.want)
		}
	}

	errorCases := []string{
		"{{#if a}}{{else}}b{{else}}c{{/if}}",
		"{{#if f}}1{{else}}2{{else if t}}3{{/if}}",
		"{{#if f}}y{{elsewhere}}z{{/if}}",
		"{{with}}",
		"{{lookup}}",
		"{{log}}",
		"{{raw}}",
		"{{a as |x|}}",
		`{{#each ['a','b']}}{{this}}{{else}}none{{/each}}`,
		`{{#each [,"a"]}}{{this}}{{else}}none{{/each}}`,
		"{{#if 01}}y{{/if}}",
		"{{#if 1.}}y{{/if}}",
		"{{#if 1E400}}y{{/if}}",
		`{{#each arr as |x,y|}}{{x}}{{/each}}`,
		`{{#each arr as |x, i|}}{{x}}{{/each}}`,
		"{{#if f}}1{{else\u00a0}}2{{/if}}",
		"{{> partial}}",
		"{{#> layout}}x{{/layout}}",
		"{{* dec}}",
		"{{#*inline \"p\"}}x{{/inline}}",
		"{{{{raw}}}}x{{{{/raw}}}}",
		"{{#if (eq a b)}}y{{/if}}",
		"{{unknown a}}",
		"{{& if a}}",
		"{{#if as}}y{{/if}}",
		"{{#each arr as |x|b}}{{x}}{{/each}}",
	}
	for _, tmpl := range errorCases {
		if got, err := hbs.RenderTemplate(tmpl, data); err == nil {
			t.Errorf("%q expected error, got %q", tmpl, got)
		}
	}
}

func TestMatchesUpstreamOracleSample(t *testing.T) {
	// Exact dataset shared by the reviewer's b2/f-*.in differential generator
	// (drv/gen.py + b2/gen2.py).
	dataJSON := []byte(`{"a":"A&<b>\"'` + "`" + `=","n":0,"m":12,"neg":-3,"f":1.0,"big":1e21,"t":true,"fl":false,"nu":null,"e":"","es":[],"eo":{},"arr":["x","y","z"],"obj":{"k1":"v1","k2":{"in":"deep"}},"list":[{"name":"n1","v":1,"sub":["p","q"]},{"name":"n2","sub":[]}],"nested":{"arr":[1,2,3],"x":{"y":"Y"}},"ml":"l1\nl2\n","a-b":"dash","this_x":"tx","sp":" pad ","else":"EL","elsev":"EV","größe":"G","0":"zero","as":"AS","asx":"AX"}`)
	data, err := ParseJSON(dataJSON)
	if err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(filepath.Join("testdata", "upstream_sample.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	type wantRec struct {
		OK  *string `json:"ok"`
		Err int     `json:"err"`
	}
	type sampleRec struct {
		S      string  `json:"s"`
		NoEsc  bool    `json:"noesc"`
		Strict bool    `json:"strict"`
		Want   wantRec `json:"want"`
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	n := 0
	for sc.Scan() {
		n++
		var rec sampleRec
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			t.Fatalf("line %d: invalid JSON: %v", n, err)
		}
		hbs := New()
		if rec.NoEsc {
			hbs.RegisterEscapeFn(NoEscape)
		}
		if rec.Strict {
			hbs.SetStrictMode(true)
		}
		got, rerr := hbs.RenderTemplate(rec.S, data)
		if rec.Want.OK != nil {
			if rerr != nil {
				t.Errorf("line %d (%q): unexpected err: %v (want %q)", n, rec.S, rerr, *rec.Want.OK)
			} else if got != *rec.Want.OK {
				t.Errorf("line %d (%q): got %q, want %q", n, rec.S, got, *rec.Want.OK)
			}
		} else {
			if rerr == nil {
				t.Errorf("line %d (%q): expected error, got %q", n, rec.S, got)
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("upstream_sample.jsonl is empty")
	}
}
