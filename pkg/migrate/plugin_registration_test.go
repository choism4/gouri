package migrate

import (
	"strings"
	"testing"
)

func TestBiometricGuestRegistration(t *testing.T) {
	const src = `fn main() {tauri::Builder::default().plugin(tauri_plugin_biometric::init()).run(tauri::generate_context!());}`
	for _, tc := range []struct {
		requirement string
		guest       bool
	}{
		{"=2.4.2", true}, {"~2.3", true}, {"=2.5.0", false}, {"2", false},
	} {
		_, main := pluginApp(t, `{"identifier":"org.example.viewer"}`, "[dependencies]\ntauri-plugin-biometric="+`"`+tc.requirement+`"`, src)
		if strings.Count(main, "tauriplugin.Biometric()") != 1 || strings.Contains(main, "tauriplugin.GuestOnly(tauriplugin.Biometric())") != tc.guest {
			t.Errorf("%s: %s", tc.requirement, main)
		}
	}
	if (crate{requirement: "2"}).desktopBiometric("2.4.2") || !(crate{requirement: "~2.4"}).desktopBiometric("2.5.0") {
		t.Error("lock must win")
	}
}

// The same installed guest JS can either reach a registered plugin or
// receive "plugin … not found". Cargo features and #[cfg] on the call
// decide which case applies, before any plugin initialization takes place.
func TestCompiledPluginRegistration(t *testing.T) {
	const cargo = `[package]
name="viewer"
version="1.0.0"
[dependencies]
files_crate={package="tauri-plugin-fs",version="2.7.1"}
layout-store={package="tauri-plugin-window-state",version="2"}
tauri-plugin-notification="2"
tauri-plugin-log="2"
tauri-plugin-os="2"
[features]
default=["prefs"]
prefs=["layout"]
layout=[]
files=[]
`
	const src = `
 use tauri_plugin_notification::init as alerts;
 use layout_store::Builder as Layout;
 fn main() {
    let app=tauri::Builder::default();
    let _message = r#"app.plugin(tauri_plugin_notification::init())"#;
    #[cfg(feature="files")]
    let app=app.plugin(files_crate::init());
    #[cfg(feature="layout")]
    let app=app.plugin(Layout::default().with_filename("drafts.json").build());
    let app=app.setup(|app|{
        #[cfg(target_os="macos")]
        { app.handle().plugin(alerts())?; }
        #[cfg(target_arch="aarch64")]
        app.handle().plugin(tauri_plugin_log::Builder::new().build())?;
        Ok(())
    });
    app.plugin(tauri_plugin_os::init()).run(tauri::generate_context!());
 }
 `
	for _, enabled := range []bool{false, true} {
		conf := `{"identifier":"org.example.viewer"}`
		if enabled {
			conf = `{"identifier":"org.example.viewer","build":{"features":["files"]}}`
		}
		_, main := pluginApp(t, conf, cargo, src)
		if strings.Contains(main, "tauriplugin.GuestOnly(tauriplugin.FS())") == enabled ||
			strings.Contains(main, "tauriplugin.FSWithOptions(") != enabled {
			t.Errorf("wrong file registration (files=%v): %s", enabled, main)
		}
		for _, want := range []string{`tauriplugin.WindowState(tauriplugin.StateFilename("drafts.json"))`,
			`tauriplugin.GuestOnly(tauriplugin.Notification())`, `tauriplugin.GuestOnly(tauriplugin.Log())`,
			`if runtime.GOOS == "darwin" {`, `runtime.GOARCH == "arm64"`} {
			if !strings.Contains(main, want) {
				t.Errorf("missing %s in %s", want, main)
			}
		}
		if strings.Contains(main, "GuestOnly(tauriplugin.OS(") || strings.Count(main, "tauriplugin.Notification()") != 2 || strings.Count(main, "tauriplugin.Log()") != 2 {
			t.Fatalf("a guard leaked into another statement: %s", main)
		}
	}
}

func TestCompiledPluginWithoutRegistration(t *testing.T) {
	const cargo = `[package]
name="viewer"
version="1.0.0"
[dependencies]
tauri-plugin-os="2"
tauri-plugin-store="2"
`
	for _, tc := range []struct {
		name, source        string
		guestOS, guestStore bool
	}{
		{"unused", `fn main(){tauri::Builder::default().run(tauri::generate_context!()).unwrap();}`, true, true},
		{"mixed", `use tauri::Builder as App;
fn run() {
 let message = r#".plugin(tauri_plugin_store::Builder::default().build())"#;
 App::default().plugin(tauri_plugin_os::init()).run(tauri::generate_context!()).unwrap();
}`, false, true},
		{"build", `fn start(){tauri::Builder::default()
 .plugin(tauri_plugin_store::Builder::new().build())
 .build(tauri::generate_context!()).unwrap().run(|_,_|{});}`, true, false},
		{"boxed", `fn main(){tauri::Builder::default().plugin_boxed(Box::new(
 tauri_plugin_os::init(),
 ),).run(tauri::generate_context!()).unwrap();}`, false, true},
		{"named plugin", `fn main(){let plugin=tauri_plugin_os::init();
 tauri::Builder::default().plugin(plugin,).run(tauri::generate_context!()).unwrap();}`, false, true},
		{"named builder", `fn main(){let store=tauri_plugin_store::Builder::default();
 tauri::Builder::default().plugin(store.build()).run(tauri::generate_context!()).unwrap();}`, true, false},
		{"named result", `fn main(){let store=tauri_plugin_store::Builder::new().build();
 tauri::Builder::default().plugin(store).run(tauri::generate_context!()).unwrap();}`, true, false},
		{"shadow", `fn main(){let ext=tauri_plugin_os::init(); let ext=wrap(ext);
 tauri::Builder::default().plugin(ext).run(tauri::generate_context!()).unwrap();}`, false, false},
		{"sibling", `fn main(ext: Plugin){{let ext=tauri_plugin_os::init();}
 {tauri::Builder::default().plugin(ext).run(tauri::generate_context!()).unwrap();}}`, false, false},
		{"unresolved boxed", `fn main(){tauri::Builder::default().plugin_boxed(Box::new(factory())).run(tauri::generate_context!()).unwrap();}`, false, false},
		{"local imports", `fn main(){
 use tauri as host;
 use host::{Builder as Desktop};
 use tauri_plugin_os::{self as sys};
 use sys::init as os;
 Desktop::default().plugin(os()).run(tauri::generate_context!()).unwrap();
}`, false, true},
		{"block imports", `fn main(){
 use tauri_plugin_store::Builder as Service;
 { use tauri_plugin_os as Service; }
 tauri::Builder::default().plugin(Service::default().build()).run(tauri::generate_context!()).unwrap();
}`, true, false},
		{"local binding", `fn main(){
 use tauri_plugin_os as sys;
 let ext=sys::init();
 tauri::Builder::default().setup(move |app| {
   use tauri_plugin_store as sys;
   app.handle().plugin(ext)?;
   Ok(())
 }).run(tauri::generate_context!()).unwrap();
}`, false, true},
		{"indirect", `fn main(){tauri::Builder::default().plugin(make_plugin()).run(tauri::generate_context!()).unwrap();}`, false, false},
		{"indirect variable", `fn main(){let ext=make_plugin();tauri::Builder::default().plugin(ext).run(tauri::generate_context!()).unwrap();}`, false, false},
		{"partial sources", `fn start(){let app=tauri::Builder::default();app.plugin(tauri_plugin_os::init());}`, false, false},
		{"string", `fn run(){let _="tauri::Builder::default().run(tauri::generate_context!())";}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, main := pluginApp(t, `{"identifier":"org.example.viewer"}`, cargo, tc.source)
			for _, p := range []struct {
				name  string
				guest bool
			}{{"OS", tc.guestOS}, {"Store", tc.guestStore}} {
				call := "tauriplugin." + p.name + "()"
				if strings.Count(main, call) != 1 || strings.Contains(main, "tauriplugin.GuestOnly("+call+")") != p.guest {
					t.Errorf("expected %s guest=%v, got %s", p.name, p.guest, main)
				}
			}
		})
	}
}

func TestCompiledPluginMultipleRegistrationSites(t *testing.T) {
	const cargo = `[package]
name="viewer"
version="1.0.0"
[dependencies]
tauri-plugin-os="2"
`
	for _, src := range []string{
		`#[cfg(windows)] fn one(){app.plugin(tauri_plugin_os::init());}
      #[cfg(unix)] fn two(){app.plugin(tauri_plugin_os::init());}`,
		`#[cfg(windows)] fn one(){app.plugin(tauri_plugin_os::init());}
      fn two(){app.plugin(tauri_plugin_os::init());}`,
	} {
		_, main := pluginApp(t, `{"identifier":"org.example.viewer"}`, cargo, src)
		if strings.Contains(main, "GuestOnly") || strings.Count(main, "tauriplugin.OS()") != 1 {
			t.Fatal(main)
		}
	}
}

func TestCargoPluginSetupWithWindows(t *testing.T) {
	const cargo = `[package]
name="reader"
version="1.0.0"
[dependencies]
tauri="2"
files={package="tauri-plugin-fs",version="2.7.1"}
tauri-plugin-store="2"
`
	const cfg = `{"identifier":"org.example.host","app":{"windows":[{"label":"a"},{"label":"b","create":false},{"label":"c","create":false}]}}`
	const src = `use files::init as install;
fn main() {
 tauri::Builder::default()
  .setup(move |app|{
   app.handle().plugin(install())?;
   tauri::WebviewWindowBuilder::from_config(app,&app.config().app.windows[1])?.build()?;
   app.handle().plugin_boxed(Box::new(tauri_plugin_store::Builder::new().build())).expect("store");
   tauri::WebviewWindowBuilder::from_config(app,&app.config().app.windows[2])?.build()?;
   Ok(())
  })
  .run(tauri::generate_context!()).unwrap();
}`
	report, main := pluginApp(t, cfg, cargo, src)
	rest := main
	for _, text := range []string{`setupPlugins["fs"] = tauriplugin.FSWithOptions(`, `setupPlugins["store"] = tauriplugin.Store()`, `tauriplugin.GuestOnly(setupPlugins["fs"])`, `tauriplugin.GuestOnly(setupPlugins["store"])`, `WithSlimSetup(`, `setupPlugins["fs"]`, `gourirt.RegisterPlugin(app, plugin)`, `cfg.App.Windows[1]`, `setupPlugins["store"]`, `gourirt.RegisterPlugin(app, plugin)`, `cfg.App.Windows[2]`} {
		var ok bool
		_, rest, ok = strings.Cut(rest, text)
		if !ok {
			t.Fatalf("missing %s in setup, warnings %v", text, report.Warnings)
		}
	}
	if strings.Count(main, "tauriplugin.Store()") != 1 {
		t.Fatal("constructed duplicate store")
	}
	vetGenerated(t, report.OutputDir)
	for _, stmt := range []string{"other.plugin(install())?;", "app.plugin(install())?;app.plugin(install())?;", "if enabled {app.plugin(install())?;}"} {
		_, main = pluginApp(t, cfg, cargo, strings.Replace(src, "app.handle().plugin(install())?;", stmt, 1))
		if strings.Contains(main, "gourirt.WithSlimSetup(") || strings.Contains(main, "setupPlugins[") {
			t.Fatal("incomplete setup transferred", stmt)
		}
	}
}
