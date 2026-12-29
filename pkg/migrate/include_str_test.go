package migrate

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestSetupScriptSources(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, "src-tauri")
	put := func(relative, text string) {
		t.Helper()
		path := filepath.Join(project, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const header = "\ufeffwindow.order = ['first'];\r\n"
	const frame = "window.ready = '준비';\n"
	put("src/logic/boot.mjs", header)
	put("src/frame.js", frame)
	put("src/bad.cjs", "\xff")
	put("src/other.txt", frame)
	put("../outside.js", frame)
	put("src/logic/mod.rs", `pub const BOOT: &'static str = include_str!("boot.mjs");
pub const TITLE: &str = "메뉴 \u{1f4ac}";
pub const LABEL: &str = "pan\x65l";
pub const PAGE: &str = r#"sub/page.html"#;
#[cfg(test)]
pub const TEST: &str = include_str!("boot.mjs");
`)
	const source = `mod logic;
use logic::{BOOT, TITLE as NAME};
fn main(){
 tauri::Builder::default().setup(|app| {
    tauri::WebviewWindowBuilder::new(app,logic::LABEL,tauri::WebviewUrl::App(logic::PAGE.into()))
       .title(NAME)
       .initialization_script(BOOT)
       .initialization_script_for_all_frames(include_str!(r#"frame.js"#,))
       .build()?;
    Ok(())
 }).run(tauri::generate_context!()).unwrap();
}`
	for _, arg := range []string{"BOOT", `logic::TEST`, `include_str!("bad.cjs")`, `include_str!("other.txt")`, `include_str!("../../outside.js")`, `include_str!("missing.js")`, `include_str!(derive_path!())`, `include_str!("frame.js").to_string() + "x"`} {
		t.Run(arg, func(t *testing.T) {
			put("src/main.rs", strings.Replace(source, "(BOOT)", "("+arg+")", 1))
			result, err := scanRustProject(project, false, true)
			if err != nil {
				t.Fatal(err)
			}
			plan := result.setupWindows
			code := plan.option()
			if arg != "BOOT" {
				if !plan.manual || code != "" {
					t.Fatalf("partial setup for %s: %s", arg, code)
				}
				return
			}
			for _, want := range []string{`"panel"`, `"sub/page.html"`, `.Title("메뉴 💬")`, `.InitializationScript(` + strconv.Quote(header) + `)`, `.InitializationScriptForAllFrames(` + strconv.Quote(frame) + `)`} {
				if !strings.Contains(code, want) {
					t.Errorf("missing %q in %s", want, code)
				}
			}
		})
	}
}
