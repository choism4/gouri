package migrate

import (
	"strings"
	"testing"
)

func TestSetupDebugInspector(t *testing.T) {
	source := desktopSetupSource(`let win=state.get_webview_window("main").unwrap();
 win.set_title("Project")?;
 #[cfg(debug_assertions)]
 {
   win.open_devtools();
   win.set_title("Inspect")?;
 }
 View::from_config(state,&state.config().app.windows[1])?.build()?;`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	for _, part := range []string{`.SetTitle("Project")`, `if gourirt.IsDevelopment() {`, `window1.OpenDevtools()`, `.SetTitle("Inspect")`, `WebviewWindowBuilderFromConfig(app, cfg.App.Windows[1])`} {
		var ok bool
		_, main, ok = strings.Cut(main, part)
		if !ok {
			t.Fatalf("missing %q, warnings %v", part, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestSetupWebviewInspector(t *testing.T) {
	cargo := strings.Replace(setupActionsCargo, `tauri="2"`, `tauri={version="2",features=["devtools","unstable"]}`, 1)
	source := desktopSetupSource(`let tab=state.get_webview("main").unwrap();
 tab.open_devtools();
 let _=tab.close_devtools();
 View::from_config(state,&state.config().app.windows[1])?.on_page_load(|w,_|{w.close_devtools();}).build()?;`)
	source = strings.Replace(source, ".setup(", `.on_page_load(|v,_| { v.open_devtools(); }).setup(`, 1)
	r, main := pluginApp(t, setupActionsConfig, cargo, source)
	for _, part := range []string{"OpenDevtools()", "CloseDevtools()"} {
		if count := strings.Count(main, part); count != 2 {
			t.Fatalf("%d calls of %s, warnings %v", count, part, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestInspectorRequiresWebviewAndUnitCall(t *testing.T) {
	for _, bad := range []string{
		`state.get_window("main").unwrap().open_devtools();`,
		`state.get_webview("main").unwrap().close_devtools(true);`,
		`state.get_webview_window("main").unwrap().open_devtools().unwrap();`,
	} {
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, desktopSetupSource(`state.get_webview_window("main").unwrap().hide()?;`+bad))
		if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, "\n"), "WithSetup") {
			t.Errorf("partial setup for %s, warnings %v", bad, r.Warnings)
		}
	}
}
