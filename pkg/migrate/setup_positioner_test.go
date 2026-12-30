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
