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
		{"with options", `fn main(){` + strings.Replace(direct, ".build()", `.title(dynamic()).build()`, 1) + `}`, "", true},
		{"string", `fn main(){let x=r#"` + direct + `"#;}`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, main := pluginApp(t, conf, cargo, tc.source)
			if got := strings.Count(main, "gourirt.WithSetup("); got > 1 || (got == 1) != (tc.order != "") {
				t.Fatalf("%d setup hooks, warnings %v", got, report.Warnings)
			}
			if tc.order != "" {
				rest := main
				for _, idx := range strings.Split(tc.order, ", ") {
					var found bool
					_, rest, found = strings.Cut(rest, "gourirt.WebviewWindowBuilderFromConfig(app, cfg.App.Windows["+idx+"]).Build()")
					if !found {
						t.Errorf("missing configuration selection %s", tc.order)
					}
				}
			}
			if strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") != tc.manual {
				t.Errorf("unexpected setup warning %v", report.Warnings)
			}
		})
	}
}

func TestMigrateSetupBuilders(t *testing.T) {
	const conf = `{"identifier":"org.example.builder","app":{"windows":[{"label":"deferred","create":false}]}}`
	const cargo = `[package]
name="builder"
version="1.0.0"
[dependencies]
tauri="2"
`
	const before = `use tauri::{WebviewWindowBuilder as View,WebviewUrl as Url};
pub fn run() {
 tauri::Builder::default()
 .setup(move |state| {
 `
	const end = `Ok(())}).run(tauri::generate_context!()).unwrap();
}`
	const first = `View::new(state, "new", Url::default()).build()?;`
	const second = `View::from_config(state.handle(), &state.config().app.windows[0])?
     .title("changed").focused(false).build().expect("panel");`
	const third = `let _aux=View::new(state.handle(), r#"sidebar"#, Url::App("sub/page,1.html".into()),)
     .title("A, \"title\" ✓").position(-10.5, 12.0).inner_size(4_12.5_f64,3.0e2,)
     .resizable(false).always_on_top(true).visible(false).center().build().unwrap();`
	report, main := pluginApp(t, conf, cargo, before+first+second+third+end)
	if strings.Count(main, "gourirt.WithSetup(") != 1 {
		t.Fatalf("missing setup, warnings %v", report.Warnings)
	}
	for _, want := range []string{
		`gourirt.NewWebviewWindowBuilder(app, "new", "index.html").Build()`,
		`if 0 >= len(cfg.App.Windows)`,
		`gourirt.WebviewWindowBuilderFromConfig(app, cfg.App.Windows[0]).Title("changed").Focused(false).Build()`,
		`gourirt.NewWebviewWindowBuilder(app, "sidebar", "sub/page,1.html").Title("A, \"title\" ✓").Position(-10.5, 12).InnerSize(412.5, 300).Resizable(false).AlwaysOnTop(true).Visible(false).Center().Build()`,
	} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %s in setup", want)
		}
	}
	for _, tt := range []struct{ name, find, replace string }{
		{"label", `r#"sidebar"#`, `next_label()`},
		{"wrong host", "state.handle()", "other.handle()"},
		{"external", `Url::App("sub/page,1.html".into())`, `Url::External(endpoint()?)`},
		{"runtime url", `"sub/page,1.html"`, `path()`},
		{"custom url", `"sub/page,1.html"`, `"custom:page"`},
		{"authority", `"sub/page,1.html"`, `"//example.test"`},
		{"other type", "Url::App", "own::WebviewUrl::App"},
		{"computed text", `"A, \"title\" ✓"`, `format!("{}", text)`},
		{"computed flag", ".resizable(false)", ".resizable(!locked)"},
		{"computed size", "4_12.5_f64", "width()"},
		{"number range", "4_12.5_f64", "1.0e5000"},
		{"method", ".center()", ".apply()"},
		{"unhandled result", ".build().unwrap()", ".build()"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := strings.Replace(third, tt.find, tt.replace, 1)
			if body == third {
				t.Fatal("test replacement did not match")
			}
			report, main := pluginApp(t, conf, cargo, before+first+body+end)
			if strings.Contains(main, "gourirt.WithSetup(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
				t.Fatalf("partially transferred setup or missing warning: %v", report.Warnings)
			}
		})
	}
}
