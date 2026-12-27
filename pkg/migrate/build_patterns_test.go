package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

func TestSelectCapabilitiesFromBuildScript(t *testing.T) {
	const source = `const RULES:&str=concat!(r#"./profiles"#, "/**/p[12].json");
fn main(){
  // .capabilities_path_pattern("capabilities/*")
  println!(".capabilities_path_pattern(..)");
  tauri_build::try_build(tauri_build::Attributes::new()
    .capabilities_path_pattern(RULES,)
  ).unwrap();
}`
	files := map[string]string{
		"src-tauri/tauri.conf.json":          conf2(""),
		"src-tauri/build.rs":                 source,
		"src-tauri/capabilities/old.json":    capNamed("old"),
		"src-tauri/profiles/p1.json":         `{"identifier":"a","windows":["main"],"permissions":["core:app:allow-name"]}`,
		"src-tauri/profiles/sub/p2.json":     `{"identifier":"b","windows":["main"],"permissions":["core:app:allow-version"]}`,
		"src-tauri/profiles/sub/p3.json":     capNamed("unselected"),
		"src-tauri/profiles/schemas/p2.json": capNamed("schema"),
	}
	policy, _, warnings, out := migrated(t, files)
	if !allows(policy, "plugin:app|name") || !allows(policy, "plugin:app|version") || allows(policy, "plugin:fs|remove") {
		t.Fatal(warnings)
	}
	for _, name := range []string{"p1.json", "sub/p2.json"} {
		data, err := os.ReadFile(filepath.Join(out, "capabilities", name))
		if err != nil || string(data) != files["src-tauri/profiles/"+name] {
			t.Fatalf("%s: %s %v", name, data, err)
		}
	}
	root := filepath.Dir(out)
	in := filepath.Join(root, "src-tauri")
	mappings, _, err := ScanCapabilities(in)
	if err != nil || len(mappings) != 2 {
		t.Fatal(mappings, err)
	}
	// An unmatched custom pattern must not load the default directory or
	// leave grants from the previous migration in the embedded files.
	writeFile(t, filepath.Join(in, "build.rs"), strings.Replace(source, "p[12]", "missing", 1))
	if _, _, err := SyncCapabilities(in, out); err != nil {
		t.Fatal(err)
	}
	if p, err := ipc.ParseTauriCapabilitiesFS(os.DirFS(out), "capabilities"); err != nil || p != nil {
		t.Fatalf("stale capability: %v, %v", p, err)
	}
}

func TestBuildPatternsStayWithinSelectedProject(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo[2]", "src-tauri")
	writeFile(t, filepath.Join(dir, "tauri.conf.json"), conf2(""))
	writeFile(t, filepath.Join(dir, "..", "acl", "main.json"), capNamed("main"))
	file := filepath.Join(dir, "build.rs")
	writeFile(t, file, `fn main(){let pattern="../acl/*.json";tauri_build::Attributes::new().capabilities_path_pattern(pattern);}`)
	found, _, err := sourceCapabilityFiles(dir, false)
	if err != nil || len(found) != 1 || found[0].name != "main.json" || found[0].source != "../acl/main.json" {
		t.Fatal(found, err)
	}
	for _, arg := range []string{`"../../other/*.json"`, `get_pattern()`, `"profiles/["`} {
		writeFile(t, file, `fn main(){tauri_build::Attributes::new().capabilities_path_pattern(`+arg+`);}`)
		if _, _, err := sourceCapabilityFiles(dir, false); err == nil {
			t.Errorf("expected pattern diagnostic for %s", arg)
		}
	}
}

func TestCustomApplicationPermissionsExcludePluginBuilder(t *testing.T) {
	policy, cfg, _, _ := migrated(t, map[string]string{
		"src-tauri/tauri.conf.json": conf2(""),
		"src-tauri/build.rs": `use tauri_build::{AppManifest as Manifest, InlinedPlugin as Extension};
fn main(){
  let app = Manifest::new();
  let plugin = Extension::new().commands(&["start"]).permissions_path_pattern("plugin/*.toml");
  let app = app.commands(&["ping"]).permissions_path_pattern(concat!("web/", "*.toml"));
  tauri_build::try_build(tauri_build::Attributes::new().app_manifest(app).plugin("test", plugin)).unwrap();
}`,
		"src-tauri/capabilities/main.json": `{"identifier":"main","windows":["main"],"permissions":["allow-ping","selected"]}`,
		"src-tauri/permissions/unused.toml": `[[permission]]
identifier = "selected"
commands.allow = ["unused"]`,
		"src-tauri/plugin/base.toml": `[[permission]]
identifier = "selected"
commands.allow = ["plugin_only"]`,
		"src-tauri/web/base.toml": `[[permission]]
identifier = "selected"
commands.allow = ["open"]`,
	})
	if got := cfg.App.Security.DeclaredCommands; len(got) != 1 || got[0] != "ping" {
		t.Fatalf("app commands: %v", got)
	}
	for command, want := range map[string]bool{"ping": true, "open": true, "plugin_only": false, "unused": false, "start": false} {
		if got := allows(policy, command); got != want {
			t.Errorf("allowed %q = %t, want %t", command, got, want)
		}
	}
}
