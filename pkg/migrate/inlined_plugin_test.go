package migrate

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

const inlineBuild = `use tauri_build::{Attributes as Options, InlinedPlugin as Extension, DefaultPermissionRule};
fn main() {
 const ROOT: &str = "./permsets/";
 let reader = Extension::new().commands(&["open_item","close_item"]).default_permission(DefaultPermissionRule::AllowAllCommands);
 let app = Options::new()
  .plugin("reader",reader)
  .plugin("files",Extension::new().commands(&["save_file","load"]).default_permission(DefaultPermissionRule::Allow(vec!["allow-load".into()])).permissions_path_pattern(concat!(ROOT,"*.toml")))
  .plugins([("sync",Extension::new().commands(&["refresh"])),("empty",Extension::default())]);
 tauri_build::try_build(app).unwrap();
}`

func TestInlinedPluginManifests(t *testing.T) {
	files := map[string]string{
		"src-tauri/tauri.conf.json": conf2(""),
		"src-tauri/build.rs":        inlineBuild,
		"src-tauri/permissions/reader/scope.toml": `[[permission]]
identifier="see"
commands.allow=["open_item"]
scope.allow=[{path="notes/*"}]
[[set]]
identifier="docs"
description="read only"
permissions=["see","deny-close-item"]`,
		"src-tauri/permsets/write.toml": `[[permission]]
identifier="write"
commands.allow=["save_file"]`,
		"src-tauri/capabilities/main.json": `{"identifier":"main","windows":["main"],"permissions":["reader:docs","files:default","sync:allow-refresh","empty:default"]}`,
	}
	pol, cfg, _, out := migrated(t, files)
	for name, want := range map[string]bool{"plugin:reader|open_item": true, "plugin:reader|openItem": false, "plugin:reader|close_item": false, "plugin:files|load": true, "plugin:files|save_file": false, "plugin:sync|refresh": true, "plugin:empty|ping": false, "ping": true} {
		if allows(pol, name) != want {
			t.Errorf("allowed %s, want %t", name, want)
		}
	}
	scope, err := pol.AuthorizeScoped("main", "gouri://localhost", "", "plugin:reader|open_item")
	if err != nil || scope == nil || len(scope.Allow) != 1 || !strings.Contains(string(scope.Allow[0]), "notes/*") {
		t.Fatalf("inlined scope %+v, %v", scope, err)
	}
	if len(cfg.App.Security.AppPermissions) != 0 || len(cfg.App.Security.DeclaredCommands) != 0 {
		t.Fatal("plugin permissions were imported as app permissions")
	}
	if err := ipc.CheckSecurityConfig(pol, cfg.App.Security); err != nil {
		t.Fatal(err)
	}
	old := cfg.App.Security.InlinedPlugins["reader"]
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, old, "", "  "); err != nil {
		t.Fatal(err)
	}
	cfg.App.Security.InlinedPlugins["reader"] = formatted.Bytes()
	if err := ipc.CheckSecurityConfig(pol, cfg.App.Security); err != nil {
		t.Fatal(err)
	}
	cfg.App.Security.InlinedPlugins["reader"] = old
	offset := bytes.Index(old, []byte("open_item"))
	if offset < 0 {
		t.Fatal("missing source command")
	}
	old[offset] = 'x'
	for _, p := range []*ipc.IPCPolicy{pol, pol.Clone()} {
		if err := ipc.CheckSecurityConfig(p, cfg.App.Security); err == nil {
			t.Fatal("ignored a change to the original plugin manifest")
		}
	}
	old[offset] = 'o'
	mappings, warnings, err := ScanCapabilities(filepath.Join(filepath.Dir(out), "src-tauri"))
	if err != nil || len(warnings) != 0 || len(mappings) != 4 {
		t.Fatalf("mappings: %v, warnings: %v, err: %v", mappings, warnings, err)
	}
	for _, mapping := range mappings {
		name, _, _ := strings.Cut(mapping.Permission, ":")
		if !mapping.Supported || mapping.GouriPlugin != "plugin:"+name || !strings.Contains(mapping.Note, "Go") {
			t.Errorf("inlined permission reported incorrectly: %+v", mapping)
		}
	}
	for _, tc := range []struct {
		id, cmd string
		grant   bool
	}{
		{"reader:default", "plugin:reader|close_item", true},
		{"reader:allow-open-item", "plugin:reader|open_item", true},
		{"files:write", "plugin:files|save_file", true},
		{"sync:default", "plugin:sync|refresh", false},
		{"empty:default", "plugin:empty|ping", false},
	} {
		cfg.App.Security.Capabilities = []json.RawMessage{json.RawMessage(`{"identifier":"selected","windows":["main"],"permissions":["` + tc.id + `"]}`)}
		current, err := ipc.LoadProjectCapabilities(os.DirFS(out), "capabilities", cfg)
		if err != nil || allows(current, tc.cmd) != tc.grant {
			t.Errorf("%s: %s, expect %t, err %v", tc.id, tc.cmd, tc.grant, err)
		}
	}
	for _, id := range []string{"see", "docs", "write", "reader:write", "reader:allow-unknown", "empty:allow-ping", "sync:allow-load"} {
		cfg.App.Security.Capabilities = []json.RawMessage{json.RawMessage(`{"identifier":"selected","permissions":["` + id + `"]}`)}
		if _, err := ipc.LoadProjectCapabilities(os.DirFS(out), "capabilities", cfg); err == nil {
			t.Errorf("accepted %s", id)
		}
	}
}

func TestInlinedBuildExpressions(t *testing.T) {
	for _, test := range []struct{ name, call string }{
		{"computed list", `.plugin("reader",InlinedPlugin::new().commands(&get_commands()))`},
		{"dynamic directory", `.plugin("reader",InlinedPlugin::new().permissions_path_pattern(path()))`},
		{"outside directory", `.plugin("reader",InlinedPlugin::new().permissions_path_pattern("../../*.toml"))`},
		{"computed defaults", `.plugin("reader",InlinedPlugin::new().commands(&["ping"]).default_permission(rule()))`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "src-tauri")
			writeFile(t, filepath.Join(dir, "tauri.conf.json"), conf2(""))
			writeFile(t, filepath.Join(dir, "build.rs"), "fn main() { tauri_build::try_build(tauri_build::Attributes::new()"+test.call+").unwrap(); }")
			_, _, err := scanAppManifest(dir)
			if err == nil || !strings.Contains(err.Error(), "build.rs") {
				t.Fatalf("expected specific build.rs diagnostic, got %v", err)
			}
		})
	}
}

func TestInlinedPluginBuildBindings(t *testing.T) {
	for _, tc := range []struct{ name, methods string }{
		{"one then many", `.plugin("reader", first).plugins([("reader", second)])`},
		{"many then one", `.plugins([("reader", first)]).plugin("reader", second)`},
		{"same list", `.plugins(vec![("reader", first), ("reader", second)])`},
		{"same call", `.plugin("reader", first).plugin("reader", second)`},
		{"bound pair", `.plugins([pair])`},
		{"builder", `.plugin("reader", first.commands(&NEW))`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup := `use tauri_build::{AppManifest,Attributes,InlinedPlugin};
fn main() {
  const APP: [&str;1] = ["ping"];
  static NEW: [&str; 1] = ["next_page"];
  let first = InlinedPlugin::new().commands(&["old_page"]);
  let alias = InlinedPlugin::new().commands(&NEW);
  let second = alias;
`
			if tc.name == "bound pair" {
				setup += `let pair = ("reader", second);`
			}
			script := setup + `let options = Attributes::new()` + tc.methods + `
				.app_manifest(AppManifest::new().commands(&APP));
				tauri_build::try_build(options).unwrap(); }`
			files := map[string]string{
				"src-tauri/tauri.conf.json":          conf2(""),
				"src-tauri/build.rs":                 script,
				"src-tauri/capabilities/window.json": `{"identifier":"window","windows":["main"],"permissions":["allow-ping","reader:allow-next-page"]}`,
			}
			pol, cfg, _, out := migrated(t, files)
			if !allows(pol, "plugin:reader|next_page") || !allows(pol, "ping") || allows(pol, "pong_all") || len(cfg.App.Security.DeclaredCommands) != 1 {
				t.Fatalf("wrong command selection for %s: %v", tc.name, cfg.App.Security.DeclaredCommands)
			}
			cfg.App.Security.Capabilities = []json.RawMessage{json.RawMessage(`{"identifier":"bad","windows":["main"],"permissions":["reader:allow-old-page"]}`)}
			if _, err := ipc.LoadProjectCapabilities(os.DirFS(out), "capabilities", cfg); err == nil {
				t.Fatal("replaced builder left behind its old manifest")
			}
		})
	}
}
