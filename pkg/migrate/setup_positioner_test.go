package migrate

import (
	"strings"
	"testing"
)

func TestPositionerInSetup(t *testing.T) {
	const cargo = `[package]
name="app"
[dependencies]
tauri={version="2", features=["unstable"]}
tauri-plugin-positioner={version="2.4", features=["tray-icon"]}
`
	const start = `use tauri_plugin_positioner::{WindowExt,Position as P};
 use tauri_plugin_positioner::Position::LeftCenter;
 const CORNER:P=P::TopLeft;
 fn main(){tauri::Builder::default().plugin(tauri_plugin_positioner::init()).setup(|app|{
 let w=app.get_webview_window("main").unwrap();
 w.set_title("Before")?;
 `
	const end = `w.set_title("After")?;Ok(())}).run(tauri::generate_context!()).unwrap();}`
	for _, tc := range []struct {
		name, stmt string
		want       []string
	}{
		{"window", `w.move_window(P::TopRight)?;let _=w.move_window(LeftCenter);`, []string{"if err := tauriplugin.MoveWindow(app, window", ".Label(), tauriplugin.TopRight)", "_ = tauriplugin.MoveWindow(app, window", ".Label(), tauriplugin.LeftCenter)"}},
		{"lookup", `app.get_webview_window("editor").unwrap().move_window(CORNER).expect("move");`, []string{`"editor"`, "tauriplugin.MoveWindow(app, window", ".Label(), tauriplugin.TopLeft)"}},
		{"conditional", `if let Some(v)=app.get_webview_window("reader"){v.move_window_constrained(tauri_plugin_positioner::Position::TrayCenter).unwrap();}`, []string{`"reader"`, "tauriplugin.MoveWindowConstrained(app, window", ".Label(), tauriplugin.TrayCenter)"}},
		{"native", `let v=app.get_window("reader").unwrap();v.move_window(P::BottomCenter)?;`, []string{`GetWindow(app, "reader")`, "tauriplugin.MoveWindow(app, window", ".Label(), tauriplugin.BottomCenter)"}},
		{"direct native", `app.get_window("main").unwrap().move_window(P::BottomLeft)?;`, []string{`GetWindow(app, "main")`, "tauriplugin.MoveWindow(app, window", ".Label(), tauriplugin.BottomLeft)"}},
		{"foreign", `w.move_window(other::Position::BottomLeft)?;`, nil},
		{"dynamic", `w.move_window(choose())?;`, nil},
		{"partial", `w.move_window(P::Center)?;w.move_window(P::Other)?;`, nil},
		{"unknown result", `w.move_window(P::Center).map_err(custom)?;`, nil},
		{"child", `let child=app.get_webview("reader").unwrap();child.move_window(P::Center)?;`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, cargo, start+tc.stmt+end)
			if tc.want == nil {
				if strings.Contains(main, "tauriplugin.MoveWindow") || strings.Contains(main, `.SetTitle("Before")`) {
					t.Fatal("partial positioning setup was emitted")
				}
				return
			}
			rest := main
			for _, part := range append(append([]string{`.SetTitle("Before")`}, tc.want...), `.SetTitle("After")`) {
				_, tail, ok := strings.Cut(rest, part)
				if !ok {
					t.Fatalf("missing %q in order, warnings %q", part, r.Warnings)
				}
				rest = tail
			}
			vetGenerated(t, r.OutputDir)
		})
	}
}

func TestPositionerCallbacks(t *testing.T) {
	const pre = `use tauri_plugin_positioner::{WindowExt, Position as At};
use tauri::{Manager,Listener};
fn main(){tauri::Builder::default().plugin(tauri_plugin_positioner::init())`
	const cargo = `[package]
name="app"
[dependencies]
tauri={version="2",features=["unstable","tray-icon"]}
tauri-plugin-positioner={version="2.4",features=["tray-icon"]}
`
	for _, tc := range []struct{ name, body, match string }{
		{"listen", `.setup(|app|{let w=app.get_webview_window("main").unwrap(); app.listen("move",move |_|{let _=w.move_window(At::Center);});Ok(())})`, `tauriplugin.MoveWindow(app, window1.Label(), tauriplugin.Center)`},
		{"lookup", `.setup(|app|{let h=app.handle().clone();app.once("move",move |_|{if let Some(w)=h.get_window("main"){w.move_window(At::TopCenter).unwrap();}});Ok(())})`, `if err := tauriplugin.MoveWindow(app, window0.Label(), tauriplugin.TopCenter)`},
		{"menu", `.on_menu_event(|app,e|{if e.id()=="pick"{if let Some(w)=app.get_webview_window("main"){let _=w.move_window(At::LeftCenter);}}})`, `_ = tauriplugin.MoveWindow(app, window.Label(), tauriplugin.LeftCenter)`},
		{"tray", `.on_tray_icon_event(|app,e|{if let Some(w)=app.get_webview_window("main"){w.move_window_constrained(At::TrayCenter).expect("move");}})`, `if err := tauriplugin.MoveWindowConstrained(app, window.Label(), tauriplugin.TrayCenter)`},
		{"ready", `.build(tauri::generate_context!()).unwrap().run(|app,e|match e{tauri::RunEvent::Ready=>{app.get_window("main").unwrap().move_window(At::BottomRight).unwrap();},_=>{}});`, `if err := tauriplugin.MoveWindow(app, window.Label(), tauriplugin.BottomRight)`},
		{"unresolved", `.on_menu_event(|app,e|{if let Some(w)=app.get_webview_window("main"){let _=w.move_window(At::Center); let _=w.move_window(choice());}})`, ""},
		{"child", `.setup(|app|{let w=app.get_webview("main").unwrap();app.listen("move",move |_|{let _=w.move_window(At::Center);});Ok(())})`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			end := `.run(tauri::generate_context!()).unwrap();}`
			if tc.name == "ready" {
				end = "}"
			}
			r, main := pluginApp(t, setupActionsConfig, cargo, pre+tc.body+end)
			if tc.match == "" {
				if strings.Contains(main, "tauriplugin.MoveWindow") {
					t.Fatal("partial callback was emitted")
				}
				return
			}
			if !strings.Contains(main, tc.match) {
				t.Fatalf("missing %s, warnings %v", tc.match, r.Warnings)
			}
			vetGenerated(t, r.OutputDir)
		})
	}
}

func TestPositionerTrayCallbacks(t *testing.T) {
	const cargo = `[package]
name="app"
[dependencies]
tauri={version="2",features=["tray-icon"]}
tauri-plugin-positioner={version="2.4",features=["tray-icon"]}
`
	const pre = `use tauri::{Manager,tray::{TrayIconBuilder,TrayIconEvent}};
use tauri_plugin_positioner::{WindowExt,Position as At,on_tray_event as record};
fn main(){tauri::Builder::default().plugin(tauri_plugin_positioner::init())`
	const save = `tauriplugin.OnTrayEvent(app, event)`
	const click = `if let TrayIconEvent::Click{..}=ev`
	const action = `if let Some(w)=app.get_webview_window("main"){let _=w.move_window_constrained(At::TrayRight);}`
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"all", `.on_tray_icon_event(|app,ev|tauri_plugin_positioner::on_tray_event(app,&ev))`, []string{"WithOnTrayIconEvent(", save}},
		{"before filter", `.on_tray_icon_event(|app,ev|{record(app,&ev);` + click + `{` + action + `}})`, []string{save, "event.Type == gourirt.TrayIconEventClick", "tauriplugin.MoveWindowConstrained(app,"}},
		{"inside filter", `.on_tray_icon_event(|app,ev|{` + click + `{record(app,&ev);` + action + `}})`, []string{"event.Type == gourirt.TrayIconEventClick", save, "tauriplugin.MoveWindowConstrained(app,"}},
		{"run", `.build(tauri::generate_context!()).unwrap().run(|app,e|match e{tauri::RunEvent::TrayIconEvent(ev)=>{record(app,&ev);` + action + `},_=>{}});`, []string{"RunEventTrayIconEvent", save, "tauriplugin.MoveWindowConstrained(app,"}},
		{"icon", `.setup(|app|{let _tray=TrayIconBuilder::new().on_tray_icon_event(|icon,ev| {tauri_plugin_positioner::on_tray_event(icon.app_handle(),&ev);}).build(app)?;Ok(())})`, []string{"OnTrayIconEvent:", save}},
		{"local", `.setup(|s|{let _tray=TrayIconBuilder::new().on_tray_icon_event(|icon,ev| {let app=icon.app_handle();record(app,&ev);` + action + `}).build(s)?;Ok(())})`, []string{"OnTrayIconEvent:", save, "tauriplugin.MoveWindowConstrained(app,"}},
		{"unknown event", `.on_tray_icon_event(|app,ev|{record(app,&old);` + action + `})`, nil},
		{"other app", `.on_tray_icon_event(|app,ev|{record(other,&ev);` + action + `})`, nil},
		{"foreign", `.on_tray_icon_event(|app,ev|{other::on_tray_event(app,&ev);` + action + `})`, nil},
		{"unhandled", `.on_tray_icon_event(|app,ev|{record(app,&ev);custom(ev);})`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			end := `.run(tauri::generate_context!()).unwrap();}`
			if tc.name == "run" {
				end = "}"
			}
			r, main := pluginApp(t, setupActionsConfig, cargo, pre+tc.body+end)
			if tc.want == nil {
				if strings.Contains(main, save) || strings.Contains(main, "tauriplugin.MoveWindow") {
					t.Fatal("partial tray handler")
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
