package migrate

import (
	"strings"
	"testing"
)

func TestMigrateSetupWindows(t *testing.T) {
	const conf = `{"identifier":"org.example.windows","app":{"windows":[{"label":"auto"},{"label":"panel","create":false,"title":"Setup"},{"label":"later","create":false}]}}`
	const cargo = `[package]
name="windows"
version="1.0.0"
[dependencies]
tauri="2"
`
	const create = `tauri::WebviewWindowBuilder::from_config(app, &app.config().app.windows[1])?.build()?;`
	const direct = `tauri::Builder::default().setup(|app|{` + create + ` Ok(())}).run(tauri::generate_context!()).expect("error");`
	for _, tc := range []struct {
		name, source, order string
		manual              bool
	}{
		{"entry", `fn main(){` + direct + `}`, "1", false},
		{"alias", `use tauri::{Builder as Host,WebviewWindowBuilder as View};
   pub fn run(){
    Host::default()
      .plugin(tauri_plugin_fs::init())
      .setup(move |state| {
        let _panel=View::from_config(state.handle(), &state.config().app.windows[2],)
          .expect("config").build().unwrap();
        View::from_config(state,&state.config().app.windows[1])?.build()?;
        Ok(())
      })
      .invoke_handler(tauri::generate_handler![example])
      .run(tauri::generate_context!()).unwrap();
   }`, "2, 1", false},
		{"nested", `fn main(){` + strings.Replace(direct, create, "if enabled() {"+create+"}", 1) + `}`, "", true},
		{"mixed", `fn main(){` + strings.Replace(direct, create, create+" custom()?;", 1) + `}`, "", true},
		{"helper", `fn unused(){` + direct + `}`, "", false},
		{"other app", `fn main(){` + strings.Replace(direct, "&app.config", "&other.config", 1) + `}`, "", true},
		{"dynamic", `fn main(){` + strings.Replace(direct, "[1]", "[chosen()]", 1) + `}`, "", true},
		{"other builder", `fn main(){` + strings.Replace(direct, "tauri::WebviewWindowBuilder", "custom::WebviewWindowBuilder", 1) + `}`, "", true},
		{"conditional", `fn main(){if test(){` + direct + `}}`, "", true},
		{"conditional entry", `#[cfg(windows)] fn main(){` + direct + `}`, "", true},
		{"with options", `fn main(){` + strings.Replace(direct, ".build()", `.title("changed").build()`, 1) + `}`, "", true},
		{"string", `fn main(){let x=r#"` + direct + `"#;}`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, main := pluginApp(t, conf, cargo, tc.source)
			if got := strings.Count(main, "gourirt.WithSetup("); got > 1 || (got == 1) != (tc.order != "") {
				t.Fatalf("%d setup hooks, warnings %v", got, report.Warnings)
			}
			if tc.order != "" && (!strings.Contains(main, "[]int{"+tc.order+"}") || !strings.Contains(main, "app.CreateWindow(cfg.App.Windows[index])")) {
				t.Errorf("missing configuration selection %s", tc.order)
			}
			if strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") != tc.manual {
				t.Errorf("unexpected setup warning %v", report.Warnings)
			}
		})
	}
}
