package migrate

import (
	"strings"
	"testing"
)

func menuHandlersSource(handlers string) string {
	return `use tauri::{Emitter, Manager};
 fn main(){tauri::Builder::default()` + handlers + `.run(tauri::generate_context!()).unwrap();}`
}

func TestBuilderMenuHandlers(t *testing.T) {
	cases := []struct {
		code string
		want []string
	}{
		{`.on_menu_event(|app,event|{let _ = app.emit("picked",event.id().as_ref());})
   .on_menu_event(move |handle, e| handle.emit("echo",e.id.0.clone()).unwrap())`, []string{
			"WithOnMenuEvent(", `_ = app.Emit("picked", id)`, "WithOnMenuEvent(", `if err := app.Emit("echo", id)`,
		}},
		{`.on_menu_event(|app,event| {
  if event.id() == "save" { let _=app.emit("save-now",()); }
 })`, []string{`if id == "save"`, `app.Emit("save-now", nil)`}},
		{`.on_menu_event(|handle, e| match e.id().as_ref() {
  "show" => { if let Some(w)=handle.get_webview_window("main") { let _ = w.show(); w.set_focus().unwrap(); } }
  "update" => { let _ = handle.emit("signal","바꾸기"); },
  "quit"=>handle.exit(0),
  _=>{}
 })`, []string{"switch id", `case "show":`, `app.WebviewWindow("main")`, "window.Show()", "window.SetFocus()", `case "update":`, `app.Emit("signal", "바꾸기")`, `case "quit":`, "app.Exit(0)"}},
	}
	for _, tt := range cases {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, menuHandlersSource(tt.code))
		if strings.Contains(strings.Join(r.Warnings, " "), "on_menu_event") {
			t.Errorf("menu warnings %v", r.Warnings)
		}
		for _, s := range tt.want {
			_, tail, ok := strings.Cut(main, s)
			if !ok {
				t.Fatalf("missing %q for %s", s, tt.code)
			}
			main = tail
		}
	}
}
func TestUnknownMenuHandlerKeepsOrder(t *testing.T) {
	for _, bad := range []string{
		`other.emit("clicked",e.id().as_ref()).unwrap()`,
		`let _=a.emit("clicked",x.id().as_ref());`,
		`if e.id()=="close" && allowed() { a.exit(0); }`,
		`match e.id().as_ref(){"a"=>a.exit(0), _=>work()}`,
		`match e.id().as_ref(){"a" if ok()=>a.exit(0),_=>{}}`,
		`if let Some(w)=a.get_webview_window("main"){let _=other.show();}`,
		`a.exit(code());`,
		`let _=a.emit("picked",()); arbitrary()`,
	} {
		s := `.on_menu_event(|a,e|{let _=a.emit("picked", e.id().as_ref());}).on_menu_event(|a,e|{` + bad + `})`
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, menuHandlersSource(s))
		if strings.Contains(main, "gourirt.WithOnMenuEvent(") || !strings.Contains(strings.Join(r.Warnings, " "), "WithOnMenuEvent") {
			t.Errorf("partially registered %s or missing warning", bad)
		}
	}
}
