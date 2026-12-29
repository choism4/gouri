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

func TestShortcutSetup(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, `[package]
name="keys"
version="1.0.0"
[dependencies]
tauri-plugin-global-shortcut="=2.4.1"
`, `
 use tauri_plugin_global_shortcut::GlobalShortcutExt;
 const KEY:&str="Ctrl+K";
 fn main(){tauri::Builder::default().plugin(tauri_plugin_global_shortcut::Builder::new().build())
 .setup(|app| {
 app.global_shortcut().register(KEY)?;
 app.handle().global_shortcut().register_multiple(vec!["Ctrl+J","F7"])?;
 if app.global_shortcut().is_registered("F7"){
    app.global_shortcut().unregister_multiple(["F7",KEY]).expect("remove");
 } else {let _=app.global_shortcut().unregister(KEY);}
 if !app.handle().global_shortcut().is_registered("F1"){app.global_shortcut().unregister_all()?;}
 Ok(())}).run(tauri::generate_context!()).unwrap()}
 `)
	last := -1
	for _, want := range []string{`tauriplugin.RegisterShortcut(app, "Ctrl+K", nil)`, `tauriplugin.RegisterShortcuts(app, []string{"Ctrl+J", "F7"}, nil)`, `tauriplugin.IsShortcutRegistered(app, "F7")`, `tauriplugin.UnregisterShortcuts(app, []string{"F7", "Ctrl+K"})`, `_ = tauriplugin.UnregisterShortcut(app, "Ctrl+K")`, `tauriplugin.IsShortcutRegistered(app, "F1")`, `tauriplugin.UnregisterAllShortcuts(app)`} {
		i := strings.Index(main, want)
		if i <= last {
			t.Errorf("missing or misplaced %s: %v", want, r.Warnings)
		}
		last = i
	}
	vetGenerated(t, r.OutputDir)
}

func TestShortcutSetupDefersUnknownOperations(t *testing.T) {
	for _, unknown := range []string{
		"app.global_shortcut().register_multiple(vec![dynamic()])?;",
		"other.global_shortcut().unregister_all()?;",
		"app.global_shortcut().register(KEY).map_err(transform)?;",
		`let result=app.global_shortcut().unregister("F11");`,
		"if app.global_shortcut().is_registered(name){app.global_shortcut().unregister_all()?;}",
		`if app.global_shortcut().is_registered("F11") && ready(){app.global_shortcut().unregister_all()?;}`,
	} {
		main, _ := migrateShortcuts(t, `fn main(){tauri::Builder::default().plugin(tauri_plugin_global_shortcut::Builder::new().build()).setup(|app|{
 app.global_shortcut().register("F11")?;
 `+unknown+`Ok(())}).run(tauri::generate_context!()).unwrap()}`)
		if strings.Contains(main, "tauriplugin.RegisterShortcut(") {
			t.Errorf("partial setup for %s", unknown)
		}
	}
}
