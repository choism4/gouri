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
