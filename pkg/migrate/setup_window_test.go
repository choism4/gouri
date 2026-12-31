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
		{"reassignment", `fn main(){
 use tauri::Builder as Desktop;
 let mut host=Desktop::default();
 host=host.setup(|app|{` + create + ` Ok(())});
 let ready=host.invoke_handler(tauri::generate_handler![read]);
 ready.run(tauri::generate_context!()).unwrap();
}`, "1", false},
		{"shadow", `fn main(){
 let host=tauri::Builder::default();
 #[cfg(desktop)] let host=host.setup(|app|{` + create + ` Ok(())});
 host.run(tauri::generate_context!()).unwrap();
}`, "1", false},
		{"other receiver", `fn main(){let host=tauri::Builder::default().setup(|app|{` + create + ` Ok(())});other.run(tauri::generate_context!());}`, "", true},
		{"interleaved", `fn main(){let host=tauri::Builder::default().setup(|app|{` + create + ` Ok(())});f();host.run(tauri::generate_context!());}`, "", true},
		{"branch", `fn main(){let host=tauri::Builder::default();#[cfg(windows)] let host=host.setup(|app|{` + create + ` Ok(())});host.run(tauri::generate_context!());}`, "", true},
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
			if got := strings.Count(main, "gourirt.WithSlimSetup("); got > 1 || (got == 1) != (tc.order != "") {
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
	if strings.Count(main, "gourirt.WithSlimSetup(") != 1 {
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
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
				t.Fatalf("partially transferred setup or missing warning: %v", report.Warnings)
			}
		})
	}
}

func TestMigrateSetupInitialization(t *testing.T) {
	const conf = `{"identifier":"org.example.windows","app":{"windows":[{"label":"panel","create":false}]}}`
	const cargo = `[package]
name = "example"
version = "0.1.0"
[dependencies]
tauri = "2"
`
	const start = `use tauri::{window::Color as RGBA, Theme as Mode, webview::ScrollBarStyle as Scroll};
 use tauri::utils::config::BackgroundThrottlingPolicy as Policy;
 fn main(){
 tauri::Builder::default().setup(|app|{
 tauri::WebviewWindowBuilder::from_config(app,&app.config().app.windows[0])?
 .initialization_script_for_all_frames(r#"window.a = ['(a), //'];"#)
 .initialization_script("window.a.push(\"main\")")
 .theme(Some(Mode::Dark)).theme(None)
 .background_color(RGBA(012,0x44u8, 0b0111_1111, 0o377,))
 .scroll_bar_style(Scroll::FluentOverlay)
 .background_throttling(Policy::Throttle)
 .auto_resize().focus().devtools(false).general_autofill_enabled(false)
 .browser_extensions_enabled(false).disable_javascript().build()?;
 Ok(())}).run(tauri::generate_context!()).unwrap();
 }`
	report, main := pluginApp(t, conf, cargo, start)
	for _, want := range []string{
		`.InitializationScriptForAllFrames("window.a = ['(a), //'];")`,
		`.InitializationScript("window.a.push(\"main\")")`,
		`.Theme(gourirt.ThemeDark).Theme(gourirt.ThemeSystem)`,
		`.BackgroundColor(12, 68, 127, 255)`,
		`.ScrollBarStyle(gourirt.ScrollBarStyleFluentOverlay)`,
		`.BackgroundThrottling(gourirt.BackgroundThrottlingThrottle)`,
		`.AutoResize().Focus().Devtools(false).GeneralAutofillEnabled(false)`,
		`.BrowserExtensionsEnabled(false).DisableJavaScript().Build()`,
	} {
		_, tail, ok := strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %s in setup, warnings: %v", want, report.Warnings)
		}
		main = tail
	}
	for _, tc := range []struct{ name, from, to string }{
		{"variable", `"window.a.push(\"main\")"`, `script()`},
		{"computed theme", "Some(Mode::Dark)", "selected()"},
		{"other theme", "Mode::Dark", "app::Theme::Dark"},
		{"color overflow", "0o377", "256"},
		{"other color", "RGBA(", "mine::Color("},
		{"computed channel", "0x44u8", "read_channel()"},
		{"style", "Scroll::FluentOverlay", "custom::FluentOverlay"},
		{"policy", "Policy::Throttle", "foo::Throttle"},
		{"expression", "devtools(false)", "devtools(debug)"},
		{"argument", "focus()", "focus(enable)"},
		{"javascript", "disable_javascript()", "disable_javascript(debug)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := strings.Replace(start, tc.from, tc.to, 1)
			if source == start {
				t.Fatal("missing test substitution")
			}
			report, main := pluginApp(t, conf, cargo, source)
			if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
				t.Fatalf("partial or missing setup warning: %v", report.Warnings)
			}
		})
	}
}

func TestMigrateCustomProtocols(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.protocols"}`, "", `
 fn main() {
  tauri::Builder::default()
   .register_uri_scheme_protocol("notes", load)
   .register_asynchronous_uri_scheme_protocol("sound", play)
   .manage(7u32)
   .run(tauri::generate_context!()).unwrap();
 }`)
	if !strings.Contains(main, "gourirt.WithState(uint32(7))") || !strings.Contains(strings.Join(report.Warnings, "\n"), "WithAsynchronousURISchemeProtocol") {
		t.Fatalf("missing protocol guidance or unrelated state registration: %v", report.Warnings)
	}
	report, main = pluginApp(t, `{"identifier":"org.example.responses"}`, "", `
 fn main() {
  tauri::Builder::default()
   .setup(|app| {
     tauri::WebviewWindowBuilder::new(app,"editor",tauri::WebviewUrl::default())
       .on_web_resource_request(change_resource).build()?;
     Ok(())
   })
   .run(tauri::generate_context!()).unwrap();
 }`)
	if strings.Contains(main, "gourirt.WithSlimSetup(") || !strings.Contains(strings.Join(report.Warnings, "\n"), "OnWebResourceRequest") {
		t.Errorf("partial setup or missing guidance: %v", report.Warnings)
	}
}
