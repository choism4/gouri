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

func TestProjectPluginVersions(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"identifier":"org.example.viewer","app":{"withGlobalTauri":true}}`)
	writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name="viewer"
version="1.0.0"
[dependencies]
files={package="tauri-plugin-fs",version="2"}
tauri-plugin-dialog="2"
tauri-plugin-log={version="2",optional=true}
[target.'cfg(windows)'.dependencies]
tauri-plugin-os="2"
`)
	writeFile(t, filepath.Join(dir, "Cargo.lock"), `version=4
[[package]]
name="viewer"
version="1.0.0"
dependencies=["tauri-plugin-fs 2.4.5", "tauri-plugin-dialog", "tauri-plugin-log","tauri-plugin-os"]
[[package]]
name="tauri-plugin-fs"
version="2.4.5"
[[package]]
name="tauri-plugin-fs"
version="2.7.1"
[[package]]
name="tauri-plugin-dialog"
version="2.6.0"
[[package]]
name="tauri-plugin-dialog"
version="2.8.4"
[[package]]
name="tauri-plugin-log"
version="2.8.0"
[[package]]
name="tauri-plugin-os"
version="2.3.2"
`)
	result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	var saved core.Config
	if err := json.Unmarshal(result.ConfigJSON, &saved); err != nil {
		t.Fatal(err)
	}
	for _, c := range []core.Config{saved, result.Config} {
		v := c.Build.TauriPluginVersions
		if len(v) != 1 || v["fs"] != "2.4.5" {
			t.Fatalf("base versions %v", v)
		}
	}
	var win core.Config
	if err := json.Unmarshal(result.PlatformOverlays[core.PlatformConfigFileName("windows")], &win); err != nil {
		t.Fatal(err)
	}
	if win.Build.TauriPluginVersions["os"] != "2.3.2" {
		t.Errorf("windows versions %v", win.Build.TauriPluginVersions)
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
	_, _, code := tauriPluginBlock(member, nil, "", nil, nil)
	if !strings.Contains(code.calls, "Debounce08:true") {
		t.Fatalf("workspace lock did not select fs 2.8: %s", code.calls)
	}
}

func TestProjectTauriDependencies(t *testing.T) {
	for _, tc := range []struct {
		name string
		edge string
		want string
	}{
		{"resolved", "auto-launch 0.6.0", "0.6.0"},
		{"ambiguous", "auto-launch", ""},
		{"missing", "auto-launch 0.6.5", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "src-tauri")
			writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"identifier":"org.example.viewer"}`)
			writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name="viewer"
version="1.0.0"
[dependencies]
tauri="2"
tauri-runtime-wry="1"
auto-launch="0.5"
zbus="6"
tauri-plugin-single-instance="2"
login={package="tauri-plugin-autostart",version="2"}
`)
			writeFile(t, filepath.Join(dir, "Cargo.lock"), `version=4
[[package]]
name="viewer"
version="1.0.0"
dependencies=["tauri","tauri-runtime-wry 1.5.0","auto-launch 0.5.0", "tauri-plugin-autostart 2.7.0", "zbus 6.8.0", "tauri-plugin-single-instance"]
[[package]]
name="tauri"
version="2.11.6"
dependencies=["tauri-runtime-wry 2.11.4","http-range 0.1.5","tauri-utils 2.10.2"]
[[package]]
name="tauri-utils"
version="2.10.4"
[[package]]
name="tauri-utils"
version="2.10.2"
[[package]]
name="http-range"
version="0.1.7"
[[package]]
name="http-range"
version="0.1.5"
[[package]]
name="tauri-runtime-wry"
version="1.5.0"
[[package]]
name="tauri-runtime-wry"
version="2.11.4"
[[package]]
name="tauri-plugin-single-instance"
version="2.2.1"
dependencies=["zbus 5.9.0"]
[[package]]
name="zbus"
version="6.8.0"
[[package]]
name="zbus"
version="5.9.0"
[[package]]
name="tauri-plugin-autostart"
version="2.7.0"
dependencies=["`+tc.edge+`"]
[[package]]
name="tauri-plugin-autostart"
version="2.6.0"
dependencies=["auto-launch 0.5.0"]
[[package]]
name="auto-launch"
version="0.5.0"
[[package]]
name="auto-launch"
version="0.6.0"
`)
			result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, ProjectRoot: root})
			if err != nil {
				t.Fatal(err)
			}
			var saved core.Config
			if err := json.Unmarshal(result.ConfigJSON, &saved); err != nil {
				t.Fatal(err)
			}
			for _, build := range []core.BuildConfig{saved.Build, result.Config.Build} {
				if got := build.TauriDependencies["tauri/tauri-runtime-wry"]; got != "2.11.4" {
					t.Errorf("tauri-runtime-wry = %q, want 2.11.4", got)
				}
				if got := build.TauriDependencies["tauri/tauri-utils"]; got != "2.10.2" {
					t.Errorf("tauri-utils = %q, want 2.10.2", got)
				}
				if got := build.TauriDependencies["tauri/http-range"]; got != "0.1.5" {
					t.Errorf("http-range = %q, want 0.1.5", got)
				}
				if got := build.TauriDependencies["tauri-plugin-autostart/auto-launch"]; got != tc.want {
					t.Errorf("auto-launch = %q, want %q", got, tc.want)
				}
				if got := build.TauriDependencies["tauri-plugin-single-instance/zbus"]; got != "5.9.0" {
					t.Errorf("single-instance/zbus = %q, want 5.9.0", got)
				}
				if v := build.TauriPluginVersions; len(v) != 2 || v["autostart"] != "2.7.0" || v["single-instance"] != "2.2.1" {
					t.Errorf("direct plugins %v", v)
				}
			}
		})
	}
}

func TestWarnAboutLegacyScopeRevocations(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name="viewer"
version="1.0.0"
[dependencies]
tauri-plugin-fs="2"
tauri-plugin-persisted-scope="2"
`)
	m := loadCargoMember(root, dir)
	for _, tc := range []struct {
		version string
		n       int
	}{{"2.0.0", 1}, {"2.4.2", 1}, {"2.4.3", 0}, {"2.5.0", 0}, {"", 0}} {
		m.versions = map[string]string{"tauri-plugin-persisted-scope": tc.version}
		_, warnings, _ := tauriPluginBlock(m, nil, "", nil, nil)
		if n := strings.Count(strings.Join(warnings, "\n"), "also saves revocations"); n != tc.n {
			t.Errorf("version %q: %v", tc.version, warnings)
		}
	}
}

func TestWarnAboutSingleInstanceDBusDefaults(t *testing.T) {
	for _, tc := range []struct {
		target, plugin, bus string
		warn                bool
	}{
		{"dependencies", "2.2.1", "5.9.0", true},
		{"dependencies", "2.3.0", "5.19.0", true},
		{"dependencies", "2.2.1", "5.8.0", false},
		{"dependencies", "2.2.1", "", false},
		{"dependencies", "2.3.1", "5.9.0", false},
		{"target.'cfg(windows)'.dependencies", "2.2.1", "5.9.0", false},
	} {
		root := t.TempDir()
		dir := filepath.Join(root, "src-tauri")
		writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='viewer'\nversion='1.0.0'\n["+tc.target+"]\ntauri-plugin-single-instance='2'\n")
		m := loadCargoMember(root, dir)
		m.versions = map[string]string{"tauri-plugin-single-instance": tc.plugin, "tauri-plugin-single-instance/zbus": tc.bus}
		_, warnings, _ := tauriPluginBlock(m, nil, "", nil, nil)
		n := strings.Count(strings.Join(warnings, "\n"), "allows multiple processes on Linux")
		if (n == 1) != tc.warn || n > 1 {
			t.Errorf("%+v: %v", tc, warnings)
		}
	}
}

func TestLockedHTTPClientFeatures(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name="viewer"
version="1.2.3"
edition="2021"
[dependencies]
tauri-plugin-http="2"
reqwest={version="*",features=["zstd"]}
helper={path="helper"}
`)
	writeFile(t, filepath.Join(dir, "helper", "Cargo.toml"), `[package]
name="helper"
version="0.1.0"
[target.'cfg(target_os="linux")'.dependencies]
reqwest={version="0.12",features=["gzip"]}
`)
	for _, v := range []string{"0.12.24", "0.13.5"} {
		writeFile(t, filepath.Join(dir, "Cargo.lock"), `version=4
[[package]]
name="viewer"
version="1.2.3"
dependencies=["tauri-plugin-http","reqwest `+v+`","helper"]
[[package]]
name="tauri-plugin-http"
version="2.10.0"
dependencies=["reqwest 0.12.24"]
[[package]]
name="reqwest"
version="0.12.24"
[[package]]
name="reqwest"
version="0.13.5"
[[package]]
name="helper"
version="0.1.0"
dependencies=["reqwest 0.12.24"]
`)
		m := loadCargoMember(root, dir)
		f := cargoFeatureConditions(root, dir, m, nil)
		for _, target := range []cargoTarget{{platform: "linux", arch: "amd64"}, {platform: "macos", arch: "arm64"}} {
			c := crate{features: f.http[target]}
			if c.has("zstd") != (v == "0.12.24") || c.has("gzip") != (target.platform == "linux") {
				t.Fatalf("app %s, plugin %s: %v on %v", v, m.versions["tauri-plugin-http/reqwest"], c.features, target)
			}
		}
	}
}

func TestPluginHeaderDependencies(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"identifier":"org.example.viewer"}`)
	writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name="viewer"
version="1.0.0"
[dependencies]
tauri="2"
http="1.6"
network={package="tauri-plugin-http",version="2"}
tauri-plugin-upload="2"
tauri-plugin-updater="2"
tauri-plugin-websocket="2"`)
	writeFile(t, filepath.Join(dir, "Cargo.lock"), `version=4
[[package]]
name="viewer"
version="1.0.0"
dependencies=["tauri","http 1.6.0","tauri-plugin-http","tauri-plugin-upload","tauri-plugin-updater","tauri-plugin-websocket"]
[[package]]
name="tauri"
version="2.13.1"
dependencies=["http 1.6.0"]
[[package]]
name="http"
version="1.4.1"
[[package]]
name="http"
version="1.6.0"
[[package]]
name="reqwest"
version="0.12.28"
dependencies=["http 1.4.1"]
[[package]]
name="reqwest"
version="0.13.5"
dependencies=["http 1.6.0"]
[[package]]
name="tauri-plugin-http"
version="2.8.2"
dependencies=["http 1.4.1","reqwest 0.12.28"]
[[package]]
name="tauri-plugin-upload"
version="2.5.0"
dependencies=["reqwest 0.13.5"]
[[package]]
name="tauri-plugin-updater"
version="2.14.1"
dependencies=["http 1.6.0"]
[[package]]
name="tauri-plugin-websocket"
version="2.5.1"
dependencies=["http"]
`)
	result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	var saved core.Config
	if err = json.Unmarshal(result.ConfigJSON, &saved); err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []core.BuildConfig{saved.Build, result.Config.Build} {
		for key, want := range map[string]string{
			"tauri-plugin-http/http":           "1.4.1",
			"tauri-plugin-http/reqwest":        "0.12.28",
			"tauri-plugin-upload/reqwest/http": "1.6.0",
			"tauri-plugin-updater/http":        "1.6.0",
			"tauri-plugin-websocket/http":      "", // ambiguous
			"http":                             "",
		} {
			if got := cfg.TauriDependencies[key]; got != want {
				t.Errorf("dependency %s = %q, want %q", key, got, want)
			}
		}
	}
}
