package migrate

import (
	"slices"
	"strings"
	"testing"
)

func localhostProject(t *testing.T, source string) (Report, string) {
	t.Helper()
	return pluginApp(t, `{"identifier":"org.example.offline"}`, `[package]
name="offline"
version="0.1.0"
edition="2021"
[dependencies]
tauri="2"
server={package="tauri-plugin-localhost",version="2"}
`, source)
}

func TestMigrateLocalhostBuilder(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{`fn run(){tauri::Builder::default().plugin(server::Builder::new(07_898u16).build());}`, `tauriplugin.Localhost(7898)`},
		{`use server::Builder as Local;
 const PORT:u16=81_23;
 const ADDRESS:&str="127.0.0.1";
 fn main(){
   let plugin=Local::new(PORT).host(ADDRESS.to_owned()).build();
   tauri::Builder::default().plugin(plugin).run(tauri::generate_context!());
 }`, `tauriplugin.Localhost(8123, tauriplugin.LocalhostHost("127.0.0.1"))`},
		{`fn run(){let port: u16=0x1F90;tauri::Builder::default().plugin(server::Builder::new(port).host("localhost").build());}`, `tauriplugin.Localhost(8080, tauriplugin.LocalhostHost("localhost"))`},
		{`fn main(){let host = r#"127.0.0.1"#;tauri::Builder::default().plugin(server::Builder::new(0b1010).host(host).build());}`, `tauriplugin.Localhost(10, tauriplugin.LocalhostHost("127.0.0.1"))`},
		{`fn main(){tauri::Builder::default().setup(|app| { #[cfg(desktop)]{app.handle().plugin(server::Builder::new(0).build())?;} Ok(()) });}`, `tauriplugin.Localhost(0)`},
	} {
		report, main := localhostProject(t, tc.source)
		if strings.Count(main, tc.want) != 1 || !slices.Contains(report.TauriPlugins, "localhost") || strings.Contains(strings.Join(report.Warnings, "\n"), "tauriplugin.Localhost(port)") {
			t.Errorf("expected %s from %s, got %v %v", tc.want, tc.source, report.TauriPlugins, report.Warnings)
		}
	}
}

func TestMigrateLocalhostRequiresKnownRegistration(t *testing.T) {
	for _, source := range []string{
		"",
		`fn main(){let later = move || app.plugin(server::Builder::new(8888).build());}`,
		`fn main(){let local=server::Builder::new(8888).build(); enabled.then(|| app.plugin(local));}`,
		`fn main(){app.plugin(server::Builder::new(8888).host("").build());}`,
		`fn main(){let mut host="localhost";app.plugin(server::Builder::new(8888).host(host).build());}`,
		`fn main(){let host=env!("HOST");app.plugin(server::Builder::new(8888).host(host).build());}`,
		`fn main(){let unused=server::Builder::new(8888).build();}`,
		`fn main(){app.plugin(server::Builder::new(pick_port()).build());}`,
		`fn main(){let mut port=8888;app.plugin(server::Builder::new(port).build());}`,
		`fn main(){app.plugin(server::Builder::new(65536).build());}`,
		`fn main(){app.plugin(server::Builder::new(8000).host(address()).build());}`,
		`fn main(){app.plugin(server::Builder::new(8000).on_request(|_,response| set_headers(response)).build());}`,
		`fn main(){if enabled{app.plugin(server::Builder::new(8000).build());}}`,
		`fn main(){app.plugin(server::Builder::new(8000).build());app.plugin(server::Builder::new(8001).build());}`,
		`fn main(){app.plugin(server::Builder::new(8888).build().transform());}`,
		`fn main(){app.plugin(other::Builder::new(8888).build());}`,
	} {
		report, main := localhostProject(t, source)
		if strings.Contains(main, "tauriplugin.Localhost(") || slices.Contains(report.TauriPlugins, "localhost") || !strings.Contains(strings.Join(report.Warnings, "\n"), "tauriplugin.Localhost(port)") {
			t.Errorf("unexpected automatic listener or missing warning for %s, got %v %v", source, report.TauriPlugins, report.Warnings)
		}
	}
}

func TestMigrateLocalhostTarget(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.offline"}`, `[dependencies]
tauri="2"
[target.'cfg(windows)'.dependencies]
tauri-plugin-localhost="2"`, `fn main() {
    tauri::Builder::default().plugin(tauri_plugin_localhost::Builder::new(9527).build());
 }`)
	if !strings.Contains(main, `runtime.GOOS == "windows"`) || strings.Count(main, `tauriplugin.Localhost(9527)`) != 1 || strings.Contains(main, `tauriplugin.GuestOnly(tauriplugin.Localhost(`) {
		t.Fatalf("expected only a Windows listener in %s", main)
	}
	vetGenerated(t, report.OutputDir)
}
