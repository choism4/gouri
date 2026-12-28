package migrate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMigrateExternalModuleTargets(t *testing.T) {
	const manifest = `[package]
name="viewer"
version="1.2.3"
[dependencies]
tauri-plugin-log="2"
tauri-plugin-os="2"
[features]
lab=[]
`
	for _, lab := range []bool{true, false} {
		dir := t.TempDir()
		cfg := `{"identifier":"org.example.viewer"}`
		if lab {
			cfg = `{"identifier":"org.example.viewer","build":{"features":["lab"]}}`
		}
		for name, body := range map[string]string{
			"tauri.conf.json": cfg,
			"Cargo.toml":      manifest,
			"src/main.rs": `
            #[cfg(feature="lab")] mod lab;
            #[cfg(not(feature="lab"))] mod viewer;
            #[tauri::command] fn private_method(){}
            fn main(){
               #[cfg(feature="lab")] lab::run();
               #[cfg(not(feature="lab"))] viewer::run();
            }`,
			"src/lab.rs": `mod network;
            pub fn run(){ app.plugin(tauri_plugin_log::Builder::new().build()).invoke_handler(tauri::generate_handler![network::download]); }`,
			"src/lab/network.rs": `#[tauri::command] pub fn download(){}`,
			"src/viewer/mod.rs": `
            #[cfg(windows)] mod extra;
            #[tauri::command] fn read(){}
            pub fn run(){ app.plugin(tauri_plugin_os::init()).invoke_handler(tauri::generate_handler![read,#[cfg(windows)] extra::flyout]); }`,
			"src/viewer/extra.rs": `#[tauri::command] pub fn flyout(){}`,
		} {
			writeFile(t, filepath.Join(dir, "src-tauri", name), body)
		}
		repo, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		report, err := Run(Options{SourcePath: dir, GouriRepoReplace: repo})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, c := range report.Commands {
			names = append(names, c.Name)
		}
		slices.Sort(names)
		want := []string{"flyout", "read"}
		if lab {
			want = []string{"download"}
		}
		if !slices.Equal(names, want) || strings.Contains(strings.Join(report.Warnings, "\n"), "invoke_handler:") {
			t.Fatalf("lab=%v commands=%v warnings=%v", lab, names, report.Warnings)
		}
		code, err := os.ReadFile(filepath.Join(report.OutputDir, "main.go"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(code), "GuestOnly(tauriplugin.OS()") != lab || strings.Contains(string(code), "GuestOnly(tauriplugin.Log()") == lab {
			t.Fatalf("lab=%v: incorrect guest registrations:\n%s", lab, code)
		}
	}
}
