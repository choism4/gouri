package migrate

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestCapabilityPluginManifests(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"identifier":"org.example.viewer"}`)
	writeFile(t, filepath.Join(dir, "build.rs"), "fn main() { tauri_build::build() }")
	writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name="viewer"
version="1.0.0"
[build-dependencies]
tauri-build="2"
[dependencies]
tauri="2"
dialogs={package="tauri-plugin-dialog",version="2"}
tauri-plugin-shell={version="2",optional=true}
tauri-plugin-example="2"
[target.'cfg(windows)'.dependencies]
files={package="tauri-plugin-fs",version="2"}
[target.aarch64-unknown-linux-gnu.dependencies]
tauri-plugin-os="2"
`)
	writeFile(t, filepath.Join(dir, "Cargo.lock"), `version=4
[[package]]
name="viewer"
version="1.0.0"
dependencies=["tauri", "tauri-build", "tauri-plugin-dialog", "tauri-plugin-fs", "tauri-plugin-shell", "tauri-plugin-os", "tauri-plugin-example"]
[[package]]
name="tauri"
version="2.12.7"
[[package]]
name="tauri-build"
version="2.7.6"
[[package]]
name="tauri-plugin-dialog"
version="2.8.4"
dependencies=["tauri-plugin-fs"]
[[package]]
name="tauri-plugin-fs"
version="2.8.0"
[[package]]
name="tauri-plugin-shell"
version="2.3.5"
[[package]]
name="tauri-plugin-os"
version="2.3.2"
[[package]]
name="tauri-plugin-example"
version="2.0.0"
`)
	result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	configs, err := configByPlatform(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		goos, arch, permission string
		ok                     bool
	}{
		{"linux", "arm64", "os:default", true},
		{"linux", "amd64", "os:default", false},
		{"linux", "arm64", "fs:default", false},
		{"windows", "amd64", "fs:allow-remove", true},
		{"windows", "amd64", "fs:allow-rmove", false},
		{"windows", "amd64", "shell:default", false},
		{"darwin", "arm64", "dialog:allow-open", true},
		{"darwin", "arm64", "dialog:allow-opne", false},
		{"darwin", "arm64", "core:default", true},
		{"linux", "amd64", "example:allow-ping", true},
		{"linux", "amd64", "missing:allow-ping", false},
	} {
		t.Run(tc.goos+"-"+tc.arch+"-"+tc.permission, func(t *testing.T) {
			cfg, ok := configs[core.PlatformConfigFileName(tc.goos)]
			if !ok {
				cfg = configs[""]
			}
			cfg.App.Security.Capabilities = []json.RawMessage{json.RawMessage(`{"identifier":"main","permissions":["` + tc.permission + `"]}`)}
			_, err := ipc.LoadProjectCapabilitiesForTarget(fstest.MapFS{}, "capabilities", cfg, tc.goos, tc.arch)
			if (err == nil) != tc.ok {
				t.Errorf("accepted=%t want %t, error %v", err == nil, tc.ok, err)
			}
		})
	}
}
