package migrate

import (
	"strings"
	"testing"
)

func TestMigrateWebviewProcessTerminate(t *testing.T) {
	source := `use tauri::Manager;
 fn main(){
  let builder=tauri::Builder::default();
  #[cfg(target_os="macos")]
  let builder=builder.on_web_content_process_terminate(|v| { handle(v); });
  #[cfg(target_os = "macos")]
  let builder=builder.activate_ignoring_other_apps(false)
    .on_web_content_process_terminate(move |view|{
     if view.label()=="main" { let _=view.reload(); }
    });
  builder.setup(|app| {
   app.get_webview_window("main").unwrap().set_title("Already open")?;
   Ok(())
  }).run(tauri::generate_context!()).unwrap();
 }`
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	if strings.Count(main, "WithOnWebviewProcessTerminate(") != 1 || strings.Contains(strings.Join(r.Warnings, " "), "webview callbacks") {
		t.Fatal(r.Warnings, main)
	}
	for _, want := range []string{`WithActivateIgnoringOtherApps(false)`, `WithOnWebviewProcessTerminate(func(view gourirt.Webview)`, `if view.Label() == "main"`, `_ = view.Reload()`, `.SetTitle("Already open")`} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestUnsupportedContentTerminationReplacesEarlierHandler(t *testing.T) {
	source := `fn main(){
 let app=tauri::Builder::default().on_page_load(|view,_|{let _=view.eval("ready()");});
 #[cfg(target_os="macos")]
 let app=app.on_web_content_process_terminate(|webview|{webview.reload().unwrap();})
  .on_web_content_process_terminate(|webview| {recover(webview);});
 app.run(tauri::generate_context!()).unwrap();
 }`
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	if strings.Contains(main, "WithOnWebviewProcessTerminate(") || !strings.Contains(main, "WithOnWebviewPageLoad(") || !strings.Contains(strings.Join(r.Warnings, " "), "WithOnWebviewProcessTerminate") {
		t.Fatal(r.Warnings, main)
	}
}

func TestEmptyContentTermination(t *testing.T) {
	for _, guard := range []string{`target_vendor="apple"`, `any(target_os="macos",target_os="ios")`} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `fn main(){
 let app=tauri::Builder::default();
 #[cfg(`+guard+`)]
 let app=app.on_web_content_process_terminate( move |_| {}, );
 app.run(tauri::generate_context!()).unwrap();
 }`)
		if !strings.Contains(main, "WithOnWebviewProcessTerminate(func(gourirt.Webview) {})") || strings.Contains(strings.Join(r.Warnings, " "), "webview callbacks") {
			t.Fatal(guard, r.Warnings, main)
		}
	}
}

func TestStandaloneContentTermination(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, `fn main(){
 let app=tauri::Builder::default();
 #[cfg(target_os="macos")]
 let app=app.on_web_content_process_terminate(|view| {view.reload().unwrap();});
 app.run(tauri::generate_context!()).unwrap();
 }`)
	if !strings.Contains(main, "WithOnWebviewProcessTerminate(") || !strings.Contains(main, "view.Reload()") || strings.Contains(strings.Join(r.Warnings, " "), "webview callbacks") {
		t.Fatal(r.Warnings, main)
	}
}
