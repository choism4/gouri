package migrate

import (
	"strings"
	"testing"
)

func TestRustStringTokens(t *testing.T) {
	for input, want := range map[string]string{
		`""`:                               "",
		`"\0\x41\'\"\\\n\r\t\012"`:         "\x00A'\"\\\n\r\t\x0012",
		`"\u{1f_4ac}\u{00_41_}\u{10FFFF}"`: "💬A\U0010ffff",
		"\"A\\\r\n  \t\n  B\r\nC\"":        "AB\nC",
		"\"A\\\n\u00a0B\"":                 "A\u00a0B",
		`r"\\ \u{1234}"`:                   `\\ \u{1234}`,
		`r##"a"#b"##`:                      `a"#b`,
		"r#\"서울\r\n한국\"#":                  "서울\n한국",
	} {
		if got, ok := decodeRustString(input); !ok || got != want {
			t.Errorf("%q: got %q (%t), want %q", input, got, ok, want)
		}
	}
	for _, input := range []string{
		`"a" + "b"`, `r"a" + r"b"`, `r#"left"# + r#"right"#`, `b"bytes"`, `br"raw"`,
		`"\a"`, `"\x0"`, `"\x80"`, `"\xGG"`, `"\u{}"`, `"\u{_01}"`, `"\u{d800}"`, `"\u{110000}"`, `"\u{0000041}"`, `"\u{a"`, `"\u1234"`,
		`"a\"`, `r##"a"#`, "\"a\rb\"", "\"\xff\"", `r` + strings.Repeat("#", 256) + `""` + strings.Repeat("#", 256),
	} {
		if got, ok := decodeRustString(input); ok {
			t.Errorf("accepted %q as %q", input, got)
		}
	}
}

func TestRustStringSetup(t *testing.T) {
	const source = `fn main(){
 tauri::Builder::default().setup(|app| {
  tauri::WebviewWindowBuilder::new(app,"pa\x6eel",tauri::WebviewUrl::App("pa\u{6e}el.html".into()))
   .initialization_script("window.order = [\'\u{1f_4ac} - \
          comments // , ) \x41\'];")
   .initialization_script_for_all_frames("window.order = window.order || [];
window.order.push('all-\u{00_41_}');")
   .title("\u{c124}\u{C815} \'💬\' \
          \x57orkspace")
   .build()?;
  Ok(())
 }).run(tauri::generate_context!()).unwrap();
}`
	report, main := pluginApp(t, `{"identifier":"org.example.windows"}`, `[package]
name="quoted"
version="1.0.0"
[dependencies]
tauri="2"
`, source)
	for _, want := range []string{
		`gourirt.NewWebviewWindowBuilder(app, "panel", "panel.html")`,
		`"window.order = ['💬 - comments // , ) A'];"`,
		`"window.order = window.order || [];\nwindow.order.push('all-A');"`,
		`.Title("설정 '💬' Workspace").Build()`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s, warnings %v", want, report.Warnings)
		}
	}
}
