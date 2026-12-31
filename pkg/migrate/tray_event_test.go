package migrate

import (
	"strings"
	"testing"
)

const trayImports = `use tauri::{tray::{TrayIconBuilder, TrayIconEvent, MouseButton, MouseButtonState},Emitter};
`

func TestMigrateTrayClickHandlers(t *testing.T) {
	const show = `if let Some(win)=app.get_webview_window("main"){let _=win.show();let _=win.unminimize();let _=win.set_focus();}`
	const match = `TrayIconEvent::Click { button: MouseButton::Left, button_state: MouseButtonState::Up, .. }`
	const outer = `.on_tray_icon_event(|app,event|{let _=app.emit("first",&event);})`
	const after = `.on_tray_icon_event(|app,event|{let _=app.emit("second",event.id().as_ref());})`
	source := trayImports + desktopSetupSource(`
     let _tray=TrayIconBuilder::with_id("status")
      .on_tray_icon_event(move |tray, event| {
       if let `+match+` = event {
        let app=tray.app_handle();
        `+show+`
       }
      }).build(state)?;
     state.handle().on_tray_icon_event(|app, ev| {
       match ev {
        TrayIconEvent::DoubleClick{button: MouseButton::Right, ..} => {let _=app.emit("right",());},
        _ => {}
       }
     });
     state.get_webview_window("main").unwrap().set_title("ready")?;
 `)
	source = strings.Replace(source, ".setup(", outer+".setup(", 1)
	source = strings.Replace(source, ".run(", after+".run(", 1)
	r, main := pluginApp(t, setupActionsConfig, trayCargo, source)
	if strings.Contains(strings.Join(r.Warnings, " "), "on_tray_icon_event") {
		t.Fatal(r.Warnings)
	}
	for _, want := range []string{
		"gourirt.WithOnTrayIconEvent(", `app.Emit("first", event)`, "gourirt.WithOnTrayIconEvent(", `app.Emit("second", event.ID)`,
		"gourirt.WithSlimSetup(", "gourirt.AddTrayIcon(app,", `ID: trayString("status")`, "OnTrayIconEvent: func(app gourirt.TrayApp, event gourirt.TrayIconEvent)",
		"event.Type == gourirt.TrayIconEventClick && event.Button == gourirt.MouseButtonLeft && event.ButtonState == gourirt.MouseButtonStateUp",
		`app.WebviewWindow("main")`, "window.Show()", "window.Unminimize()", "window.SetFocus()",
		"gourirt.OnTrayIconEvent(app,", "event.Type == gourirt.TrayIconEventDoubleClick && event.Button == gourirt.MouseButtonRight", `app.Emit("right", nil)`, `.SetTitle("ready")`,
	} {
		_, tail, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
		main = tail
	}
}

func TestTrayEventReceivers(t *testing.T) {
	for _, v := range []struct{ body, want string }{
		{`let _=icon.app_handle().emit("tray",ev);`, `app.Emit("tray", event)`},
		{`let _=icon.app_handle().emit("id",ev.id().as_ref());`, `app.Emit("id", event.ID)`},
		{`let app=icon.app_handle(); match ev {TrayIconEvent::Enter{..} => {let _=app.emit("enter",true);}, _=>{},}`, `event.Type == gourirt.TrayIconEventEnter`},
		{`if let TrayIconEvent::Click{button:MouseButton::Right,..}=ev {if let Some(w)=icon.app_handle().get_webview_window("main"){let _=w.hide();}}`, `window.Hide()`},
	} {
		s := trayImports + desktopSetupSource(`TrayIconBuilder::new().on_tray_icon_event(|icon,ev|{`+v.body+`}).build(state)?;`)
		r, main := pluginApp(t, setupActionsConfig, trayCargo, s)
		if !strings.Contains(main, v.want) {
			t.Errorf("missing %s for %s, warnings %v", v.want, v.body, r.Warnings)
		}
	}
}

func TestTrayEventUnsupportedBranch(t *testing.T) {
	for _, bad := range []string{
		`if let TrayIconEvent::Click{button:MouseButton::Left,..}=unknown {let _=icon.app_handle().emit("bad",true);}`,
		`if let TrayIconEvent::Click{button:other::MouseButton::Left,..}=event {let _=icon.app_handle().emit("bad",true);}`,
		`if let TrayIconEvent::Click{button_state:MouseButtonState::Down,..}=event {let _=other.app_handle().emit("bad",true);}`,
		`if let TrayIconEvent::Click{button:MouseButton::Left,..}=event {let _=icon.app_handle().emit("bad",true);}else{fallback();}`,
		`let app=other.app_handle();let _=app.emit("bad",event);`,
		`let app=icon.app_handle();match event {TrayIconEvent::Move{..} => {let _=app.emit("move",());},_=>exit()}`,
		`if let TrayIconEvent::Move{position,..}=event{let _=icon.app_handle().emit("bad",position);}`,
		`if let TrayIconEvent::DoubleClick{button_state:MouseButtonState::Up,..}=event {let _=icon.app_handle().emit("bad",true);}`,
		`let _=icon.emit("bad",());`,
	} {
		source := trayImports + desktopSetupSource(`TrayIconBuilder::new().on_tray_icon_event(|icon,event|{`+bad+`}).build(state)?;`)
		r, main := pluginApp(t, setupActionsConfig, trayCargo, source)
		if strings.Contains(main, "gourirt.AddTrayIcon(") || !strings.Contains(strings.Join(r.Warnings, " "), "on_tray_icon_event") {
			t.Errorf("partial tray handler: %s, warnings %v", bad, r.Warnings)
		}
	}
}

func TestTrayHandlersRequireTheWholeGroup(t *testing.T) {
	source := trayImports + desktopSetupSource(`
     state.on_tray_icon_event(|a,e|{let _=a.emit("a",e);});
     TrayIconBuilder::new().on_tray_icon_event(|icon,e|{let _=icon.app_handle().emit("b",e);}).build(state)?;
 `)
	source = strings.Replace(source, ".setup(", `.on_tray_icon_event(|app,event|route(app,event)).setup(`, 1)
	r, main := pluginApp(t, setupActionsConfig, trayCargo, source)
	if strings.Contains(main, "OnTrayIconEvent") || !strings.Contains(main, "gourirt.AddTrayIcon(") || !strings.Contains(strings.Join(r.Warnings, " "), "on_tray_icon_event") {
		t.Fatal("partial tray listeners", r.Warnings)
	}
}

func TestTrayEventImports(t *testing.T) {
	const body = `TrayIconBuilder::new().on_tray_icon_event(|t,e|{
   if let TrayIconEvent::Click {button:MouseButton::Left,button_state:MouseButtonState::Up,..}=e{
    let _=t.app_handle().emit("left",());
   }
 }).build(state)?;`
	for _, v := range []struct {
		imports string
		ok      bool
	}{
		{"use tauri::tray::*;", true},
		{"use tauri::tray::*;use unrelated::*;", false},
		{"use tauri::tray::*;use other::MouseButton;", false},
		{"use other::tray::*;", false},
	} {
		r, main := pluginApp(t, setupActionsConfig, trayCargo, v.imports+"\n"+desktopSetupSource(body))
		if strings.Contains(main, "gourirt.MouseButtonStateUp") != v.ok || strings.Contains(strings.Join(r.Warnings, " "), "on_tray_icon_event") == v.ok {
			t.Errorf("imports %q, warnings %v", v.imports, r.Warnings)
		}
	}
}
