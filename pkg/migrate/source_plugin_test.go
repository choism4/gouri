package migrate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSourcePluginGeneratedBindings(t *testing.T) {
	report, main := pluginApp(t, conf2(""), `[package]
name="app"
version="1.0.0"
[dependencies]
tauri = "2"`, `
use tauri::plugin::Builder as Extension;
const NOTES:&str="notes";
mod notes {
  #[tauri::command]
  pub async fn read(file_id:u32) -> u32 {file_id}
}
#[tauri::command]
fn read(index:String)->String{index}
#[tauri::command]
fn flush(request:tauri::ipc::Request<'_>){}
fn run() {
 let local=Extension::new(NOTES)
   .js_init_script_on_all_frames(r#"window.notes = { mode: "native" };"#)
   .setup(|_app,_api|Ok(()))
   .invoke_handler(tauri::generate_handler![#![plugin(notes)] notes::read,flush])
   .build();
 tauri::Builder::default()
   .plugin(local)
   .plugin(tauri::plugin::Builder::<tauri::Wry,()>::new("archive")
       .invoke_handler(tauri::generate_handler![flush]).build())
   .invoke_handler(tauri::generate_handler![read])
   .run(tauri::generate_context!()).unwrap();
}`)
	var got []string
	for _, c := range report.Commands {
		got = append(got, c.Name)
	}
	if want := []string{"plugin:archive|flush", "plugin:notes|flush", "plugin:notes|read", "read"}; !slices.Equal(got, want) {
		t.Fatalf("got %v want %v warnings %v", got, want, report.Warnings)
	}
	if !strings.Contains(main, "WithTauriPlugins(MigratedPlugins(backend)...") || strings.Contains(main, `"plugin:notes|read"`) {
		t.Fatal("missing plugin registration or command added to app dispatch")
	}
	b, err := os.ReadFile(filepath.Join(report.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	app, plugins, ok := strings.Cut(string(b), "func MigratedPlugins(")
	if !ok || !strings.Contains(app, `target.Bind("read"`) || strings.Contains(app, `"flush"`) || strings.Contains(app, "fileId") {
		t.Fatal("app and plugin bindings crossed")
	}
	if strings.Index(plugins, `NewPluginBuilder("notes")`) > strings.Index(plugins, `NewPluginBuilder("archive")`) {
		t.Fatal("registration order changed")
	}
	for _, want := range []string{`NewPluginBuilder("notes")`, `NewPluginBuilder("archive")`, `target.JSInitScriptOnAllFrames(`, `target.BindAsync("read",`, `request.Args("read")`, `tauricmd.NewRequest(ctx, "flush", payload)`, "port setup on this plugin builder"} {
		if !strings.Contains(plugins, want) {
			t.Errorf("missing %s", want)
		}
	}
	if !strings.Contains(strings.Join(report.Warnings, "\n"), `port plugin "notes" callbacks (setup)`) {
		t.Errorf("missing setup warning %v", report.Warnings)
	}
	vetGenerated(t, report.OutputDir)
}

func TestSourcePluginUnknownRegistration(t *testing.T) {
	for _, expr := range []string{
		`let unused=tauri::plugin::Builder::new("x").invoke_handler(tauri::generate_handler![hidden]).build();`,
		`if enabled { app.plugin(tauri::plugin::Builder::new("x").invoke_handler(tauri::generate_handler![hidden]).build()); }`,
		`app.plugin(tauri::plugin::Builder::new(name()).invoke_handler(tauri::generate_handler![hidden]).build());`,
	} {
		raw := parseRustSourceRaw("src/main.rs", `#[tauri::command] fn hidden(){}
    #[tauri::command] fn visible(){}
    fn main(){`+expr+`app.invoke_handler(tauri::generate_handler![visible]);}`, false)
		resolveSourcePlugins(&raw, t.TempDir())
		selectRegisteredCommands(&raw)
		if len(raw.commands) != 1 || raw.commands[0].cmd.Name != "visible" || !strings.Contains(strings.Join(raw.warnings, "\n"), "plugin registration") {
			t.Errorf("unexpected commands %v or warnings %v for %s", raw.commands, raw.warnings, expr)
		}
	}
}
