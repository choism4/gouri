package migrate

import (
	"strings"
	"testing"
)

func TestVisibilityGuardInMenuAndTray(t *testing.T) {
	const toggle = `if let Some(w) = a.get_webview_window("details") {
    if ! w.is_visible().unwrap_or(false) {
        let _ = w.show();
        let _ = w.set_focus();
    } else {
        w.hide().unwrap();
    }
 }`
	for name, body := range map[string]string{
		"app":   menuHandlersSource(`.on_menu_event(|a,e|if e.id()=="toggle"{` + toggle + `})`),
		"setup": desktopSetupSource(`state.on_menu_event(|a,e|{` + toggle + `});`),
		"tray": trayImports + desktopSetupSource(`TrayIconBuilder::new().on_tray_icon_event(|tray,e| {
     if let TrayIconEvent::Click{ button:MouseButton::Left,button_state:MouseButtonState::Up,.. }=e{
      let a=tray.app_handle();`+toggle+`
     }
   }).build(state)?;`),
	} {
		t.Run(name, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, trayCargo, body)
			for _, want := range []string{`app.WebviewWindow("details")`, `visible, err := window.IsVisible()`, `visible = false`, `if !visible {`, `_ = window.Show()`, `_ = window.SetFocus()`, `} else {`, `if err := window.Hide()`} {
				_, tail, ok := strings.Cut(main, want)
				if !ok {
					t.Fatalf("missing %s, warnings %v", want, r.Warnings)
				}
				main = tail
			}
		})
	}
}

func TestWindowMenuVisibilityGuard(t *testing.T) {
	for _, tc := range []struct{ query, want string }{
		{"unwrap()", "panic(err)"}, {`expect("check")`, "panic("},
		{"unwrap_or_default()", "visible = false"}, {"unwrap_or ( true )", "visible = true"},
	} {
		s := desktopSetupSource(`let main=state.get_webview_window("main").unwrap();
    main.on_menu_event(|w,e|{if w.is_visible().` + tc.query + ` { let _=w.emit("shown",e.id().as_ref()); }});`)
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, s)
		for _, want := range []string{"window.IsVisible()", tc.want, `if visible {`, `window.Emit("shown", id)`} {
			if !strings.Contains(main, want) {
				t.Errorf("%s missing %q: %v", tc.query, want, r.Warnings)
			}
		}
	}
}

func TestVisibilityGuardRejectsPartialHandlers(t *testing.T) {
	for _, bad := range []string{
		`if other.is_visible().unwrap() { let _=w.hide(); }`,
		`if w.is_visible().unwrap_or(check()) { let _=w.hide(); }`,
		`if w.is_visible().unwrap() && enabled { let _=w.hide(); }`,
		`if w.is_visible().unwrap() { let _=w.hide(); } else { log(); }`,
		`if w.is_visible().unwrap() { let _=w.hide(); } after();`,
		`if w.is_visible().unwrap() { let _=w.hide(); } else if ok {let _=w.show();}`,
	} {
		s := menuHandlersSource(`.on_menu_event(|a,e|{ if let Some(w)=a.get_webview_window("main") {` + bad + `} })`)
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, s)
		if strings.Contains(main, "WithOnMenuEvent(") || !strings.Contains(strings.Join(r.Warnings, " "), "on_menu_event") {
			t.Errorf("partial %s, warnings %v", bad, r.Warnings)
		}
	}
}
