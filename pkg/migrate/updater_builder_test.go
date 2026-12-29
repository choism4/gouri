package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateUpdaterBuilder(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.updates","plugins":{"updater":{"pubkey":"a2V5","windows":{"installerArgs":["--config"]}}}}`, `[package]
name="updates"
version="0.1.0"
edition="2021"
[dependencies]
tauri="2"
up={package="tauri-plugin-updater",version="2",default-features=false}
`, `use up::Builder as Releases;
const CHANNEL:&str="nightly";
fn main() -> Result<(), Box<dyn std::error::Error>>{
 let plugin=Releases::new()
  .target("beta").target(CHANNEL)
  .pubkey("a2V5".to_string())
  .header("X-Flavor","first")?
  .header("x-Flavor", "second").expect("valid header")
  .header("X-Group", "examples").unwrap()
  .installer_args(["discarded"]).clear_installer_args()
  .installer_arg("--start")
  .installer_args(vec!["--extra",r#"with spaces"#])
  .build();
 tauri::Builder::default().plugin(plugin);
 Ok(())
}`)
	want := []string{`tauriplugin.Updater(tauriplugin.UpdateTarget("beta")`, `tauriplugin.UpdateTarget("nightly")`,
		`tauriplugin.UpdateKey("a2V5")`, `tauriplugin.UpdateHeader("X-Flavor", "first")`,
		`tauriplugin.UpdateHeader("x-Flavor", "second")`, `tauriplugin.UpdateHeader("X-Group", "examples")`,
		`tauriplugin.UpdateInstallerArgs("--start")`, `tauriplugin.UpdateInstallerArgs("--extra", "with spaces")`,
		`tauriplugin.UpdateWithoutZip())`}
	rest := main
	for _, s := range want {
		_, after, ok := strings.Cut(rest, s)
		if !ok {
			t.Fatalf("missing or misplaced %s in generated updater, warnings: %v", s, report.Warnings)
		}
		rest = after
	}
	if strings.Contains(main, "discarded") || strings.Contains(strings.Join(report.Warnings, "\n"), "carry its options") {
		t.Error("unexpected installer argument or unresolved builder", report.Warnings)
	}
	vetGenerated(t, report.OutputDir)
}

func TestMigrateUpdaterWithoutWindowsSettings(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.updates","plugins":{"updater":{"pubkey":"a2V5"}}}`, `[dependencies]
tauri="2"
tauri-plugin-updater="2"`, `fn run() {
 tauri::Builder::default().setup(|app| {
  #[cfg(desktop)] {
   app.handle().plugin(tauri_plugin_updater::Builder::new().target("beta").installer_arg("--option").build())?;
  }
  Ok(())
 });
 }`)
	if !strings.Contains(main, `tauriplugin.Updater(tauriplugin.UpdateTarget("beta"))`) || strings.Contains(main, "tauriplugin.UpdateInstallerArgs") {
		t.Error("installer options require plugins.updater.windows", report.Warnings)
	}
}

func TestMigrateUpdaterWindowsOverlay(t *testing.T) {
	_, _, _, out := migrated(t, map[string]string{
		"src-tauri/tauri.conf.json":         `{"identifier":"org.example.updates","plugins":{"updater":{"pubkey":"a2V5"}}}`,
		"src-tauri/tauri.windows.conf.json": `{"plugins":{"updater":{"windows":{"installerArgs":["--configured"]}}}}`,
		"src-tauri/Cargo.toml": `[dependencies]
tauri="2"
tauri-plugin-updater="2"`,
		"src-tauri/src/lib.rs": `fn main(){tauri::Builder::default().plugin(tauri_plugin_updater::Builder::new().installer_arg("--extra").build());}`,
	})
	data, err := os.ReadFile(filepath.Join(out, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	main := string(data)
	if !strings.Contains(main, `runtime.GOOS == "windows"`) || strings.Count(main, `tauriplugin.Updater(tauriplugin.UpdateInstallerArgs("--extra"))`) != 1 || strings.Count(main, `tauriplugin.Updater()`) != 1 {
		t.Error("updater should only extend the Windows configuration")
	}
}

func TestMigrateUnresolvedUpdaterBuilder(t *testing.T) {
	for _, source := range []string{
		`fn main(){b.plugin(UP.target(current()).build());}`,
		`fn main(){if enabled {b.plugin(UP.build());}}`,
		`fn main(){let p=UP.build();use_it(p);}`,
		`fn run(){b.plugin(UP.header("X-Flavor",get()).unwrap().build());}`,
		`fn run(){b.plugin(UP.header("X-Flavor","local").or_else(another).build());}`,
		`fn run(){b.plugin(UP.default_version_comparator(|a,b| a!=b.version).build());}`,
		`fn run(){b.plugin(UP.installer_args(["--one",extra()]).build());}`,
	} {
		rust := strings.ReplaceAll(source, "UP", `tauri_plugin_updater::Builder::new().target("ignored")`)
		report, main := pluginApp(t, `{"identifier":"org.example.updates","plugins":{"updater":{"pubkey":"a2V5"}}}`, `[dependencies]
tauri-plugin-updater="2"`, rust)
		if strings.Contains(main, `tauriplugin.UpdateTarget(`) || !strings.Contains(strings.Join(report.Warnings, "\n"), "carry its options") {
			t.Errorf("partial or silent translation for %s: %v", source, report.Warnings)
		}
	}
}
