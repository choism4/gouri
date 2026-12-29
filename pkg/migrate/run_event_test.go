package migrate

import (
	"strings"
	"testing"
)

func TestMigrateRunCallback(t *testing.T) {
	const cfg = `{"identifier":"org.example.lifecycle","app":{"windows":[{"label":"main","title":"Wire"}]}}`
	const cargo = `[package]
name="lifecycle"
version="1.0.0"
[dependencies]
tauri="2"
`
	const start = `use tauri::{Manager,Builder as Desktop, RunEvent as Event};
fn main(){`
	const builder = `Desktop::default()
 .setup(|app|{
    let w=app.get_webview_window("main").unwrap();
    w.set_title("Background editor")?;
    Ok(())
 })
 .build(tauri::generate_context!()).expect("build app")`
	const condition = `|handle, event| match event {
    Event::ExitRequested{code,api,..}=>{
      if cfg!(not(debug_assertions)) {
        if code.is_none(){
          api.prevent_exit();
          handle.exit(23);
        }
      }
    }
    _=>{}
 }`
	const direct = start + builder + `.run(` + condition + `);}`
	const bound = start + `let ready=` + builder + `; ready.run(` + condition + `);}`
	for _, tc := range []struct {
		name, src string
		want      []string
		manual    bool
	}{
		{"adjacent binding", bound, []string{`window1.SetTitle("Background editor")`, `gourirt.WithRunEvent(`, `if !(gourirt.IsDevelopment())`, `if request.Code == nil`, `request.PreventExit()`, `handle.Exit(23)`, `app.Run()`}, false},
		{"split builder", strings.NewReplacer("let ready=Desktop::default()", "let host=Desktop::default(); let host=host", ".build(tauri::", ";let ready=host.build(tauri::").Replace(bound), []string{`window1.SetTitle("Background editor")`, `gourirt.WithRunEvent(`, `request.PreventExit()`, `handle.Exit(23)`}, false},
		{"chained", direct, []string{`window1.SetTitle("Background editor")`, `request.PreventExit()`, `handle.Exit(23)`}, false},
		{"run return", strings.Replace(direct, ".run(", ".run_return(", 1), []string{`request.PreventExit()`, `if _, err := gourirt.RunReturn(app)`}, false},
		{"rename", strings.Replace(direct, condition, `move |_, e| { if let Event::ExitRequested { api: request, code: None, .. } = e {request.prevent_exit()} }`, 1), []string{`ok && request.Code == nil`, `request.PreventExit()`}, false},
		{"guarded quit", strings.Replace(direct, condition, `|a,e| if let Event::ExitRequested{api,code:status,..}=e {if status.is_some() {api.prevent_exit();}}`, 1), []string{`if request.Code != nil`, `request.PreventExit()`}, false},
		{"no callback", strings.Replace(direct, condition, `|_,_|{}`, 1), []string{`window1.SetTitle("Background editor")`}, false},
		{"release-only exit", strings.Replace(direct, condition, `|_app,event| match event {Event::ExitRequested{api,..}=>{if cfg!(not(debug_assertions)){api.prevent_exit();}} _=>{}}`, 1), []string{`if !(gourirt.IsDevelopment())`, `request.PreventExit()`}, false},
		{"prelude", strings.Replace(direct, "fn main(){", "fn main(){let setting=read_setting();", 1), []string{`request.PreventExit()`, `window1.SetTitle("Background editor")`}, false},
		{"unrelated receiver", strings.Replace(bound, "ready.run", "other.run", 1), nil, true},
		{"unresolved callback", strings.Replace(direct, condition, "callback", 1), []string{`window1.SetTitle("Background editor")`}, true},
		{"different event", strings.Replace(direct, "Event::ExitRequested", "crate::Event::ExitRequested", 1), nil, true},
		{"wrong sender", strings.Replace(direct, "api.prevent_exit", "other.prevent_exit", 1), nil, true},
		{"other arm", strings.Replace(direct, "_=>{}", "Event::Exit=>{save();}, _=>{}", 1), nil, true},
		{"unknown condition", strings.Replace(direct, "code.is_none()", "!allow_quit()", 1), nil, true},
		{"other receiver", strings.Replace(direct, "handle.exit", "another.exit", 1), nil, true},
		{"unknown action", strings.Replace(direct, "handle.exit(23)", "save()", 1), nil, true},
		{"dynamic code", strings.Replace(direct, "handle.exit(23)", "handle.exit(status())", 1), nil, true},
		{"extra code", strings.Replace(direct, ");}", ");save();}", 1), nil, true},
		{"unrelated method", strings.Replace(direct, "Desktop::default()", "other::Builder::default()", 1), nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, main := pluginApp(t, cfg, cargo, tc.src)
			warning := strings.Contains(strings.Join(report.Warnings, "\n"), "WithRunEvent")
			if warning != tc.manual || (tc.manual && strings.Contains(main, "gourirt.WithRunEvent(")) {
				t.Fatalf("unexpected transfer %v: %v", tc.manual, report.Warnings)
			}
			for _, want := range tc.want {
				if !strings.Contains(main, want) {
					t.Fatalf("missing %s: %v", want, report.Warnings)
				}
			}
			if !tc.manual {
				vetGenerated(t, report.OutputDir)
			}
		})
	}
}
