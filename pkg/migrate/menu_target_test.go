package migrate

import (
	"strings"
	"testing"
)

func TestTargetedMenuEvents(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`"main"`, `"main"`},
		{`"*"`, `"*"`},
		{`To::labeled("main")`, `"main"`},
		{`To::app()`, `gourirt.EventTarget{Kind: gourirt.TargetApp}`},
		{`tauri::EventTarget::Any`, `gourirt.EventTarget{Kind: gourirt.TargetAny}`},
		{`To::webview_window("editor")`, `gourirt.EventTarget{Kind: gourirt.TargetWebviewWindow, Label: "editor"}`},
		{`To::Window { label: "other".into() }`, `gourirt.EventTarget{Kind: gourirt.TargetWindow, Label: "other"}`},
		{`To::webview("wv".to_string())`, `gourirt.EventTarget{Kind: gourirt.TargetWebview, Label: "wv"}`},
	} {
		source := `use tauri::EventTarget as To;` + menuHandlersSource(`.on_menu_event(|a,e|{let _=a.emit_to(`+tc.input+`,"picked",e.id().as_ref());})`)
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
		if !strings.Contains(main, `_ = gourirt.EmitTo(app, `+tc.want+`, "picked", id)`) {
			t.Errorf("%s not migrated: %v", tc.input, r.Warnings)
		}
	}
}

func TestTargetedWindowMenuAndTray(t *testing.T) {
	source := trayImports + desktopSetupSource(`
   let main=state.get_webview_window("main").unwrap();
   main.on_menu_event(|win,e| {win.emit_to("detail","window",e.id().as_ref()).unwrap();});
   TrayIconBuilder::new().on_tray_icon_event(|icon,ev|{
     let _=icon.app_handle().emit_to("main","tray",&ev);
   }).build(state)?;
   state.on_menu_event(|app,e|{
      if let Some(win)=app.get_webview_window("detail"){
        let _=win.emit_to("main","exists",true);
        let _=win.emit("changed",());
      }
   });
 `)
	r, main := pluginApp(t, setupActionsConfig, trayCargo, source)
	for _, want := range []string{`if err := gourirt.EmitTo(window, "detail", "window", id)`, `gourirt.EmitTo(app, "main", "tray", event)`, `app.WebviewWindow("detail")`, `gourirt.EmitTo(app, "main", "exists", true)`, `app.Emit("changed", nil)`} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s: %v", want, r.Warnings)
		}
	}
}

func TestTargetedEventNeedsKnownDestination(t *testing.T) {
	for _, dest := range []string{`unresolved()`, `foreign::EventTarget::any()`, `tauri::EventTarget::window(computed())`, `tauri::EventTarget::Webview { label: call() }`, `unknown`} {
		source := menuHandlersSource(`.on_menu_event(|a,e|{let _=a.emit("other",());let _=a.emit_to(` + dest + `,"x",true);})`)
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
		if strings.Contains(main, "WithOnMenuEvent(") || !strings.Contains(strings.Join(r.Warnings, " "), "on_menu_event") {
			t.Errorf("partly migrated %s: %v", dest, r.Warnings)
		}
	}
}
