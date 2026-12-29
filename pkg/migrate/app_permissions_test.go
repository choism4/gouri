package migrate

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

// Tauri 2.12.7 / tauri-build 2.7.6. The same project was run through
// WebKitGTK: the API replies and ACL rejection strings are compared from JS.
func TestApplicationPermissionsFromProject(t *testing.T) {
	pol, cfg, warnings, out := migrated(t, map[string]string{
		"src-tauri/build.rs":        `fn main(){tauri_build::try_build(tauri_build::Attributes::new().app_manifest(tauri_build::AppManifest::new().commands(&["finish","auto_ping"]))).unwrap();}`,
		"src-tauri/tauri.conf.json": conf2(`,"capabilities":["active",{"identifier":"embedded","windows":["main"],"permissions":["allow-finish"]}]`),
		"src-tauri/capabilities/file.json": `[
          {"identifier":"active","windows":["main"],"permissions":["default","core:window:allow-title"]},
          {"identifier":"other","windows":["main"],"permissions":["unselected"]}]`,
		"src-tauri/permissions/base.toml": `
[default]
permissions = ["tools","allow-auto-ping","extra"]
[[set]]
identifier = "tools"
description = "Basic actions"
permissions = ["read-write","block-save","linux","windows","never"]

[[permission]]
identifier = "read-write"
commands.allow = ["read_list","write_list","save_list"]
[[permission]]
identifier = "block-save"
commands.deny = ["save_list"]
[[permission]]
identifier = "linux"
platforms = ["linux"]
commands.allow = ["linux_action"]
[[permission]]
identifier = "windows"
platforms = ["windows"]
commands.allow = ["windows_action"]
[[permission]]
identifier = "never"
platforms = []
commands.allow = ["empty_action"]
`,
		"src-tauri/permissions/extra/items.json":          `{"permission":[{"identifier":"extra","commands":{"allow":["custom_action"]}},{"identifier":"unselected","commands":{"allow":["unselected_action"]}}]}`,
		"src-tauri/permissions/extra/schemas/schema.json": "ignored",
	})
	if len(cfg.App.Security.AppPermissions) != 2 || strings.Contains(warnings, "own permission files") || strings.Contains(warnings, "rejected at startup") {
		t.Fatalf("manifest: %v %s", cfg.App.Security.AppPermissions, warnings)
	}
	for cmd, want := range map[string]bool{
		"finish": true, "auto_ping": true, "read_list": true, "write_list": true, "save_list": false,
		"linux_action": runtime.GOOS == "linux", "windows_action": runtime.GOOS == "windows",
		"off_action": false, "custom_action": true, "empty_action": false, "unselected_action": false,
		"plugin:window|title": true,
	} {
		if got := allows(pol, cmd); got != want {
			t.Errorf("%s allowed = %v, want %v", cmd, got, want)
		}
	}
	mappings, _, err := ScanCapabilities(filepath.Join(filepath.Dir(out), "src-tauri"))
	if err != nil {
		t.Fatal(err)
	}
	if len(mappings) == 0 {
		t.Fatal("no permission mappings")
	}
	for _, m := range mappings {
		if !m.Supported {
			t.Errorf("unmapped permission %+v", m)
		}
	}
	if err := ipc.CheckSecurityConfig(pol.Clone(), cfg.App.Security); err != nil {
		t.Fatal(err)
	}
}

// A hand-written permission can name a command without a declaration in
// build.rs. It does not grant other local commands.
func TestApplicationPermissionsWithoutGeneratedFiles(t *testing.T) {
	pol, cfg, _, _ := migrated(t, map[string]string{
		"src-tauri/tauri.conf.json":     conf2(""),
		"src-tauri/capabilities/m.json": `{"identifier":"m","windows":["main"],"permissions":["list-pages"]}`,
		"src-tauri/permissions/mine.toml": `[[permission]]
identifier = "list-pages"
commands.allow = ["pong_all"]
`,
	})
	if len(cfg.App.Security.DeclaredCommands) != 0 || allows(pol, "ping") || !allows(pol, "pong_all") || allows(pol, "list-pages") {
		t.Error("incorrect application permission mapping")
	}
}

func TestApplicationPermissionsInvalidDocument(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "permissions"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"mine.toml":   "x",
		"items.json":  `{"permission":[{"commands":{"allow":["x"]}}]}`,
		"bad.json":    `{"permission":[{"identifier":"x","platforms":["other"]}]}`,
		"badset.json": `{"set":[{"identifier":"broken","permissions":[]}]}`,
		"null.json":   `{"default":{"permissions":null}}`,
	} {
		file := filepath.Join(src, "permissions", name)
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := scanAppManifest(src); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("expected error mentioning %s, got %v", name, err)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
}
