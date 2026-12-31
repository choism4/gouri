package migrate

import (
	"strings"
	"testing"
)

func TestSetupFunction(t *testing.T) {
	const cfg = `{"identifier":"org.example.host","app":{"windows":[{"label":"auto"},{"label":"before","create":false},{"label":"after","create":false}]}}`
	const cargo = `[package]
name="app"
version="1.0.0"
[dependencies]
tauri="2"
tauri-plugin-fs="2"`
	const create = `View::from_config(host,&host.config().app.windows[1])?.build()?;`
	const setup = `mod startup {
 use tauri::App as Application;
 #[cfg(desktop)]
 pub fn open(host:&mut Application)-> Result<(), Box<dyn std::error::Error>>{
    use tauri::WebviewWindowBuilder as View;
    ` + create + `
    host.handle().plugin(tauri_plugin_fs::init())?;
    View::from_config(host,&host.config().app.windows[2])?.build()?;
    Ok(())
 }
}`
	const entry = `fn main(){
 let mut builder=tauri::Builder::default();
 use startup::open as configure;
 builder=builder.setup(CALLBACK);
 builder.run(tauri::generate_context!()).unwrap();
}`
	for _, ref := range []string{"configure", "startup::open", "move |a| crate::startup::open(a)", "|app|{configure(app)?; Ok(())}"} {
		t.Run(ref, func(t *testing.T) {
			report, main := pluginApp(t, cfg, cargo, setup+strings.Replace(entry, "CALLBACK", ref, 1))
			for _, want := range []string{"WithSlimSetup(", "cfg.App.Windows[1]", "gourirt.RegisterPlugin(", "cfg.App.Windows[2]"} {
				var ok bool
				_, main, ok = strings.Cut(main, want)
				if !ok {
					t.Fatalf("missing %s, warnings %v", want, report.Warnings)
				}
			}
		})
	}
	for _, tc := range []struct{ name, source, ref string }{
		{"conditional", strings.Replace(setup, "cfg(desktop)", "cfg(windows)", 1), "configure"},
		{"unrelated", setup, "other::open"},
		{"duplicate", setup + setup, "configure"},
		{"wrong owner", strings.Replace(setup, "tauri::App", "other::App", 1), "startup::open"},
		{"unresolved operation", strings.Replace(setup, create, create+" custom()?;", 1), "configure"},
		{"other argument", setup, "|app|configure(other)"},
		{"extra action", setup, "|app|{configure(app)?;custom()?;Ok(())}"},
		{"not called", setup, "|app|Ok(())"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, main := pluginApp(t, cfg, cargo, tc.source+strings.Replace(entry, "CALLBACK", tc.ref, 1))
			if strings.Contains(main, "WithSlimSetup(") || strings.Contains(main, "cfg.App.Windows[1]") {
				t.Fatal(report.Warnings)
			}
			if !strings.HasPrefix(tc.ref, "|") && !strings.Contains(strings.Join(report.Warnings, "\n"), "WithSetup") {
				t.Fatal("missing warning", report.Warnings)
			}
		})
	}
}
