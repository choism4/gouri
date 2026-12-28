package migrate

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestProjectTauriVersion(t *testing.T) {
	const app = `version = 4

[[package]]
name="viewer"
version="1.2.3"
dependencies=["tauri", "tauri-plugin-store"]

[[package]]
name="tauri-plugin-store"
version="2.5.1"

[[package]]
name="tauri"
version="2.12.1"
`
	const other = `
[[package]]
name="tauri"
version="2.11.2"
`
	for _, tc := range []struct{ name, lock, want string }{
		{"local", app, "2.12.1"},
		{"workspace", app, "2.12.1"},
		{"no lock", "", ""},
		{"ambiguous", app + other, ""},
		{"unrelated", other, ""},
		{"invalid", app + "[[", ""},
		{"explicit", `version=3
[[package]]
name="viewer"
version="1.2.3"
dependencies=["tauri 2.11.2 (registry+example)"]
` + other + `
[[package]]
name="tauri"
version="2.12.1"
`, "2.11.2"},
		{"stale manifest", `[[package]]
name="viewer"
version="1.2.2"
dependencies=["tauri"]
` + other, ""},
		{"outside project", app, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "app", "src-tauri")
			writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"identifier":"org.example.viewer","version":"4.0.0"}`)
			writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='viewer'\nversion='1.2.3'\n[dependencies]\ntauri='2'\n")
			lockDir := dir
			if tc.name == "workspace" || tc.name == "outside project" {
				lockDir = root
				writeFile(t, filepath.Join(root, "Cargo.toml"), "[workspace]\nmembers=['app/src-tauri']\n")
			}
			if tc.name == "outside project" {
				root = filepath.Dir(dir)
			}
			if tc.lock != "" {
				writeFile(t, filepath.Join(lockDir, "Cargo.lock"), tc.lock)
			}
			result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, ProjectRoot: root})
			if err != nil {
				t.Fatal(err)
			}
			var saved core.Config
			if err := json.Unmarshal(result.ConfigJSON, &saved); err != nil {
				t.Fatal(err)
			}
			if saved.Build.TauriCrateVersion != tc.want || result.Config.Build.TauriCrateVersion != tc.want || saved.Version != "4.0.0" || saved.Build.TauriCLIVersion != "" {
				t.Errorf("app %q, CLI %q, crate %q (want %q)", saved.Version, saved.Build.TauriCLIVersion, saved.Build.TauriCrateVersion, tc.want)
			}
		})
	}
}

func TestWorkspacePluginDependencyVersion(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "editor", "src-tauri")
	writeFile(t, filepath.Join(root, "Cargo.toml"), "[workspace]\nmembers=['editor/src-tauri']\n[workspace.package]\nversion='1.2.3'\n")
	writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='editor'\nversion.workspace=true\n[dependencies]\nfiles={package='tauri-plugin-fs',version='2',features=['watch']}\n")
	const lock = `version = 4
[[package]]
name="editor"
version="1.2.3"
dependencies=["tauri-plugin-fs 2.8.0 (registry+example)","tauri 2.13.1"]
[[package]]
name="editor"
version="1.2.3"
source="registry+example"
dependencies=["tauri-plugin-fs 2.7.1"]
[[package]]
name="tauri-plugin-fs"
version="2.7.1"
[[package]]
name="tauri-plugin-fs"
version="2.8.0"
[[package]]
name="tauri"
version="2.13.1"
`
	writeFile(t, filepath.Join(root, "Cargo.lock"), lock)
	member := loadCargoMember(root, dir)
	versions := member.versions
	if versions["tauri-plugin-fs"] != "2.8.0" || versions["tauri"] != "2.13.1" {
		t.Fatal(versions)
	}
	_, _, code := tauriPluginBlock(member, nil, "", nil)
	if !strings.Contains(code.calls, "Debounce08:true") {
		t.Fatalf("workspace lock did not select fs 2.8: %s", code.calls)
	}
}
