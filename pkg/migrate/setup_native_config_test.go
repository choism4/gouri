package migrate

import (
	"strings"
	"testing"
)

func TestSetupNativeWindowCopies(t *testing.T) {
	const prefix = `use tauri::{Manager,window::WindowBuilder as Frame,webview::WebviewBuilder as Panel,LogicalPosition as Pt,LogicalSize as Sz};
    fn main(){tauri::Builder::default().setup(|app|{`
	const body = `let mut frame=app.config().app.windows[1].clone();frame.title="Document".into();
    let host=Frame::from_config(app,&frame)?.visible(false).build()?;
    let mut child=frame.clone();child.label="notes".into();
    host.add_child(Panel::from_config(&child),Pt::new(2.,6.),Sz::new(230.,166.))?;`
	const end = `Ok(())}).run(tauri::generate_context!()).unwrap();}`
	cargo := strings.Replace(setupActionsCargo, `tauri="2"`, `tauri={version="2",features=["unstable"]}`, 1)
	report, main := pluginApp(t, setupActionsConfig, cargo, prefix+body+end)
	for _, part := range []string{"windowOptions1 := cfg.App.Windows[1]", `window.Title = "Document"`, "gourirt.WindowBuilderFromOptions(app, windowOptions1).Visible(false)", "windowOptions4 := windowOptions1", `window.Label = "notes"`, "gourirt.WebviewBuilderFromOptions(windowOptions4)"} {
		_, rest, ok := strings.Cut(main, part)
		if !ok {
			t.Fatalf("missing %q in %v", part, report.Warnings)
		}
		main = rest
	}
	report, main = pluginApp(t, setupActionsConfig, cargo, prefix+strings.Replace(body, `"notes".into()`, `label()`, 1)+end)
	if strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(report.Warnings, " "), "WithSetup") {
		t.Fatalf("partial native setup: %v", report.Warnings)
	}
}
