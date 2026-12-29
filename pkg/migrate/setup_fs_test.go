package migrate

import (
	"strings"
	"testing"
)

const setupFSCargo = setupActionsCargo + `tauri-plugin-fs = "2"
`

func scopeSource(body string) string {
	return `use tauri_plugin_fs::FsExt;use tauri::Manager;
 fn main(){tauri::Builder::default().plugin(tauri_plugin_fs::init())
 .setup(|app|{` + body + `Ok(())}).run(tauri::generate_context!()).unwrap()}`
}

func TestSetupFSScope(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupFSCargo, scopeSource(`
 let window=app.get_webview_window("main").unwrap();
 let owner=app.handle();
 let path=owner.path().app_data_dir()?.join("draft");
 let scope=owner.fs_scope();
 scope.allow_directory(&path,true)?;
 scope.forbid_file(path.join("blocked"))?;
 if scope.is_allowed(path.join("read.txt")) && scope.is_forbidden(path.join("blocked")) {
  window.set_title("Draft")?;
 } else {
  app.fs_scope().forbid_directory(&path,true)?;
 }
 app.fs_scope().allow_file(app.path().resource_dir()?.join("text").join("페이지.txt")).expect("add page");
 `))
	for _, part := range []string{`tauriplugin.FSScope(app)`, `gourirt.PathFor(app)`, `.AppDataDir()`, `.ResourceDir()`, `.AllowDirectory(`, `.ForbidFile(`, `.ForbidDirectory(`, `.IsAllowed(`, `.IsForbidden(`, `.SetTitle("Draft")`, `"text", "페이지.txt"`} {
		if !strings.Contains(main, part) {
			t.Fatalf("missing %s, warnings %v", part, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupFSScopeRequiresCompleteCallback(t *testing.T) {
	for _, body := range []string{
		`s.forbid_file(runtime_file())?;`,
		`s.forbid_directory("/local/private",get_recursive())?;`,
		`s.forbid_file(app.path().app_data_dir()?.join(name))?;`,
		`if s.is_allowed("/local") && external() { s.forbid_file("/local/a")?; }`,
		`let s=other.fs_scope();s.forbid_directory("/local",true)?;`,
		`if let Some(s)=app.get_webview_window("tools"){s.show()?;}`,
		`s.forbid_file("/local/x").map_err(convert)?;`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupFSCargo, scopeSource(`let s=app.fs_scope();s.allow_directory("/local",true)?;`+body))
		if strings.Contains(main, "tauriplugin.FSScope(") || !strings.Contains(strings.Join(r.Warnings, " "), "port the Rust setup callback") {
			t.Fatalf("accepted partial scope %s or omitted warning: %v", body, r.Warnings)
		}
	}
}
