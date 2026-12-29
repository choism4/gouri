package migrate

import (
	"strings"
	"testing"
)

func TestNamedDesktopRunHandler(t *testing.T) {
	const callback = `fn ready(handle:&tauri::AppHandle,event:Event){
    if let Event::Ready=event {if let Some(win)=handle.get_webview_window("main"){win.set_title("Opened").unwrap();}}
 }`
	const source = `use tauri::{RunEvent as Event,Manager}; DEF
 fn main(){
    BEFORE
    let app=tauri::Builder::default().build(tauri::generate_context!()).unwrap();
    let status=app.run_return(CB);
    std::process::exit(status);
 }`
	body := callback[strings.Index(callback, "{"):]
	generic := strings.Replace(callback, "ready(handle:&tauri::AppHandle", "ready<R:tauri::Runtime>(handle:&tauri::AppHandle<R>", 1)
	nested := `mod nested {use tauri::{AppHandle as Handle,RunEvent as Phase,Manager};pub fn open(a:&Handle,e:Phase)` + strings.NewReplacer("Event", "Phase", "event", "e", "handle", "a").Replace(body) + `}`
	for _, tc := range []struct {
		name, def, before, cb string
		manual                bool
	}{
		{"direct", callback, "", "ready", false},
		{"alias", nested, "use nested::open as loaded;", "loaded", false},
		{"module", nested, "", "move |a,e| nested::open(a,e,)", false},
		{"generic", generic, "", "move|a,e|{ ready(a,e); }", false},
		{"typed", "", "use tauri::AppHandle as H;", "|handle:&H<tauri::Wry>, event: Event|" + body, false},
		{"own imports", strings.Replace(strings.Replace(callback, "{", "{ use tauri::RunEvent as Signal;", 1), "Event::Ready", "Signal::Ready", 1), "", "ready", false},
		{"foreign type", strings.Replace(callback, "event:Event", "event:other::Event", 1), "", "ready", true},
		{"different runtime", strings.Replace(generic, "tauri::Runtime", "other::Runtime", 1), "", "ready", true},
		{"unrelated", callback, "", "other::ready", true},
		{"shadowed", callback, "let ready = custom;", "ready", true},
		{"extra action", callback, "", "|a,e|{prepare();ready(a,e)}", true},
		{"wrong order", callback, "", "|a,e|ready(e,a)", true},
		{"unknown action", strings.Replace(callback, "if let Event", "show(); if let Event", 1), "", "ready", true},
		{"conditional", `#[cfg(windows)]` + callback, "", "ready", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := strings.NewReplacer("DEF", tc.def, "BEFORE", tc.before, "CB", tc.cb).Replace(source)
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, s)
			warns := strings.Contains(strings.Join(r.Warnings, " "), "WithRunEvent")
			if warns != tc.manual || strings.Contains(main, `.SetTitle("Opened")`) == tc.manual || strings.Contains(main, "gourirt.WithRunEvent(") == tc.manual {
				t.Fatalf("unexpected generated callback for %s: %v", tc.cb, r.Warnings)
			}
			if tc.name == "alias" {
				vetGenerated(t, r.OutputDir)
			}
		})
	}
}
