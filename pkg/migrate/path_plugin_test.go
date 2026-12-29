package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func libraryPluginFiles() map[string]string {
	return map[string]string{
		"src-tauri/tauri.conf.json": conf2(""),
		"src-tauri/Cargo.toml": `[package]
name="app"
version="1.0.0"
[dependencies]
tauri="2"
book={package="tauri-plugin-library",path="../plugins/library"}`,
		"src-tauri/src/main.rs": `
 #[tauri::command] fn read(name:String)->String{name}
 fn main(){tauri::Builder::default()
  .plugin(book::init())
  .invoke_handler(tauri::generate_handler![read])
  .run(tauri::generate_context!()).unwrap();}`,
		"src-tauri/capabilities/main.json": `{"identifier":"main","windows":["main"],"permissions":["library:default"]}`,
		"plugins/library/Cargo.toml": `[package]
name="tauri-plugin-library"
links="tauri-plugin-library"
version="0.1.0"
[build-dependencies]
tauri-plugin={version="2",features=["build"]}
[dependencies]
tauri="2"`,
		"plugins/library/build.rs": `const COMMANDS: &[&str]=&["read","get_info","delete"];
 fn main(){
 tauri_plugin::Builder::new(COMMANDS)
   .android_path("android")
   .global_api_script_path("./api-iife.js").try_build().unwrap();
 }`,
		"plugins/library/permissions/default.toml": `[default]
description="Read books"
permissions=["allow-get-info","read-books"]
[[permission]]
identifier="read-books"
commands.allow=["read"]
scope.allow=[{id=7}]`,
		"plugins/library/api-iife.js": `window.__TAURI__.library={}`,
		"plugins/library/src/init.js": `window.libraryReady=true;`,
		"plugins/library/src/lib.rs": `
 use tauri::{Runtime,plugin::{Builder,TauriPlugin}};
 mod commands;
 pub fn init<R:Runtime>()->TauriPlugin<R>{
    Builder::new("library").js_init_script(include_str!("init.js"))
    .invoke_handler(tauri::generate_handler![crate::commands::read,commands::get_info,commands::delete]).build()
 }`,
		"plugins/library/src/commands.rs": `
 use tauri::ipc::GlobalScope;
 #[derive(serde::Deserialize)]
 #[serde(rename_all="camelCase")]
 pub struct Entry {pub item_id:u32}
 #[tauri::command] pub async fn read(entry:Entry,g:GlobalScope<serde_json::Value>)->u32{entry.item_id}
 #[tauri::command] pub fn get_info()->i32{2}
 #[tauri::command] pub fn delete()->bool{true}
 `,
		"plugins/library/src/bin/other.rs": `
 #[tauri::command] fn standalone(){}
 fn main(){app.invoke_handler(tauri::generate_handler![standalone]);}`,
	}
}

func TestPathPluginRegistration(t *testing.T) {
	policy, cfg, warnings, out := migrated(t, libraryPluginFiles())
	if strings.Contains(warnings, "no counterpart") || strings.Contains(warnings, "cannot determine") {
		t.Error(warnings)
	}
	for name, want := range map[string]bool{"plugin:library|read": true, "plugin:library|get_info": true, "plugin:library|delete": false, "read": true} {
		if got := allows(policy, name); got != want {
			t.Errorf("%s allowed=%v", name, got)
		}
	}
	if len(cfg.App.Security.InlinedPlugins) != 1 || cfg.App.Security.InlinedPlugins["library"] == nil || len(cfg.App.Security.AppPermissions) != 0 {
		t.Fatal("missing or mixed permission manifests")
	}
	scope, err := policy.AuthorizeScoped("main", "gouri://localhost", "", "plugin:library|read")
	if err != nil || scope == nil || len(scope.Allow) != 1 || !strings.Contains(string(scope.Allow[0]), `"id":7`) {
		t.Fatal("scope", scope, err)
	}
	main, err := os.ReadFile(filepath.Join(out, "main.go"))
	if err != nil || !strings.Contains(string(main), `GlobalAPIScript("window.__TAURI__.library={}")`) || !strings.Contains(string(main), "MigratedPlugins(backend)") {
		t.Fatalf("guest bundle and registration: %v %s", err, warnings)
	}
	data, err := os.ReadFile(filepath.Join(out, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	app, plugin, ok := strings.Cut(string(data), "func MigratedPlugins(")
	if !ok || !strings.Contains(app, `target.Bind("read"`) || strings.Contains(app, `"delete"`) || strings.Contains(string(data), "standalone") {
		t.Fatal("crate boundaries lost")
	}
	for _, want := range []string{`NewPluginBuilder("library")`, `JSInitScript("window.libraryReady=true;")`, `target.BindAsync("read"`, `target.Bind("get_info"`, `target.Bind("delete"`, `GlobalScopeFromContext[any](ctx, "library")`, `plugins/library/src/commands.rs`} {
		if !strings.Contains(plugin, want) {
			t.Errorf("missing %q, %s", want, warnings)
		}
	}
	if !strings.Contains(app, `json:"itemId"`) {
		t.Fatal("plugin argument type missing")
	}
}

func TestPathPluginGuestOnly(t *testing.T) {
	files := libraryPluginFiles()
	files["src-tauri/src/main.rs"] = strings.Replace(files["src-tauri/src/main.rs"], ".plugin(book::init())", "", 1)
	_, _, _, out := migrated(t, files)
	for _, file := range []string{"main.go", "backend_migrated.go"} {
		data, err := os.ReadFile(filepath.Join(out, file))
		if err != nil {
			t.Fatal(err)
		}
		s := string(data)
		if file == "main.go" && !strings.Contains(s, "GuestOnly(") || strings.Contains(s, "MigratedPlugins(") || strings.Contains(s, "window.libraryReady") || strings.Contains(s, `target.Bind("delete"`) {
			t.Fatalf("%s installed an unregistered plugin or dropped the linked JS", file)
		}
	}
}

func TestPathPluginRequiresStaticLocalBuild(t *testing.T) {
	for _, code := range []string{
		`fn unused(){tauri_plugin::Builder::new(&["unregistered"]).build();} fn main(){}`,
		`fn main(){if enabled {tauri_plugin::Builder::new(&["conditional"]).build()}}`,
		`fn main(){tauri_plugin::Builder::new(dynamic()).build();}`,
		`fn main(){tauri_plugin::Builder::new(&[]).global_api_script_path("../api-iife.js").build();}`,
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "build.rs"), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		p := pathPlugin{dir: dir}
		err = p.build(root, nil)
		root.Close()
		if err == nil || p.permissions != nil || p.global != "" {
			t.Errorf("unexpected build: %s", code)
		}
	}
}

func TestPathPluginUnrelatedCommandsStayPrivate(t *testing.T) {
	files := libraryPluginFiles()
	files["src-tauri/src/main.rs"] = `fn main(){tauri::Builder::default().invoke_handler(dynamic()).run(tauri::generate_context!()).unwrap();}`
	files["plugins/library/src/lib.rs"] = `mod commands;`
	_, _, _, out := migrated(t, files)
	data, err := os.ReadFile(filepath.Join(out, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "target.Bind") {
		t.Fatalf("exposed a dependency command as an application command")
	}
}
