package migrate

import (
	"strings"
	"testing"
)

const setupActionsCargo = `[package]
name="edit"
version="0.1.0"
[dependencies]
tauri="2"
`

const setupActionsConfig = `{"identifier":"org.example.edit","app":{"windows":[{"label":"main"},{"label":"tools","create":false}]}}`

func desktopSetupSource(body string) string {
	return `use tauri::{Manager, WebviewWindowBuilder as View};
fn main(){
 tauri::Builder::default().setup(move |state|{
 ` + body + `
 Ok(())
 }).run(tauri::generate_context!()).unwrap();
}`
}

func TestSetupWindowActions(t *testing.T) {
	source := desktopSetupSource(`let window = state.handle().get_webview_window("main").expect("start");
 window.set_title("Files; settings")?;
 let later = View::from_config(state, &state.config().app.windows[1])?.visible(false).build().unwrap();
 window.hide().expect("hidden");
 later.center()?;
 later.show()?;
 let window = state.get_webview_window("tools",).unwrap();
 window.set_focus()?;
 state.get_webview_window("main").unwrap().set_title("Waiting…").unwrap();
 state.get_webview_window("tools").unwrap();`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, want := range []string{
		`window1, ok := gourirt.GetWebviewWindow(app, "main")`,
		`window1.SetTitle("Files; settings")`,
		`window3Created, err := gourirt.WebviewWindowBuilderFromConfig(app, cfg.App.Windows[1]).Visible(false).Build()`,
		`window3, ok := gourirt.GetWebviewWindow(app, window3Created.ID())`,
		`window1.Hide()`,
		`window3.Center()`,
		`window3.Show()`,
		`gourirt.GetWebviewWindow(app, "tools")`,
		`.SetFocus()`,
		`gourirt.GetWebviewWindow(app, "main")`,
		`.SetTitle("Waiting…")`,
		`if _, ok := gourirt.GetWebviewWindow(app, "tools"); !ok`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupWindowActionRequiresCompleteSource(t *testing.T) {
	const first = `let w=state.get_webview_window("main").unwrap(); w.hide()?;`
	for _, extra := range []string{
		`w.set_title(compute())?;`,
		`w.hide();`, `let _ = w.show();`,
		`let w = state.get_webview_window(chosen()).unwrap();`,
		`let w = state.get_webview_window("panel").unwrap_or_else(replace);`,
		`let w = other.get_webview_window("panel").unwrap();`,
		`let state = state.get_webview_window("panel").unwrap();`,
		`other.show()?;`, `w.set_resizable(read_enabled())?;`,
		`w.set_title("before".to_owned() + "after")?;`,
		`w.set_custom(true)?;`, `if yes(){ w.show()?; }`,
		`w.show()?; custom()?;`,
		`w.show().expect(error_message());`,
		`w.set_title("foo").map_err(convert)?;`,
	} {
		t.Run(extra, func(t *testing.T) {
			r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(first+extra))
			if strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(r.Warnings, "\n"), "WithSetup") {
				t.Fatalf("transferred partial setup or missing manual warning: %v", r.Warnings)
			}
		})
	}
}
