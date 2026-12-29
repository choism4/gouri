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

func TestShortcutCallbacks(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, `[package]
name="keys"
version="1.0.0"
[dependencies]
tauri-plugin-global-shortcut="=2.4.1"
`, `
 use tauri::{Emitter,Manager};
 use tauri_plugin_global_shortcut::{GlobalShortcutExt,ShortcutState as State};
 fn main(){tauri::Builder::default().plugin(tauri_plugin_global_shortcut::Builder::new().with_handler(move |app,key,event|{
 app.emit("all",("group",key.to_string(),event.id,event.state()==State::Pressed)).unwrap();
 }).build()).setup(|app|{
 app.global_shortcut().on_shortcut("F5",|handle,key,e|{
 if e.state()==State::Released{handle.emit("release",e.id).unwrap();}else{let _=handle.emit("hit",key.to_string());}
 })?;
 app.handle().global_shortcut().on_shortcuts(["F6","F7"],move |app,shortcut,event|{
 if event.state()!=State::Released{if let Some(w)=app.get_webview_window("main"){
 w.show().unwrap();
 w.emit("shortcut",serde_json::json!({"key":shortcut.to_string(),"id":event.id})).unwrap();
 }}
 })?;
 Ok(())}).run(tauri::generate_context!()).unwrap()}
 `)
	for _, want := range []string{`tauriplugin.OnShortcutEvent(func(`, `app.Emit("all", []any{"group", shortcut.Shortcut, shortcut.ID, shortcut.Pressed})`, `tauriplugin.RegisterShortcutEvents(app, []string{"F5"}`, `if !shortcut.Pressed {`, `app.Emit("release", shortcut.ID)`, `app.Emit("hit", shortcut.Shortcut)`, `tauriplugin.RegisterShortcutEvents(app, []string{"F6", "F7"}`, `if shortcut.Pressed {`, `window.Show()`, `window.Emit("shortcut", map[string]any{"key": shortcut.Shortcut, "id": shortcut.ID})`} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s: %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}
func TestUnknownShortcutCallbacks(t *testing.T) {
	for _, body := range []string{
		`if event.state()==other::ShortcutState::Pressed{app.emit("hit",key.to_string()).unwrap();}`,
		`if event.state()==ShortcutState::Pressed && enabled(){app.emit("hit",key.to_string()).unwrap();}`,
		`app.emit("hit",key.to_string()).unwrap();side_effect();`,
		`app.emit("hit",other.id).unwrap();`,
		`if let Some(key)=app.get_webview_window("main"){key.emit("hit",key.to_string()).unwrap();}`,
	} {
		main, warnings := migrateShortcuts(t, `use tauri_plugin_global_shortcut::ShortcutState;
 fn main(){tauri::Builder::default().plugin(tauri_plugin_global_shortcut::Builder::new().with_shortcut("F4").unwrap().with_handler(|app,key,event|{`+body+`}).build()).run(tauri::generate_context!()).unwrap()}`)
		if strings.Contains(main, "tauriplugin.OnShortcutEvent(") || !strings.Contains(main, `tauriplugin.Shortcuts("F4")`) || !strings.Contains(warnings, "tauriplugin.OnShortcut") {
			t.Errorf("callback partially migrated: %s", body)
		}
	}
}

func TestTypedShortcutSetup(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, `[package]
name="typed"
version="1.0.0"
[dependencies]
tauri-plugin-global-shortcut="=2.4.1"
`, `use tauri_plugin_global_shortcut::{Code as K,Modifiers as M,Shortcut as Key,ShortcutState as S,GlobalShortcutExt};
 use tauri::Emitter;
 fn main(){tauri::Builder::default().plugin(tauri_plugin_global_shortcut::Builder::new()
 .with_shortcuts([Key::new(Some(M::CONTROL|M::SHIFT),K::KeyK),Key::new(None,K::F7)]).unwrap()
 .with_handler(|app,key,event|{
 if event.state==S::Pressed&&key.matches(M::SHIFT | M::CONTROL,K::KeyK){let _=app.emit("keys","cmd");}
 if key.matches(M::empty(),K::F7){let _=app.emit("keys",event.id);}
 }).build()).setup(|app|{
 app.global_shortcut().register(Key::new(Some(M::ALT),K::Digit1))?;
 app.global_shortcut().on_shortcut(Key::new(Some(M::SHIFT|M::ALT),K::KeyZ),move |app,key,_|{let _=app.emit("trigger",key.to_string());})?;
 app.global_shortcut().unregister_multiple([Key::new(None,K::F7)])?;
 Ok(())}).run(tauri::generate_context!()).unwrap()}
 `)
	for _, want := range []string{`tauriplugin.Shortcuts("shift+control+KeyK", "F7")`, `if shortcut.Pressed && shortcut.Shortcut == "shift+control+KeyK"`, `if shortcut.Shortcut == "F7"`, `tauriplugin.RegisterShortcut(app, "alt+Digit1", nil)`, `tauriplugin.RegisterShortcutEvents(app, []string{"shift+alt+KeyZ"}`, `tauriplugin.UnregisterShortcuts(app, []string{"F7"})`} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s: %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestTypedShortcutDoesNotAssumeKeyNames(t *testing.T) {
	for _, expr := range []string{
		"key.matches(Modifiers::CONTROL,foreign::Code::KeyK)",
		"key.matches(Modifiers::CONTROL|extra(),Code::KeyK)",
		"key.matches(Modifiers::CONTROL,Code::K)",
		"key.matches(Modifiers::ALT,Code::F7)||allow()",
		"other.matches(Modifiers::ALT,Code::F7)",
	} {
		main, warnings := migrateShortcuts(t, `use tauri_plugin_global_shortcut::{Modifiers,Code};
 fn main(){tauri::Builder::default().plugin(tauri_plugin_global_shortcut::Builder::new().with_shortcut("F7").unwrap().with_handler(|app,key,event|{if `+expr+`{app.emit("hit",key.to_string()).unwrap();}}).build()).run(tauri::generate_context!()).unwrap()}`)
		if strings.Contains(main, "tauriplugin.OnShortcutEvent(") || !strings.Contains(warnings, "tauriplugin.OnShortcut") {
			t.Errorf("unresolved guard: %s", expr)
		}
	}
}

func TestShortcutStateMatch(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, `[package]
name="hotkeys"
version="1.0.0"
[dependencies]
tauri-plugin-global-shortcut="2"
`, `use tauri_plugin_global_shortcut::{Shortcut as Key,Modifiers,Code,ShortcutState as Phase,GlobalShortcutExt};
 use tauri::Emitter;
 fn main(){tauri::Builder::default().plugin(tauri_plugin_global_shortcut::Builder::new().build()).setup(|app|{
 let keys=app.handle().global_shortcut();
 let ctrl=Key::new(Some(Modifiers::CONTROL),Code::F7);
 let other=Key::new(None,Code::F8);
 keys.on_shortcuts([ctrl,other],move|app,key,event|{
 if key==&ctrl{match event.state(){
 Phase::Pressed=>{app.emit("start",event.id).unwrap();}
 Phase::Released=>{let _=app.emit("end",key.to_string());}
 }}
 if *key==other{match event.state{Phase::Released=>app.emit("only","release").unwrap(),_=>{}}}
 })?;
 if keys.is_registered(other){keys.unregister(other)?;}
 Ok(())}).run(tauri::generate_context!()).unwrap()}
 `)
	for _, want := range []string{`tauriplugin.RegisterShortcutEvents(app, []string{"control+F7", "F8"}`, `if shortcut.Shortcut == "control+F7"`, `if shortcut.Pressed {`, `app.Emit("start", shortcut.ID)`, `app.Emit("end", shortcut.Shortcut)`, `if shortcut.Shortcut == "F8"`, `app.Emit("only", "release")`, `tauriplugin.IsShortcutRegistered(app, "F8")`, `tauriplugin.UnregisterShortcut(app, "F8")`} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s: %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestShortcutStateMatchRequiresKnownArms(t *testing.T) {
	for _, statement := range []string{
		`match event.state(){ShortcutState::Pressed=>{let _=app.emit("hit",event.id);},_=>{side_effect();}}`,
		`match event.state(){ShortcutState::Pressed if ready()=>{let _=app.emit("hit",event.id);},_=>{}}`,
		`match event.state(){other::State::Pressed=>{let _=app.emit("hit",event.id);},_=>{}}`,
		`if shortcut==&foreign{app.emit("hit",event.id).unwrap();}`,
		`if let Some(keys)=app.get_webview_window("main"){keys.show().unwrap();}`,
	} {
		main, _ := migrateShortcuts(t, `use tauri_plugin_global_shortcut::{ShortcutState,GlobalShortcutExt};
 fn main(){tauri::Builder::default().plugin(tauri_plugin_global_shortcut::Builder::new().build()).setup(|app|{
 let keys=app.global_shortcut();keys.on_shortcut("F7",|app,shortcut,event|{`+statement+`})?;
 Ok(())}).run(tauri::generate_context!()).unwrap()}`)
		if strings.Contains(main, "tauriplugin.RegisterShortcutEvents(") {
			t.Errorf("unexpected conversion of %s", statement)
		}
	}
}
