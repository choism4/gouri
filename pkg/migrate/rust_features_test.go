package migrate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The features in Cargo's compiler-artifact message for the application,
// using the same offline crates as TestCargoForwardedFeatures.
func TestCargoApplicationFeatures(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Cargo.toml"), featureManifest)
	m := loadCargoMember(dir, dir).manifest
	for _, tc := range []struct{ requested, want string }{
		{"", "default"}, {"links", "default links"}, {"weak", "default weak"},
		{"rich", "default links rich scope weak"},
		{"desktop", "default desktop links rich scope sql tauri-plugin-store weak"},
		{"mysql", "default mysql"}, {"cycle", "cycle default loopback"},
	} {
		flags := selectCargoFeatures(m, []string{tc.requested}).rustFlags(m)
		var names []string
		for name := range flags {
			names = append(names, name)
		}
		slices.Sort(names)
		if got := strings.Join(names, " "); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.requested, got, tc.want)
		}
	}
}

func TestMigrateProfileRegistrations(t *testing.T) {
	const manifest = `[package]
name="viewer"
version="1.2.3"
[dependencies]
tauri-plugin-os="2"
`
	const src = `
    #[tauri::command] fn preview() {}
    #[tauri::command] fn publish() {}
    fn main(){
        let app=tauri::Builder::default();
        #[cfg(debug_assertions)]
        let app=app.plugin(tauri_plugin_os::init());
        app.invoke_handler(tauri::generate_handler![
           #[cfg(debug_assertions)] preview,
           #[cfg(not(debug_assertions))] publish
        ]).run(tauri::generate_context!()).unwrap();
    }
 `
	for _, tc := range []struct{ name, member, root, guard string }{
		{"defaults", "", "", developmentGuard},
		{"release assertions", "[profile.release]\ndebug-assertions=true\n", "", "true"},
		{"dev override", "[profile.dev]\ndebug-assertions=false\n", "", "false"},
		{"workspace profiles", "[profile.release]\ndebug-assertions=false\n", `[workspace]
members=["src-tauri"]
[profile.dev]
debug-assertions=false
[profile.release]
debug-assertions=false
[profile.release.package.viewer]
debug-assertions=true
`, "!" + developmentGuard},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "src-tauri")
			for name, text := range map[string]string{"Cargo.toml": manifest + tc.member, "tauri.conf.json": `{"identifier":"org.example.viewer"}`, "src/main.rs": src} {
				writeFile(t, filepath.Join(dir, name), text)
			}
			if tc.root != "" {
				writeFile(t, filepath.Join(root, "Cargo.toml"), tc.root)
			}
			repo, err := filepath.Abs("../..")
			if err != nil {
				t.Fatal(err)
			}
			out, err := Run(Options{SourcePath: root, GouriRepoReplace: repo})
			if err != nil {
				t.Fatal(err)
			}
			code := func(name string) string {
				data, err := os.ReadFile(filepath.Join(out.OutputDir, name))
				if err != nil {
					t.Fatal(err)
				}
				return strings.Join(strings.Fields(string(data)), " ")
			}
			main, backend := code("main.go"), code("backend_migrated.go")
			const guest = "tauriplugin.GuestOnly(tauriplugin.OS())"
			const service = "tauriplugin.OS()"
			const preview = `target.Bind("preview",`
			const publish = `target.Bind("publish",`
			switch tc.guard {
			case "true", "false":
				active := tc.guard == "true"
				if strings.Contains(main, guest) == active || strings.Count(main, service) != 1 || strings.Contains(backend, preview) != active || strings.Contains(backend, publish) == active || strings.Contains(backend, developmentGuard) {
					t.Fatalf("wrong profile in %s: %s", main, backend)
				}
			default:
				if !strings.Contains(main, guest) || strings.Count(main, service) != 2 || !strings.Contains(backend, "if "+tc.guard+" { "+preview) || !strings.Contains(backend, publish) || !strings.Contains(backend, `gourirt "github.com/choism4/gouri/pkg/runtime"`) {
					t.Fatalf("wrong guards in %s: %s", main, backend)
				}
			}
		})
	}
}

func TestMigrateFeatureTargets(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src-tauri")
	for name, body := range map[string]string{
		"Cargo.toml": `[package]
name="notes"
version="1.2.3"

[features]
default=["basic"]
basic=[]
tools=["extra"]
extra=[]
unused=[]
`,
		"tauri.conf.json":         `{"identifier":"org.example.notes"}`,
		"tauri.windows.conf.json": `{"build":{"features":["tools"]}}`,
		"src/lib.rs": `
    #[derive(serde::Serialize,serde::Deserialize)]
    struct Page {
        id: String,
        #[cfg(all(feature="basic",any(feature="tools",feature="extra")))]
        title: String,
        #[cfg(target_arch="aarch64")]
        arm: bool,
    }
    #[cfg(feature="extra")]
    #[tauri::command]
    fn store(value:Page) {}
    #[cfg(not(feature="extra"))]
    #[tauri::command]
    fn load() {}
    #[tauri::command]
    fn unlisted() {}
    #[cfg(feature="tools")]
    fn run(){ app.invoke_handler(tauri::generate_handler![store,#[cfg(feature="unused")] unlisted]); }
    #[cfg(not(feature="tools"))]
    fn run(){ app.invoke_handler(tauri::generate_handler![load]); }
  `,
	} {
		writeFile(t, filepath.Join(dir, name), body)
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	out, err := Run(Options{SourcePath: root, GouriRepoReplace: repo})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Commands) != 2 || strings.Contains(strings.Join(out.Warnings, "\n"), "invoke_handler:") {
		t.Fatalf("%+v %v", out.Commands, out.Warnings)
	}
	data, err := os.ReadFile(filepath.Join(out.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	code := strings.Join(strings.Fields(string(data)), " ")
	for _, snippet := range []string{
		`if runtime.GOOS == "windows" { target.Bind("store",`,
		`if !(runtime.GOOS == "windows") { target.Bind("load",`,
		`if runtime.GOOS == "windows" { fields = append(fields, tauricmd.Field{Name: "title"`,
		`runtime.GOARCH == "arm64"`,
	} {
		if !strings.Contains(code, snippet) {
			t.Errorf("missing %s", snippet)
		}
	}
	if strings.Contains(code, `target.Bind("unlisted"`) {
		t.Error("registered a command compiled out of the Rust app")
	}
}

func TestMigratePreserveOrder(t *testing.T) {
	const manifest = `[package]
name="notes"
version="1.0.0"
edition="2021"
[dependencies]
tauri="2"
wire={package="serde_json",version="1"}
[build-dependencies]
serde_json={version="1",features=["preserve_order"]}
[features]
ordered=["wire/preserve_order"]`
	for _, tc := range []struct {
		config, want string
	}{
		{"", ``},
		{"tauri.conf.json", `.WithPreserveOrder(true)`},
		{"tauri.windows.conf.json", `.WithPreserveOrder(runtime.GOOS == "windows")`},
	} {
		files := map[string]string{
			"src-tauri/tauri.conf.json": conf2(""),
			"src-tauri/Cargo.toml":      manifest,
			"src-tauri/src/main.rs": `#[tauri::command]
fn echo(value: serde_json::Value) -> serde_json::Value { value }
fn main() {}`,
		}
		if tc.config != "" {
			files["src-tauri/"+tc.config] = `{"identifier":"com.example.x","build":{"features":["ordered"]}}`
		}
		_, _, _, out := migrated(t, files)
		data, err := os.ReadFile(filepath.Join(out, "backend_migrated.go"))
		if err != nil {
			t.Fatal(err)
		}
		_, line, ok := strings.Cut(string(data), "request := tauricmd.NewRequest(ctx, \"echo\", payload)")
		got, _, _ := strings.Cut(line, "\n")
		if strings.Contains(string(data), "Value json.RawMessage") != (tc.want != "") {
			t.Errorf("config %q: wrong type for serde_json::Value", tc.config)
		}
		if !ok || got != tc.want || (strings.Contains(string(data), `"runtime"`) != strings.Contains(tc.want, "runtime.")) {
			t.Errorf("config %q: found args binding %t, suffix %q, want %q", tc.config, ok, got, tc.want)
		}
	}
}

func TestMigrateJSONNumbers(t *testing.T) {
	const manifest = `[package]
name="notes"
version="1.0.0"
edition="2021"
[dependencies]
tauri="2"
wire={package="serde_json",version="1"}
[build-dependencies]
serde_json={version="1",features=["float_roundtrip"]}
[features]
accurate=["wire/float_roundtrip"]`
	for _, tc := range []struct{ version, config, want string }{
		{"1.0.146", "", ".WithRyu()"},
		{"1.0.147", "", ""},
		{"1.0.133", "tauri.conf.json", ".WithFloatRoundtrip(true).WithRyu()"},
		{"1.0.157", "tauri.windows.conf.json", `.WithFloatRoundtrip(runtime.GOOS == "windows")`},
	} {
		files := map[string]string{
			"src-tauri/tauri.conf.json": conf2(""),
			"src-tauri/Cargo.toml":      manifest,
			"src-tauri/Cargo.lock": `version=4
[[package]]
name="notes"
version="1.0.0"
dependencies=["tauri","serde_json"]
[[package]]
name="tauri"
version="2.11.6"
dependencies=["serde_json"]
[[package]]
name="serde_json"
version="` + tc.version + `"`,
			"src-tauri/src/main.rs": `#[tauri::command]
fn echo(value: f64) -> f64 { value }
fn main() {}`,
		}
		if tc.config != "" {
			files["src-tauri/"+tc.config] = `{"identifier":"com.example.x","build":{"features":["accurate"]}}`
		}
		_, _, _, out := migrated(t, files)
		data, err := os.ReadFile(filepath.Join(out, "backend_migrated.go"))
		if err != nil {
			t.Fatal(err)
		}
		_, line, ok := strings.Cut(string(data), `request := tauricmd.NewRequest(ctx, "echo", payload)`)
		got, _, _ := strings.Cut(line, "\n")
		if !ok || got != tc.want || (strings.Contains(string(data), `"runtime"`) != strings.Contains(tc.want, "runtime.")) {
			t.Errorf("serde_json %s config %q: request found %t, suffix %q, want %q", tc.version, tc.config, ok, got, tc.want)
		}
	}
}
