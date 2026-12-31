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
   .setup(|app,api|install_notes(app,api))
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

func TestSourcePluginFactoryOrder(t *testing.T) {
	report, main := pluginApp(t, conf2(""), `[package]
name="app"
version="1.0.0"
[dependencies]
tauri = "2"`, `
mod records{
 use tauri::plugin::{Builder,TauriPlugin};
 #[tauri::command] pub async fn read(file_id:u32)->u32{file_id}
 pub fn init<R:tauri::Runtime>()->TauriPlugin<R>{
    Builder::<R,()>::new("records").invoke_handler(tauri::generate_handler![read]).build()
 }
}
fn start<R:tauri::Runtime>()->tauri::plugin::TauriPlugin<R>{
 use tauri::plugin::Builder as Plugin;
 return Plugin::new("start").js_init_script_on_all_frames("window.start=true").build();
}
fn main(){
 use records::init as activate;
 let local=activate();
 let tail=tauri::plugin::Builder::new("tail").js_init_script("window.tail=true").build();
 tauri::Builder::default().plugin(start::<tauri::Wry>())
 .plugin_boxed(Box::new(local)).plugin(tail).run(tauri::generate_context!()).unwrap();
}`)
	if len(report.Commands) != 1 || report.Commands[0].Name != "plugin:records|read" ||
		!strings.Contains(main, "WithTauriPlugins(MigratedPlugins(backend)...") {
		t.Fatalf("factory missing: %v %v", report.Commands, report.Warnings)
	}
	data, err := os.ReadFile(filepath.Join(report.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	rest := string(data)
	for _, s := range []string{`NewPluginBuilder("start")`, `JSInitScriptOnAllFrames("window.start=true")`, `NewPluginBuilder("records")`, `BindAsync("read"`, `NewPluginBuilder("tail")`, `JSInitScript("window.tail=true")`} {
		var ok bool
		if _, rest, ok = strings.Cut(rest, s); !ok {
			t.Fatalf("missing %s in plugin registration order, warnings %v", s, report.Warnings)
		}
	}
	vetGenerated(t, report.OutputDir)
}

func TestSourcePluginScriptOnlyAndReplacement(t *testing.T) {
	report, main := pluginApp(t, conf2(""), `[package]
name="app"
version="1.0.0"
[dependencies]
tauri = "2"`, `
#[tauri::command] fn obsolete(){}
fn run(){
 tauri::Builder::default()
 .plugin(tauri::plugin::Builder::new("one").invoke_handler(tauri::generate_handler![obsolete]).build())
 .plugin(tauri::plugin::Builder::new("two").js_init_script("window.two=2").build())
 .plugin(tauri::plugin::Builder::new("one").js_init_script("window.one=1").build())
 .run(tauri::generate_context!()).unwrap();
}`)
	if len(report.Commands) != 0 || !strings.Contains(main, "WithTauriPlugins(MigratedPlugins(backend)...") {
		t.Fatalf("unexpected commands %v %v", report.Commands, report.Warnings)
	}
	data, err := os.ReadFile(filepath.Join(report.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if strings.Count(s, "NewPluginBuilder(") != 2 || strings.Contains(s, `Bind("obsolete"`) ||
		!strings.Contains(s, "window.two=2") || strings.Index(s, "window.two=2") >= strings.Index(s, "window.one=1") {
		t.Fatalf("unexpected replacement, warnings %v", report.Warnings)
	}
	vetGenerated(t, report.OutputDir)
}

func TestSourcePluginFactoryUnderConditions(t *testing.T) {
	for _, src := range []string{`if enabled {app.plugin(reader());}`, `let unused=reader();`, `lazy(||app.plugin(reader()));`, `app.plugin_boxed(Box::new(reader(42)));`} {
		raw := parseRustSourceRaw("src/main.rs", `#[tauri::command] fn secret(){}
 fn reader()->tauri::plugin::TauriPlugin<tauri::Wry>{
 tauri::plugin::Builder::new("records").invoke_handler(tauri::generate_handler![secret]).build()}
 fn main(){`+src+`}`, false)
		resolveSourcePlugins(&raw, t.TempDir())
		selectRegisteredCommands(&raw)
		if len(raw.commands) != 0 || len(raw.sourcePlugins) != 0 || len(raw.warnings) == 0 {
			t.Errorf("registered conditional plugin %s", src)
		}
	}
}

func TestSourcePluginIndependentHandlers(t *testing.T) {
	raw := parseRustSourceRaw("src/main.rs", `
 #[tauri::command] fn earlier(){}
 #[tauri::command] fn active(){}
 #[tauri::command] fn private(){}
 fn main(){
 tauri::Builder::default()
 .plugin(tauri::plugin::Builder::new("demo")
   .invoke_handler(tauri::generate_handler![earlier])
   .js_init_script("window.ready=true")
   .invoke_handler(tauri::generate_handler![active]).build())
 .invoke_handler(choose_handler())
 .run(tauri::generate_context!()).unwrap();
 }`, false)
	resolveSourcePlugins(&raw, t.TempDir())
	selectRegisteredCommands(&raw)
	if len(raw.commands) != 1 || raw.commands[0].cmd.Name != "plugin:demo|active" || len(raw.warnings) == 0 {
		t.Fatalf("commands %v, warnings %v", raw.commands, raw.warnings)
	}
}

func TestSourcePluginObservers(t *testing.T) {
	report, main := pluginApp(t, conf2(""), `[package]
name="app"
version="1.0.0"
[dependencies]
tauri = "2"`, `
use tauri::webview::PageLoadEvent as Phase;
fn main(){
 use tauri::Builder as Host;
 let plugin=tauri::plugin::Builder::new("page")
    .on_page_load(|v,p|{ let _=v.eval("old()"); })
    .on_window_ready(|w|{ if w.label()=="main"{let _=w.set_title("Ready");}})
    .on_webview_ready(|v|{ let _=v.window().set_title("Document"); })
    .on_navigation(|_,url| !url.path().starts_with("/private") && url.host_str()==Some("localhost"))
    .on_page_load(|v,p|{if let Phase::Finished=p.event(){let _=v.eval("page()");}})
    .build();
 Host::default()
    .plugin_boxed(Box::new(plugin))
    .on_page_load(|v,p|{if let Phase::Started=p.event(){let _=v.eval("application()");}})
    .run(tauri::generate_context!()).unwrap();
}`)
	if !strings.Contains(main, `view.Eval("application()")`) || strings.Contains(main, `view.Eval("page()")`) {
		t.Fatalf("application handler missing or crossed plugin boundary, %v", report.Warnings)
	}
	data, err := os.ReadFile(filepath.Join(report.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	for _, want := range []string{`target.OnPageLoad(`, `page.Event == gourirt.PageLoadFinished`, `view.Eval("page()")`, `view.Label() == "main"`, `target.OnWindowReady(`, `view.SetTitle("Ready")`, `target.OnWebviewReady(`, `view.Window().SetTitle("Document")`, `target.OnNavigation(`, `strings.HasPrefix(u.Path(), "/private")`, `u.HostStr() == "localhost"`} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q, warnings %v", want, report.Warnings)
		}
	}
	if strings.Contains(src, "old()") || strings.Contains(src, "application()") {
		t.Fatal("wrong observer")
	}
	vetGenerated(t, report.OutputDir)
}

func TestSourcePluginObserversNeedCompleteConditions(t *testing.T) {
	raw := parseRustSourceRaw("src/main.rs", `
 fn main(){
  tauri::Builder::default()
    .plugin(tauri::plugin::Builder::new("page")
      .on_navigation(|v,url| url.scheme()=="tauri" && custom(v))
      .on_window_ready(|w|{w.show().unwrap();do_stuff(w);})
      .build()).run(tauri::generate_context!()).unwrap();
 }`, false)
	resolveSourcePlugins(&raw, t.TempDir())
	if len(raw.sourcePlugins) != 1 || len(raw.sourcePlugins[0].callbacks) != 0 || len(raw.sourcePlugins[0].hooks) != 2 {
		t.Fatalf("partial plugin hook, warnings %v", raw.warnings)
	}
}

func TestSourcePluginSetupOrder(t *testing.T) {
	const cargo = `[package]
name="app"
version="1.0.0"
[dependencies]
tauri="2"`
	const src = `
 #[tauri::command] fn open_item(){}
 fn reader()->tauri::plugin::TauriPlugin<tauri::Wry>{
   tauri::plugin::Builder::new("reader").js_init_script("window.ready=true")
       .invoke_handler(tauri::generate_handler![open_item]).build()
 }
 fn main(){
  tauri::Builder::default()
   .setup(move |app|{
    tauri::WebviewWindowBuilder::from_config(app,&app.config().app.windows[1])?.build()?;
    app.handle().plugin_boxed(Box::new(reader()))?;
    tauri::WebviewWindowBuilder::from_config(app,&app.config().app.windows[2])?.build()?;
    let _ = app.plugin(tauri::plugin::Builder::new("end").js_init_script("window.end=1").build());
    Ok(())
   })
   .plugin(tauri::plugin::Builder::new("early").js_init_script("window.early=true").build())
   .run(tauri::generate_context!()).unwrap();
 }`
	const conf = `{"identifier":"org.example.host","app":{"windows":[{"label":"auto"},{"label":"before","create":false},{"label":"after","create":false}]}}`
	report, main := pluginApp(t, conf, cargo, src)
	if len(report.Commands) != 1 || report.Commands[0].Name != "plugin:reader|open_item" {
		t.Fatal(report.Commands, report.Warnings)
	}
	rest := main
	for _, s := range []string{"WithTauriPlugins(MigratedPlugins(backend)...", "WithSlimSetup(", "cfg.App.Windows[1]", "if err := gourirt.RegisterPlugin(app, migratedSetupPlugin2(backend)); err != nil", "cfg.App.Windows[2]", "_ = gourirt.RegisterPlugin(app, migratedSetupPlugin3(backend))"} {
		var ok bool
		_, rest, ok = strings.Cut(rest, s)
		if !ok {
			t.Fatalf("missing %s, warnings %v", s, report.Warnings)
		}
	}
	data, err := os.ReadFile(filepath.Join(report.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	early, late, ok := strings.Cut(string(data), "func migratedSetupPlugin2(")
	if !ok || !strings.Contains(early, `NewPluginBuilder("early")`) || strings.Contains(early, `NewPluginBuilder("reader")`) || !strings.Contains(late, `target.Bind("open_item"`) || !strings.Contains(late, `NewPluginBuilder("end")`) {
		t.Fatal("plugin setup moved to builder")
	}
	vetGenerated(t, report.OutputDir)

	for _, stmt := range []string{"other.plugin(reader())?;", "app.plugin(reader())?;custom()?;"} {
		changed := strings.Replace(src, "app.handle().plugin_boxed(Box::new(reader()))?;", stmt, 1)
		r, main := pluginApp(t, conf, cargo, changed)
		if strings.Contains(main, "gourirt.RegisterPlugin(") || strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, "\n"), `registration of plugin "reader"`) {
			t.Fatal(stmt, r.Warnings)
		}
	}
}

func TestPluginFilePathArguments(t *testing.T) {
	report, _ := pluginApp(t, conf2(""), `[package]
name="viewer"
version="1.0.0"
[dependencies]
tauri="2"
tauri-plugin-fs="2"`, `
 use tauri_plugin_fs::{FilePath as Location,SafeFilePath};
 #[derive(serde::Deserialize)]
 struct Item { file: SafeFilePath }
 #[tauri::command]
 fn read(location:Location,copy:SafeFilePath,item:Item)->Location { location }
 fn main(){tauri::Builder::default().plugin(tauri_plugin_fs::init()).invoke_handler(tauri::generate_handler![read]).run(tauri::generate_context!()).unwrap();}`)
	src, err := os.ReadFile(filepath.Join(report.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "tauricmd.FilePath") || strings.Count(string(src), "tauricmd.SafeFilePath") < 2 {
		t.Fatal(string(src))
	}
	tests, err := os.ReadFile(filepath.Join(report.OutputDir, "backend_migrated_test.go"))
	if err != nil || !strings.Contains(string(tests), "input.Copy.String()") || !strings.Contains(string(tests), "input.Item.File.String()") {
		t.Fatal(string(tests), err)
	}
	vetGenerated(t, report.OutputDir)
}

func TestPluginFilePathAliases(t *testing.T) {
	report, _ := pluginApp(t, conf2(""), `[package]
name="viewer"
version="1.0.0"
[dependencies]
tauri="2"
disk={package="tauri-plugin-fs",version="2"}
chooser={package="tauri-plugin-dialog",version="2"}`, `
 mod input {pub use chooser::FilePath as Picked; pub use disk::SafeFilePath;}
 mod local {#[derive(serde::Deserialize)] pub struct FilePath {pub key:String}}
 use input::{Picked as FilePath,SafeFilePath};
 #[tauri::command]
 fn read(location:FilePath,copy:SafeFilePath,dir:disk::FilePath,item:local::FilePath)->FilePath { location }
 fn main(){tauri::Builder::default().invoke_handler(tauri::generate_handler![read]).run(tauri::generate_context!()).unwrap();}`)
	src, err := os.ReadFile(filepath.Join(report.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Location tauricmd.FilePath", "Copy tauricmd.SafeFilePath", "Dir tauricmd.FilePath", "Item FilePath", "Key string"} {
		if !strings.Contains(strings.Join(strings.Fields(string(src)), " "), want) {
			t.Fatalf("missing %q in %s", want, src)
		}
	}
	vetGenerated(t, report.OutputDir)
}

func TestSetupPluginRemovalAndReplacement(t *testing.T) {
	const conf = `{"identifier":"org.example.host","app":{"windows":[{"label":"before","create":false},{"label":"after","create":false}]}}`
	const cargo = `[package]
name="reader"
version="1.0.0"
[dependencies]
tauri="2"`
	const source = `fn reader()->tauri::plugin::TauriPlugin<tauri::Wry>{
  tauri::plugin::Builder::new("reader").js_init_script("window.original=true").build()
}
const ID:&str="reader";
fn main(){
 tauri::Builder::default().plugin(reader()).setup(|app|{
  tauri::WebviewWindowBuilder::from_config(app,&app.config().app.windows[0])?.build()?;
  let _=app.handle().remove_plugin(ID);
  app.handle().plugin_boxed(Box::new(reader()))?;
  tauri::WebviewWindowBuilder::from_config(app,&app.config().app.windows[1])?.build()?;
  app.handle().remove_plugin("reader");
  Ok(())
 }).run(tauri::generate_context!()).unwrap()
}`
	for _, tc := range []struct{ call, script string }{
		{"reader()", "window.original=true"},
		{`tauri::plugin::Builder::<tauri::Wry>::new("reader").js_init_script("window.replacement=true").build()`, "window.replacement=true"},
	} {
		report, rest := pluginApp(t, conf, cargo, strings.Replace(source, "Box::new(reader())", "Box::new("+tc.call+")", 1))
		for _, part := range []string{"WithTauriPlugins(MigratedPlugins(backend)...", "WithSlimSetup(", "cfg.App.Windows[0]", `gourirt.RemovePlugin(app, "reader")`, "gourirt.RegisterPlugin(app, migratedSetupPlugin", "cfg.App.Windows[1]", `gourirt.RemovePlugin(app, "reader")`} {
			var ok bool
			_, rest, ok = strings.Cut(rest, part)
			if !ok {
				t.Fatalf("missing %q for %q: %v", part, tc.call, report.Warnings)
			}
		}
		data, err := os.ReadFile(filepath.Join(report.OutputDir, "backend_migrated.go"))
		if err != nil {
			t.Fatal(err)
		}
		initial, reloaded, ok := strings.Cut(string(data), "func migratedSetupPlugin")
		if !ok || !strings.Contains(initial, "window.original=true") || !strings.Contains(reloaded, tc.script) || strings.Contains(initial, "window.replacement=true") {
			t.Errorf("registration lost or applied too early for %q", tc.call)
		}
		vetGenerated(t, report.OutputDir)
	}
	for _, tc := range [][2]string{
		{"remove_plugin(ID)", "remove_plugin(dynamic())"},
		{"remove_plugin(ID)", "remove_plugin(ID).then(launch)"},
		{"app.handle().remove_plugin(ID)", "other.handle().remove_plugin(ID)"},
		{"let _=app", "let did_remove=app"},
		{"Box::new(reader())", `Box::new(tauri::plugin::Builder::new("reader").setup(|_,_|install()).build())`},
		{"Box::new(reader())", `Box::new(tauri::plugin::Builder::new("reader").invoke_handler(tauri::generate_handler![open]).build())`},
	} {
		modified := strings.Replace(source, tc[0], tc[1], 1)
		report, main := pluginApp(t, conf, cargo, modified)
		if modified == source || strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
			t.Errorf("partly migrated %q: %v", tc, report.Warnings)
		}
	}
}

func TestSourcePluginLifecycle(t *testing.T) {
	const cargo = `[package]
name="reader"
version="1.0.0"
[dependencies]
tauri="2"`
	const config = `{"identifier":"org.example.host","app":{"windows":[{"label":"main"}]}}`
	const src = `use tauri::{Manager,RunEvent as Event};
fn main(){
 tauri::Builder::default()
 .plugin(tauri::plugin::Builder::<tauri::Wry>::new("reader")
   .on_event(|_,_|unknown())
   .on_event(move |app,event| match event{
    #[cfg(target_os="linux")]
    Event::Ready => { if let Some(win)=app.get_webview_window("main"){let _=win.set_title("reader");} },
    _=>{}
   })
   .on_drop(|_|unknown())
   .on_drop(|app|{
    if let Some(win)=app.get_webview_window("main"){win.set_title("finished").unwrap();}
   }).build())
 .setup(|app|{app.handle().remove_plugin("reader");Ok(())})
 .run(tauri::generate_context!()).unwrap()
}`
	check := func(source string) (Report, string, string) {
		t.Helper()
		r, main := pluginApp(t, config, cargo, source)
		data, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
		if err != nil {
			t.Fatal(err)
		}
		return r, main, string(data)
	}
	report, main, plugins := check(src)
	if !strings.Contains(main, `gourirt.RemovePlugin(app, "reader")`) || strings.Contains(main, "WithRunEvent") || strings.Contains(main, `"finished"`) {
		t.Fatalf("missing removal-only setup or misplaced plugin: %v", report.Warnings)
	}
	for _, want := range []string{`"runtime"`, "target.OnEvent(func(app gourirt.AppHandle, event gourirt.RunEvent)", "gourirt.RunEventReady", `runtime.GOOS == "linux"`, `SetTitle("reader")`, "target.OnDrop(func(app gourirt.AppHandle)", `SetTitle("finished")`} {
		if !strings.Contains(plugins, want) {
			t.Errorf("missing %s, warnings %v", want, report.Warnings)
		}
	}
	if strings.Contains(plugins, "unknown") || strings.Contains(strings.Join(report.Warnings, "\n"), "callbacks") {
		t.Error(report.Warnings)
	}
	vetGenerated(t, report.OutputDir)

	for _, tc := range []struct {
		tail, method string
		empty        bool
	}{
		{".on_event(|_,_|{})", "OnEvent", true},
		{".on_drop(|_|{})", "OnDrop", true},
		{`.on_event(|app,e| match e { Event::Ready=>{ extra(); }, _=>{} })`, "OnEvent", false},
		{`.on_drop(|app| { extra(); if let Some(win)=app.get_webview_window("main"){let _=win.hide();} })`, "OnDrop", false},
	} {
		r, _, backend := check(strings.Replace(src, ".build())", tc.tail+".build())", 1))
		warned := strings.Contains(strings.Join(r.Warnings, "\n"), "callbacks")
		if strings.Contains(backend, "target."+tc.method+"(") || warned == tc.empty {
			t.Errorf("invalid final hook %s: %v", tc.tail, r.Warnings)
		}
	}
	for _, bad := range []string{"app.handle().remove_plugin(dynamic())", "other.handle().remove_plugin(\"reader\")", "let removed=app.handle().remove_plugin(\"reader\")"} {
		r, main, _ := check(strings.Replace(src, `app.handle().remove_plugin("reader")`, bad, 1))
		if strings.Contains(main, "WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, "\n"), "WithSetup") {
			t.Errorf("unresolved removal-only setup %q: %v", bad, r.Warnings)
		}
	}
}

func TestSourcePluginProtocols(t *testing.T) {
	const source = `use tauri::{UriSchemeContext, http::{Request,Response}};
 fn serve(view:UriSchemeContext<'_,tauri::Wry>, req:Request<Vec<u8>>)->Response<Vec<u8>>{
  if req.uri().path().starts_with("/missing") {
    return Response::builder().status(404).body(vec![]).unwrap()
  }
  Response::builder().header("X-View",view.webview_label()).body(req.into_body()).unwrap()
 }
 fn reader()->tauri::plugin::TauriPlugin<tauri::Wry>{
  tauri::plugin::Builder::new("reader")
   .register_uri_scheme_protocol("library",serve)
   .register_asynchronous_uri_scheme_protocol("clips",|view,req,reply|{
     let response=serve(view,req);
     std::thread::spawn(move || reply.respond(response));
   }).js_init_script("window.reader=true").build()
 }
 fn main(){
  tauri::Builder::default().setup(|app|{
    app.handle().plugin(reader())?;
    tauri::WebviewWindowBuilder::from_config(app,&app.config().app.windows[1])?.build()?;
    Ok(())
  }).run(tauri::generate_context!()).unwrap()
 }`
	generate := func(src string) (Report, string) {
		t.Helper()
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
		if strings.Contains(main, "URISchemeProtocol(") || !strings.Contains(main, "gourirt.RegisterPlugin(app, migratedSetupPlugin1(backend))") {
			t.Fatalf("incorrect registration: %v", r.Warnings)
		}
		data, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
		if err != nil {
			t.Fatal(err)
		}
		source := string(data)
		if !strings.Contains(source, `target.JSInitScript("window.reader=true")`) {
			t.Fatal("unrelated initialization lost")
		}
		return r, source
	}
	report, sourceGo := generate(source)
	for _, want := range []string{`target.RegisterURISchemeProtocol("library",`, `target.RegisterAsynchronousURISchemeProtocol("clips",`, `strings.HasPrefix(request.Path(), "/missing")`, `response.Headers.Add("x-view", owner.WebviewLabel())`, "go reply.Respond(response)"} {
		if !strings.Contains(sourceGo, want) {
			t.Errorf("missing %q, warnings %v", want, report.Warnings)
		}
	}
	vetGenerated(t, report.OutputDir)
	for _, change := range [][2]string{
		{`"library",serve`, `dynamic(),serve`},
		{"reply.respond(response)", "deliver(reply,response)"},
		{"let response=serve", "before(); let response=serve"},
		{`"library",serve`, `"library",foreign::serve`},
	} {
		r, goCode := generate(strings.Replace(source, change[0], change[1], 1))
		if strings.Contains(goCode, "URISchemeProtocol(") || !strings.Contains(strings.Join(r.Warnings, " "), "register_uri_scheme_protocol") {
			t.Errorf("partial protocol group for %s, warnings %v", change[1], r.Warnings)
		}
	}
}

func TestSourcePluginSetupCallback(t *testing.T) {
	const src = `use tauri::{Emitter,Listener,Manager,plugin::Builder as Extension};
 fn late()->tauri::plugin::TauriPlugin<tauri::Wry>{
  Extension::new("late")
   .setup(|app,_|unresolved(app))
   .setup(move |host,_api| {
    if let Some(w)=host.get_webview_window("main"){ w.set_title("Ready")?; }
    #[cfg(target_os="macos")] host.set_dock_visibility(true)?;
    Ok(())
   }).build()
 }
 fn main(){
  tauri::Builder::default()
   .plugin(Extension::new("early").setup(|app,_|{
    app.manage("a static string");
    app.manage(48u32);
    let handle=app.clone();
    app.listen("route",move |e|{
     handle.emit_str_to(tauri::EventTarget::webview_window("main"),"route-result",e.payload().to_owned()).unwrap();
    });
    Ok(())
   }).build())
   .setup(|app|{app.handle().plugin(late())?; Ok(())})
   .run(tauri::generate_context!()).unwrap()
 }`
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	b, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	code := string(b)
	if strings.Contains(strings.Join(r.Warnings, " "), "callbacks (setup)") || strings.Contains(main, `"route-result"`) || strings.Contains(main, `"Ready"`) || !strings.Contains(main, "gourirt.RegisterPlugin(") || strings.Count(code, "gourirt.PluginSetup(target,") != 2 {
		t.Fatalf("plugin and application setup crossed: %v\n%s", r.Warnings, code)
	}
	for _, want := range []string{`NewPluginBuilder("early")`, "gourirt.PluginSetup(target, func(app gourirt.AppHandle, api *gourirt.PluginAPI[gourirt.PluginUnit])", `gourirt.Manage(app, tauricmd.StaticStr("a static string"))`, "gourirt.Manage(app, uint32(48))", `events.Listen("route"`, `"route-result"`, `NewPluginBuilder("late")`, "gourirt.PluginSetup(target,", `gourirt.GetWebviewWindow(app, "main")`, `SetTitle("Ready")`, "handle.SetDockVisibility(true)"} {
		_, rest, ok := strings.Cut(code, want)
		if !ok {
			t.Fatalf("missing %s in %s", want, code)
		}
		code = rest
	}
	vetGenerated(t, r.OutputDir)
}

func TestSourcePluginSetupFallback(t *testing.T) {
	const shell = `use tauri::Manager;
 fn main(){
  tauri::Builder::default()
   .plugin(tauri::plugin::Builder::new("test").setup(|app,_|{app.manage(7u32);Ok(())}).setup(BODY).build())
   .run(tauri::generate_context!()).unwrap()
 }`
	for _, tt := range []struct {
		body   string
		manual bool
	}{
		{`|_,_|Ok(())`, false},
		{`move |app,api| { Ok(()) }`, false},
		{`|app,_|{app.manage(8u32);unresolved(app);Ok(())}`, true},
		{`|app,_|{other.manage(5u32);Ok(())}`, true},
		{`|app,api|{app.manage(api.config().clone());Ok(())}`, true},
		{`|app,_|{tauri::WebviewWindowBuilder::from_config(app,&app.config().app.windows[0])?.build()?;Ok(())}`, true},
		{`|app,_|{app.manage(17u32);Err("stop".into())}`, true},
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, strings.Replace(shell, "BODY", tt.body, 1))
		b, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
		if err != nil {
			t.Fatal(err)
		}
		warned := strings.Contains(strings.Join(r.Warnings, " "), `port plugin "test" callbacks (setup)`)
		if warned != tt.manual || strings.Contains(string(b), "gourirt.PluginSetup(target,") == tt.manual || strings.Contains(main, "gourirt.WithSlimSetup(") {
			t.Errorf("callback %s: %v", tt.body, r.Warnings)
		}
	}
}

func TestSourcePluginConfigRecords(t *testing.T) {
	const source = `mod primary{
 #[derive(Clone,serde::Deserialize)]
 pub struct Settings{pub name:String,pub active:bool}
 pub fn install()->tauri::plugin::TauriPlugin<tauri::Wry,Settings>{
  tauri::plugin::Builder::<tauri::Wry,Settings>::new("primary")
   .setup(|app,api|{
     use tauri::Manager;
     let window=app.get_webview_window("main").unwrap();
     window.set_title(&api.config().name)?;
     window.set_decorations(api.config().active)?;
     Ok(())
   }).build()
 }
}
mod other{
 #[derive(Clone,serde::Deserialize)]
 pub struct Settings{pub name:String}
 pub fn install()->tauri::plugin::TauriPlugin<tauri::Wry,Settings>{
   use tauri::{Manager,plugin::Builder as Extension};
   Extension::new("other")
    .setup(|app,api|{
     let window=app.get_webview_window("preview").unwrap();
     window.set_title(&api.config().name)?;
     Ok(())
    }).build()
 }
}
fn main(){tauri::Builder::default()
 .setup(|app|{
  app.handle().plugin(primary::install())?;
  app.handle().plugin(other::install())?;
  Ok(())
 })
 .run(tauri::generate_context!()).unwrap()
}`
	r, _ := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	b, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	code := string(b)
	for _, want := range []string{"type OtherSettings struct", "type Settings struct", `NewPluginBuilder("primary")`, "*gourirt.PluginAPI[Settings]", "SetTitle(api.Config().Name)", "SetDecorations(api.Config().Active)", `NewPluginBuilder("other")`, "*gourirt.PluginAPI[OtherSettings]", "SetTitle(api.Config().Name)"} {
		_, rest, ok := strings.Cut(code, want)
		if !ok {
			t.Fatalf("missing %q: %v\n%s", want, r.Warnings, code)
		}
		code = rest
	}
	vetGenerated(t, r.OutputDir)
}

func TestSourcePluginConfigAccess(t *testing.T) {
	const src = `use tauri::{Manager,Emitter,plugin::{PluginApi as Api,Builder as Plugin}};
 #[derive(Clone,serde::Deserialize)]
 #[serde(rename_all="camelCase")]
 struct Settings{title:String,allow_resize:bool,count:u8}
 fn main(){tauri::Builder::default()
 .plugin(Plugin::<tauri::Wry,Settings>::new("notes")
  .setup(move |app:&tauri::AppHandle,api:Api<tauri::Wry,Settings>|{
   let cfg=api.config();
   app.manage(cfg.clone());
   if let Some(w)=api.app().get_webview_window("main"){
    w.set_title(cfg.title.as_str())?;
    w.set_resizable(cfg.allow_resize)?;
   }
   app.emit("api.app()",api.config().title.clone())?;
   Ok(())
  }).build())
 .plugin(Plugin::<tauri::Wry,String>::new("caption")
  .setup(|_,api|{
   if let Some(w)=api.app().get_webview_window("dialog"){
    w.set_title(api.config())?;
   }
   Ok(())
  }).build())
 .run(tauri::generate_context!()).unwrap()
 }`
	run := func(s string) (Report, string) {
		t.Helper()
		r, _ := pluginApp(t, setupActionsConfig, setupActionsCargo, s)
		data, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
		if err != nil {
			t.Fatal(err)
		}
		return r, string(data)
	}
	r, code := run(src)
	for _, want := range []string{"*gourirt.PluginAPI[Settings]", "gourirt.Manage(app, *api.Config())", `GetWebviewWindow(app, "main")`, "SetTitle(api.Config().Title)", "SetResizable(api.Config().AllowResize)", `app.Emit("api.app()", api.Config().Title)`, "*gourirt.PluginAPI[string]", `GetWebviewWindow(app, "dialog")`, "SetTitle(*api.Config())"} {
		if !strings.Contains(code, want) {
			t.Fatalf("missing %q: %v\n%s", want, r.Warnings, code)
		}
	}
	vetGenerated(t, r.OutputDir)
	for _, body := range []string{
		`let cfg=other.config();`,
		`let cfg=api.config();let cfg=app.get_webview_window("main").unwrap();`,
		`let cfg=api.config();let api=app.get_webview_window("main").unwrap();`,
		`let cfg=api.config();log(cfg);`,
	} {
		r, code := run(strings.Replace(src, "let cfg=api.config();", body, 1))
		if strings.Contains(code, "*gourirt.PluginAPI[Settings]") || !strings.Contains(code, "*gourirt.PluginAPI[string]") || !strings.Contains(strings.Join(r.Warnings, " "), `port plugin "notes" callbacks (setup)`) {
			t.Errorf("partial setup for %s: %v", body, r.Warnings)
		}
	}
}
