package migrate

import (
	"strings"
	"testing"
)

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
