package migrate

import (
	"regexp"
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

const scopeAssetConfig = `{"identifier":"org.example.preview","app":{"security":{"assetProtocol":{"enable":true,"scope":[]}}}}`

func TestSetupFSAndAssetScopes(t *testing.T) {
	r, main := pluginApp(t, scopeAssetConfig, setupFSCargo, scopeSource(`
 let previews=app.asset_protocol_scope();
 let files=app.fs_scope();
 let dir=app.path().app_data_dir()?.join("draft");
 previews.allow_file(dir.join("a.txt"))?;
 files.allow_file(dir.join("b.txt"))?;
 previews.forbid_file(dir.join("b.txt"))?;
 `))
	for _, part := range []string{
		`fileScope1, err := tauriplugin.AssetProtocolScope(app)`,
		`fileScope2, err := tauriplugin.FSScope(app)`,
		`fileScope1.AllowFile(gourirt.JoinPath(filePath3, "a.txt"))`,
		`fileScope2.AllowFile(gourirt.JoinPath(filePath3, "b.txt"))`,
		`fileScope1.ForbidFile(gourirt.JoinPath(filePath3, "b.txt"))`,
	} {
		if !strings.Contains(main, part) {
			t.Fatalf("missing %s, warnings %v", part, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupFSAssetScopeWithoutFilePlugin(t *testing.T) {
	cargo := strings.Replace(setupActionsCargo, `tauri="2"`, `tauri={version="2",features=["protocol-asset"]}`, 1)
	r, main := pluginApp(t, scopeAssetConfig, cargo, desktopSetupSource(`
 state.handle().asset_protocol_scope().allow_file(state.path().app_data_dir()?.join("preview.jpg"))?;
 `))
	if !strings.Contains(main, `tauriplugin.AssetProtocolScope(app)`) || strings.Contains(main, `tauriplugin.FSScope(app)`) || strings.Contains(main, `tauriplugin.FS(`) {
		t.Fatalf("wrong scope, warnings %v", r.Warnings)
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupFSResolversAndWindowScope(t *testing.T) {
	r, main := pluginApp(t, scopeAssetConfig, setupFSCargo, scopeSource(`
 use tauri::path::BaseDirectory as Place;
 let viewer=app.get_webview_window("main").unwrap();
 let paths=viewer.path();
 let root=paths.resolve("draft",Place::AppData)?;
 let item=viewer.app_handle().path().parse("$APPDATA/draft/one.txt")?;
 let scope=viewer.fs_scope();
 let copy=scope.clone();
 copy.allow_directory(root.clone(),true)?;
 if app.fs_scope().is_allowed(&item) && !viewer.asset_protocol_scope().is_forbidden(&item) {
  viewer.asset_protocol_scope().allow_file(&item)?;
 }
 `))
	// Check the actual path bindings, independent of setup statement indexes.
	pathFor := func(call string) string {
		t.Helper()
		match := regexp.MustCompile(`(scopeRoot\d+), err := resolver\d+\.\Q` + call + `\E`).FindStringSubmatch(main)
		if match == nil {
			t.Fatalf("missing resolver call %s, warnings %v", call, r.Warnings)
		}
		local := regexp.MustCompile(`(filePath\d+) := ` + match[1] + `\b`).FindStringSubmatch(main)
		if local == nil {
			t.Fatalf("missing local for %s", call)
		}
		return local[1]
	}
	root := pathFor(`Resolve("draft", gourirt.BaseDirectoryAppData)`)
	item := pathFor(`Parse("$APPDATA/draft/one.txt")`)
	for _, want := range []string{
		`gourirt.GetWebviewWindow(app, "main")`,
		`.AllowDirectory(` + root + `, true)`,
		`.IsAllowed(` + item + `)`, `.IsForbidden(` + item + `)`,
		`.AllowFile(` + item + `)`,
	} {
		if !strings.Contains(main, want) {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupFSScopeRequiresCompleteCallback(t *testing.T) {
	for _, body := range []string{
		`s.forbid_file(runtime_file())?;`,
		`s.forbid_file(app.path().parse(unresolved())?)?;`,
		`s.forbid_file(app.path().resolve("a",other::BaseDirectory::AppData)?)?;`,
		`s.forbid_file(unbound.path().resolve("a",tauri::path::BaseDirectory::AppData)?)?;`,
		`other.fs_scope().forbid_file("/local/x")?;`,
		`if unknown.fs_scope().is_allowed("/x") {s.forbid_file("/local/x")?;}`,
		`if s.is_allowed("/x"){let paths=app.path();}s.forbid_file(paths.parse("$APPDATA/test")?)?;`,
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
