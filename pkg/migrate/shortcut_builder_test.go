package migrate

import (
	"strings"
	"testing"
)

func migrateShortcuts(t *testing.T, source string) (string, string) {
	t.Helper()
	report, main := pluginApp(t, `{"identifier":"org.example.editor"}`, `[package]
name="editor"
version="1.0.0"
[dependencies]
tauri-plugin-global-shortcut="2"
`, source)
	return main, strings.Join(report.Warnings, "\n")
}

func TestMigrateGlobalShortcutBuilder(t *testing.T) {
	main, warnings := migrateShortcuts(t, `
	use tauri_plugin_global_shortcut::Builder as Keys;
	const FIRST:&str="CommandOrControl+Shift+K";
	fn main() -> Result<(),Box<dyn std::error::Error>> {
		let plugin=Keys::new()
			.with_shortcut(FIRST)?
			.with_shortcuts(["Alt+1","Control+F7",]).expect("shortcuts")
			.with_shortcut(r#"Shift+Alt+KeyZ"#).unwrap()
			.build();
		tauri::Builder::default().plugin(plugin).run(tauri::generate_context!())?;
		Ok(())
	}
	`)
	want := `tauriplugin.GlobalShortcut(tauriplugin.Shortcuts("CommandOrControl+Shift+K"), tauriplugin.Shortcuts("Alt+1", "Control+F7"), tauriplugin.Shortcuts("Shift+Alt+KeyZ"))`
	if !strings.Contains(main, want) || strings.Contains(warnings, "with a Builder") || strings.Contains(warnings, "OnShortcut") {
		t.Errorf("missing %s or unexpected warning: %s", want, warnings)
	}
}

func TestMigrateShortcutsAtSetup(t *testing.T) {
	main, warnings := migrateShortcuts(t, `
	fn run() {
		tauri::Builder::default().setup(|app| {
			#[cfg(desktop)]
			{
				app.handle().plugin(tauri_plugin_global_shortcut::Builder::new()
					.with_shortcuts(["ctrl+shift+k","alt+1"])?
					.with_handler(|app,key,event|{ perform(app,key,event); })
					.build(),)?;
			}
			Ok(())
		});
	}
	`)
	if !strings.Contains(main, `tauriplugin.GlobalShortcut(tauriplugin.Shortcuts("ctrl+shift+k", "alt+1"))`) ||
		!strings.Contains(warnings, "tauriplugin.OnShortcut") || strings.Contains(warnings, "with a Builder") {
		t.Errorf("missing shortcut or callback warning: %s", warnings)
	}
}

func TestMigrateAmbiguousShortcutBuilder(t *testing.T) {
	for _, code := range []string{
		`fn run(){let keys=KEYS;}`,
		`fn run(){if enabled { b.plugin(KEYS); }}`,
		`fn run(){let mut plugin=KEYS; plugin=other(); b.plugin(plugin);}`,
		`fn run(){let plugin=KEYS; if enabled{ b.plugin(plugin); }}`,
		`fn run(){#[cfg(target_os="linux")] b.plugin(KEYS);}`,
		`fn run(){b.plugin(tauri_plugin_global_shortcut::Builder::new().with_shortcuts(["Ctrl+A",get_key()])?.build());}`,
		`fn run(){b.plugin(tauri_plugin_global_shortcut::Builder::new().with_shortcut("Ctrl+A").unwrap_or_default().build());}`,
		`fn run(){b.setup(|app|{if enabled{app.handle().plugin(KEYS)?;}Ok(())});}`,
		`fn start_if_needed(){ b.plugin(KEYS); }`,
	} {
		src := strings.ReplaceAll(code, "KEYS", `tauri_plugin_global_shortcut::Builder::new().with_shortcut("Alt+Z")?.build()`)
		main, warnings := migrateShortcuts(t, src)
		if strings.Contains(main, "tauriplugin.Shortcuts(") || !strings.Contains(warnings, "tauri_plugin_global_shortcut with a Builder") {
			t.Errorf("ambiguous registration in %s: %s", src, warnings)
		}
	}
}
