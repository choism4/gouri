package hbs

import (
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	data := map[string]any{
		"name":  "Demo",
		"empty": "",
		"zero":  0,
		"list":  []string{"a", "b", "c"},
		"map":   map[string][]string{"z.txt": {"dir", "dir\\z.txt"}, "a.txt": {"", "a.txt"}},
		"obj":   map[string]any{"inner": map[string]string{"x": "X"}, "flag": true},
		"assoc": []map[string]any{{"ext": []string{"png", "jpg"}, "name": "Image"}, {"ext": []string{"txt"}}},
		"quote": `say "hi" $HOME`,
	}
	esc := WithEscape(func(s string) string { return strings.NewReplacer(`"`, `$\"`, "$", "$$").Replace(s) })
	upper := WithHelper("upper", func(p []any, _ map[string]any) (any, error) { return strings.ToUpper(Stringify(p[0])), nil })
	or := WithHelper("or", func(p []any, _ map[string]any) (any, error) {
		if s := Stringify(p[0]); s != "" {
			return s, nil
		}
		return Stringify(p[1]), nil
	})
	raw := WithHelper("no-escape", func(p []any, _ map[string]any) (any, error) { return Stringify(p[0]), nil })
	cases := []struct{ tpl, want string }{
		{"{{name}}", "Demo"},
		{"{{quote}} {{{quote}}} {{&quote}}", `say $\"hi$\" $$HOME say "hi" $HOME say "hi" $HOME`},
		{"{{missing}}|{{obj.missing.deep}}", "|"},
		{"{{obj.inner.x}} {{obj/inner/x}} {{list.[1]}} {{this.name}} {{./name}}", "X X b Demo Demo"},
		{"{{#if name}}y{{else}}n{{/if}}{{#if empty}}y{{else}}n{{/if}}{{#if zero}}y{{else}}n{{/if}}", "ynn"},
		{"{{#if zero includeZero=true}}y{{/if}}", "y"},
		{"{{#unless empty}}u{{/unless}}", "u"},
		{"{{#if empty}}1{{else if name}}2{{else}}3{{/if}}", "2"},
		{"{{#if empty}}1{{else if missing}}2{{else}}3{{/if}}", "3"},
		{"{{#each list}}{{@index}}{{this}}{{#if @first}}F{{/if}}{{#if @last}}L{{/if}},{{/each}}", "0aF,1b,2cL,"},
		{"{{#each map}}{{@key}}={{this.[1]}};{{/each}}", "a.txt=a.txt;z.txt=dir\\z.txt;"},
		{"{{#each map}}{{no-escape @key}}{{/each}}", "a.txtz.txt"},
		{"{{#each nothing}}x{{else}}none{{/each}}", "none"},
		{"{{#each list as |item i|}}{{i}}:{{item}} {{/each}}", "0:a 1:b 2:c "},
		{"{{#each assoc as |a|}}{{#each a.ext as |ext|}}{{or a.name ext}}/{{ext}} {{/each}}{{/each}}", "Image/png Image/jpg txt/txt "},
		{"{{#with obj.inner}}{{x}}{{../name}}{{@root.name}}{{/with}}", "XDemoDemo"},
		{"{{#with (upper name) as |u|}}{{u}}{{/with}}", "DEMO"},
		{"{{#with missing}}x{{else}}w{{/with}}", "w"},
		{"{{upper name}} {{upper \"lit\"}} {{lookup obj.inner \"x\"}}", "DEMO LIT X"},
		{"{{#obj}}{{flag}}{{/obj}}{{^empty}}inv{{/empty}}", "trueinv"},
		{"{{! comment }}{{!-- long }} comment --}}x", "x"},
		{`\{{name}} \\{{name}}`, `{{name}} \Demo`},
		{`C:\\{{name}}`, `C:\Demo`},
		{"a  {{~name~}}  b", "aDemob"},
		{"{{#each list ~}}\n  {{this}}\n{{~/each}}", "abc"},
		{"<\n  {{#if name}}\n  in\n  {{/if}}\n>\n", "<\n  in\n>\n"},
		{"{{#each list}}\n{{this}}\n{{/each}}\n", "a\nb\nc\n"},
		{"1 {{zero}} {{obj.flag}}", "1 0 true"},
	}
	for _, c := range cases {
		got, err := Render(c.tpl, data, esc, upper, or, raw)
		if err != nil || got != c.want {
			t.Errorf("Render(%q) = %q, %v; want %q", c.tpl, got, err, c.want)
		}
	}
	for _, bad := range []string{
		"{{#if name}}", "{{/if}}", "{{#if name}}{{/unless}}", "{{#nope x}}{{/nope}}", "{{nope x}}",
		"{{#if}}{{/if}}", "{{name", "{{> partial}}", "{{#if a}}{{else}}{{else}}{{/if}}", "{{#each list as |x}}{{/each}}",
		`{{upper "open}}`, "{{(upper name}}",
	} {
		if _, err := Render(bad, data, upper); err == nil {
			t.Errorf("Render(%q) accepted", bad)
		}
	}
}

func TestSafeStringSkipsEscape(t *testing.T) {
	esc := WithEscape(func(s string) string { return strings.ReplaceAll(s, "$", "$$") })
	safe := WithHelper("safe", func(p []any, _ map[string]any) (any, error) { return SafeString(Stringify(p[0])), nil })
	plain := WithHelper("plain", func(p []any, _ map[string]any) (any, error) { return Stringify(p[0]), nil })
	got, err := Render("{{safe v}} {{plain v}} {{#with (safe v) as |s|}}{{s}}{{/with}} {{#if (safe e)}}x{{else}}empty{{/if}}",
		map[string]any{"v": "a$b", "e": ""}, esc, safe, plain)
	// A SafeString passed on (here through a block param) is again an ordinary string.
	if want := "a$b a$$b a$$b empty"; err != nil || got != want {
		t.Fatalf("Render = %q, %v; want %q", got, err, want)
	}
}
