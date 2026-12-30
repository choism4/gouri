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
  "relaunch"=>handle.request_restart(),
  "now"=>handle.restart(),
  "quit"=>handle.exit(0),
  _=>{}
 })`, []string{"switch id", `case "show":`, `app.WebviewWindow("main")`, "window.Show()", "window.SetFocus()", `case "update":`, `app.Emit("signal", "바꾸기")`, `case "relaunch":`, "gourirt.RequestRestart(app)", `case "now":`, "gourirt.Restart(app)", `case "quit":`, "app.Exit(0)"}},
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
		`a.request_restart(false);`,
		`other.request_restart();`,
		`let _=a.emit("picked",()); arbitrary()`,
	} {
		s := `.on_menu_event(|a,e|{let _=a.emit("picked", e.id().as_ref());}).on_menu_event(|a,e|{` + bad + `})`
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, menuHandlersSource(s))
		if strings.Contains(main, "gourirt.WithOnMenuEvent(") || !strings.Contains(strings.Join(r.Warnings, " "), "WithOnMenuEvent") {
			t.Errorf("partially registered %s or missing warning", bad)
		}
	}
}

func TestSetupMenuHandlers(t *testing.T) {
	const registered = `state.handle().on_menu_event(|a,e|{let _=a.emit("at-setup",e.id().as_ref());});`
	const before = `.on_menu_event(|a,e| {let _=a.emit("before",e.id().as_ref());})`
	const after = `.on_menu_event(|a,e| {let _=a.emit("after",e.id().as_ref());})`
	s := before + `.setup(move |state| {
        ` + registered + `
        state.set_menu(tauri::menu::Menu::new(state)?)?;
        if let Some(win)=state.get_webview_window("main"){
           win.set_title("first")?;
           state.on_menu_event(move |app,e|{if e.id()=="save"{let _=app.emit("saved",());}});
        }
        Ok(())
    })` + after
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, menuHandlersSource(s))
	if strings.Contains(strings.Join(r.Warnings, " "), "on_menu_event") {
		t.Fatal(r.Warnings)
	}
	for _, want := range []string{
		"WithOnMenuEvent(", `app.Emit("before", id)`,
		"WithOnMenuEvent(", `app.Emit("after", id)`,
		"WithSetup(", "gourirt.OnMenuEvent(app,", `app.Emit("at-setup", id)`,
		"gourirt.SetAppMenu(app,", `gourirt.GetWebviewWindow(app, "main")`,
		`.SetTitle("first")`, "gourirt.OnMenuEvent(app,", `app.Emit("saved", nil)`,
	} {
		_, tail, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q %v", want, r.Warnings)
		}
		main = tail
	}
	r, main = pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(registered))
	if strings.Contains(strings.Join(r.Warnings, " "), "on_menu_event") || !strings.Contains(main, "gourirt.OnMenuEvent(app,") {
		t.Fatalf("setup only %v", r.Warnings)
	}
}

func TestIncompleteSetupMenuHandlers(t *testing.T) {
	const good = `.on_menu_event(|a,e|{let _=a.emit("ready",e.id().as_ref());})`
	const setup = `.setup(|app|{
        app.set_menu(tauri::menu::Menu::new(app)?)?;
        app.on_menu_event(|a,e|{let _=a.emit("second",e.id().as_ref());});
        Ok(())
    })`
	for _, s := range []string{
		good + strings.Replace(setup, "app.on_menu_event", "other.on_menu_event", 1),
		good + strings.Replace(setup, "e.id().as_ref()", "lookup()", 1),
		setup + `.on_menu_event(|a,e|dispatch(e))`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, menuHandlersSource(s))
		if strings.Contains(main, "gourirt.WithOnMenuEvent(") || strings.Contains(main, "gourirt.OnMenuEvent(") || !strings.Contains(strings.Join(r.Warnings, " "), "on_menu_event") {
			t.Errorf("unresolved listener %s %v", s, r.Warnings)
		}
		if strings.HasPrefix(s, setup) && !strings.Contains(main, "gourirt.SetAppMenu(") {
			t.Error("lost independent setup menu")
		}
	}
}

func TestWindowMenuHandlers(t *testing.T) {
	source := desktopSetupSource(`
let panel=View::from_config(state,&state.config().app.windows[1])?
    .on_menu_event(|w,e|{
        if e.id()=="open"{
            let _=w.set_title("chosen");
            let _=w.emit("picked",e.id().as_ref());
        }
    }).build()?;
let alias=panel.clone();
alias.on_menu_event(move |w,event| match event.id().as_ref(){
    "toggle"=>{w.emit("second","later").unwrap();},
    _=>{}
});
panel.on_menu_event(|win,e|{let _=win.emit("third",e.id.0.clone());});
`)
	source = strings.Replace(source, `.run(`, `.on_menu_event(|a,e|{let _=a.emit("app",e.id().as_ref());}).run(`, 1)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	if strings.Contains(strings.Join(r.Warnings, " "), "on_menu_event") {
		t.Fatal(r.Warnings)
	}
	for _, want := range []string{
		"gourirt.WithOnMenuEvent(", `app.Emit("app", id)`, "gourirt.WithSetup(",
		".OnMenuEvent(func(window gourirt.MenuWindow, id string)", `window.SetTitle("chosen")`, `window.Emit("picked", id)`, ".Build()",
		"window1.OnMenuEvent(", `window.Emit("second", "later")`,
		"window1.OnMenuEvent(", `window.Emit("third", id)`,
	} {
		_, tail, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %s %v", want, r.Warnings)
		}
		main = tail
	}
}

func TestWindowMenuHandlerScope(t *testing.T) {
	const setup = `let main=state.get_webview_window("main").unwrap();`
	for _, expr := range []string{
		`other.on_menu_event(|w,e| {let _=w.emit("x",true);});`,
		`main.on_menu_event(|w,e| {let _=other.set_title("x");});`,
		`main.on_menu_event(|w,e| {let _=state.emit("x",true);});`,
		`let x=state.get_webview("view").unwrap();x.on_menu_event(|w,e|{let _=w.emit("picked",e.id().as_ref());});`,
		`tauri::window::WindowBuilder::new(state,"frame").on_menu_event(|w,e|dispatch(w,e)).build()?;`,
		`main.on_menu_event(|w,e| w.exit(1));`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(setup+expr))
		if strings.Contains(main, ".OnMenuEvent(") || !strings.Contains(strings.Join(r.Warnings, " "), "on_menu_event") {
			t.Errorf("wrong receiver %q %v", expr, r.Warnings)
		}
	}
	s := desktopSetupSource(setup + `main.on_menu_event(|w,e|{let _=w.set_title("local");});`)
	s = strings.Replace(s, `.run(`, `.on_menu_event(|a,e|unknown(a,e)).run(`, 1)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, s)
	if !strings.Contains(main, "window1.OnMenuEvent(") || strings.Contains(main, "gourirt.WithOnMenuEvent(") || !strings.Contains(strings.Join(r.Warnings, " "), "on_menu_event") {
		t.Fatal("lost independent window listener or warning", r.Warnings)
	}
}

func TestRequiredMenuWindows(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"binding", `let w=a.get_webview_window("main").expect("main");let _=w.show();w.set_focus().unwrap();`, []string{`window := app.WebviewWindow("main")`, `if window == nil`, "window.Show()", "window.SetFocus()"}},
		{"visibility", `let w=a.get_webview_window("tools").unwrap();if w.is_visible().unwrap(){let _=w.hide();}`, []string{`app.WebviewWindow("tools")`, "window.IsVisible()", "window.Hide()"}},
		{"direct", `let _=a.get_webview_window("main").unwrap().hide(); a.get_webview_window("tools").expect("tools").show().unwrap();`, []string{`app.WebviewWindow("main")`, "_ = window.Hide()", `app.WebviewWindow("tools")`, "if err := window.Show()"}},
		{"no result", `let w=a.get_webview_window("main");let _=w.show();`, nil},
		{"foreign", `let w=b.get_webview_window("main").unwrap();let _=w.show();`, nil},
		{"partial", `let w=a.get_webview_window("main").unwrap();let _=w.show();custom();`, nil},
		{"wrong handle", `let w=a.get_webview_window("main").unwrap();let _=x.show();`, nil},
		{"fallback", `let w=a.get_webview_window("main").unwrap_or_else(fallback);let _=w.show();`, nil},
		{"unknown suffix", `let _=a.get_webview_window("main").unwrap().hide().map_err(report);`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, menuHandlersSource(`.on_menu_event(|a,e|{`+tc.body+`})`))
			if tc.want == nil {
				if strings.Contains(main, "gourirt.WithOnMenuEvent(") {
					t.Fatal("partially migrated a menu callback")
				}
				return
			}
			rest := main
			for _, want := range tc.want {
				_, after, ok := strings.Cut(rest, want)
				if !ok {
					t.Fatalf("missing %q in order, warnings %v", want, r.Warnings)
				}
				rest = after
			}
			vetGenerated(t, r.OutputDir)
		})
	}
}

func TestRequiredRunWindowEmits(t *testing.T) {
	src := `use tauri::{Manager,Emitter,RunEvent};
 fn main(){tauri::Builder::default().build(tauri::generate_context!()).unwrap()
  .run(|app,event| match event{
   RunEvent::MenuEvent(item)=>{
    let w=app.get_webview_window("main").expect("main");
    let _=w.emit("done",true);
   },_=>{}
  });}`
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, src)
	if !strings.Contains(main, `app.GetWebviewWindow("main")`) || !strings.Contains(main, `app.Emit("done", true)`) {
		t.Fatalf("missing lookup or emission, warnings %v", r.Warnings)
	}
	vetGenerated(t, r.OutputDir)
}
