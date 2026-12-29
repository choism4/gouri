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

func TestPathModulesAndExternalTestCode(t *testing.T) {
	const root = `
     #[cfg(windows)] #[path="backends/win.rs"] mod mode;
     #[cfg(unix)] #[path=r#"backends/other/mod.rs"#] mod mode;
     #[cfg(test)] mod fixtures;
     #[tauri::command] fn internal(){}
     fn run(){ app.invoke_handler(tauri::generate_handler![mode::lookup]); }
 `
	dir := t.TempDir()
	for file, source := range map[string]string{
		"main.rs":               root,
		"backends/win.rs":       `#[tauri::command] pub fn lookup(id:u32){}`,
		"backends/other/mod.rs": `#[tauri::command] pub fn lookup(key:String){}`,
		"fixtures.rs":           `mod extra; fn run(){app.invoke_handler(tauri::generate_handler![extra::hidden]);}`,
		"fixtures/extra.rs":     `#[tauri::command] pub fn hidden(id:u8){} fn test(){app.invoke_handler(make_handler!());}`,
	} {
		writeFile(t, filepath.Join(dir, "src", file), source)
	}
	scan, err := scanRustProject(dir, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Commands) != 2 || strings.Contains(strings.Join(scan.Warnings, " "), "invoke_handler:") || strings.Contains(strings.Join(scan.Warnings, " "), "hidden") {
		t.Fatalf("%+v %v", scan.Commands, scan.Warnings)
	}
	for _, c := range scan.Commands {
		if c.Name != "lookup" || len(c.Params) != 1 {
			t.Fatalf("%+v", c)
		}
		want := map[string]string{"id": `runtime.GOOS == "windows"`, "key": `runtime.GOOS != "windows"`}[c.Params[0].JSONName]
		if want == "" || !strings.Contains(c.platform, want) {
			t.Errorf("guard for %s: %s", c.SourceFile, c.platform)
		}
	}
}

func TestExternalDeclarationOrder(t *testing.T) {
	const parent = `
     #[cfg(windows)] mod reader;
     #[cfg(target_os="macos")] mod reader;
     mod features{#[cfg(target_arch="aarch64")] pub mod navigation;}
 `
	files := []rustSourceFile{
		{"src/features/navigation.rs", `#[tauri::command] fn open(){}`},
		{"src/reader.rs", `#[tauri::command] fn read(){}`},
		{"src/lib.rs", parent},
	}
	out := scanModuleFiles(files, rustFeatures{}, false, true)
	for _, tc := range []struct {
		platform, arch     string
		navigation, reader bool
	}{
		{"windows", "amd64", false, true}, {"macos", "arm64", true, true}, {"linux", "arm64", true, false}, {"linux", "amd64", false, false},
	} {
		target := cargoTarget{platform: tc.platform, arch: tc.arch}
		for i, want := range []bool{tc.navigation, tc.reader} {
			if len(out[i].commands) != 1 || out[i].commands[0].target.active(target, false) != want {
				t.Errorf("wrong %s registration on %+v", files[i].relPath, target)
			}
		}
	}
}

func TestConditionalPathAndDefaultModule(t *testing.T) {
	for _, tc := range []struct{ name, decl, path string }{
		{"default", `#[cfg_attr(windows, path = "win.rs")]`, "mode.rs"},
		{"alternatives", `#[cfg_attr(windows, path = "win.rs", allow(unused))]
		          #[cfg_attr(unix, path = r#"other/mod.rs"#)]`, "other/mod.rs"},
		{"nested", `#[cfg_attr(windows, cfg_attr(not(test), path = "win.rs"))]`, "mode.rs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for file, source := range map[string]string{
				"main.rs": tc.decl + ` mod mode;
					#[tauri::command] fn internal() {}
					fn main(){ app.invoke_handler(tauri::generate_handler![mode::lookup]); }`,
				"win.rs": `#[tauri::command] pub fn lookup(id:u32){}`,
				tc.path:  `#[tauri::command] pub fn lookup(key:String){}`,
			} {
				writeFile(t, filepath.Join(dir, "src", file), source)
			}
			scan, err := scanRustProject(dir, false, true)
			if err != nil {
				t.Fatal(err)
			}
			if len(scan.Commands) != 2 || strings.Contains(strings.Join(scan.Warnings, " "), "invoke_handler:") {
				t.Fatalf("%+v %v", scan.Commands, scan.Warnings)
			}
			for _, c := range scan.Commands {
				if c.Name != "lookup" || len(c.Params) != 1 || c.platform == "" {
					t.Fatalf("%+v", c)
				}
				if c.Params[0].JSONName == "id" && !strings.Contains(c.platform, `runtime.GOOS == "windows"`) {
					t.Fatalf("wrong target for %s: %s", c.SourceFile, c.platform)
				}
			}
		})
	}
}
