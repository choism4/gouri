package migrate

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Five minimal local crates expose just their dependency features. The
// expected graph comes from cargo check --offline --message-format=json,
// using compiler-artifact entries rather than Cargo's full dependency list.
const featureManifest = `[package]
name="notes"
version="1.0.0"
edition="2021"

[dependencies]
tauri={path="../tauri"}
single={package="tauri-plugin-single-instance",path="../tauri-plugin-single-instance",optional=true}
scope={package="tauri-plugin-persisted-scope",path="../tauri-plugin-persisted-scope",optional=true}
db={package="tauri-plugin-sql",path="../tauri-plugin-sql",optional=true}
tauri-plugin-store={path="../tauri-plugin-store",optional=true}

[features]
default=["scope?/protocol-asset"]
links=["dep:single","single/deep-link"]
weak=["db?/sqlite"]
sql=["dep:db"]
rich=["links","weak","tauri/tray-icon","scope"]
desktop=["rich","sql","tauri/config-json5","tauri-plugin-store"]
mysql=["db/mysql"]
cycle=["loopback"]
loopback=["cycle","tauri/config-json5"]
`

func TestCargoForwardedFeatures(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Cargo.toml"), featureManifest)
	for _, tc := range []struct{ requested, want string }{
		{"", "tauri="},
		{"links", "tauri=,tauri-plugin-single-instance=deep-link"},
		{"weak", "tauri="},
		{"sql", "tauri=,tauri-plugin-sql="},
		{"weak,sql", "tauri=,tauri-plugin-sql=sqlite"},
		{"rich", "tauri=tray-icon,tauri-plugin-persisted-scope=protocol-asset,tauri-plugin-single-instance=deep-link"},
		{"desktop", "tauri=config-json5+tray-icon,tauri-plugin-persisted-scope=protocol-asset,tauri-plugin-single-instance=deep-link,tauri-plugin-sql=sqlite,tauri-plugin-store="},
		{"mysql", "tauri=,tauri-plugin-sql=mysql"},
		{"cycle", "tauri=config-json5"},
		{"scope", "tauri=,tauri-plugin-persisted-scope=protocol-asset"},
		{"tauri-plugin-store", "tauri=,tauri-plugin-store="},
		{"tauri/tray-icon", "tauri=tray-icon"},
		{"single/deep-link", "tauri=,tauri-plugin-single-instance=deep-link"},
		{"notes/rich", "tauri=tray-icon,tauri-plugin-persisted-scope=protocol-asset,tauri-plugin-single-instance=deep-link"},
		{"links scope", "tauri=,tauri-plugin-persisted-scope=protocol-asset,tauri-plugin-single-instance=deep-link"},
		{"mysql,sql,weak", "tauri=,tauri-plugin-sql=mysql+sqlite"},
	} {
		t.Run(tc.requested, func(t *testing.T) {
			var entries []string
			crates := cratesOf(dir, tc.requested)
			for _, name := range slices.Sorted(maps.Keys(crates)) {
				c := crates[name]
				entries = append(entries, name+"="+strings.Join(c.features, "+"))
			}
			if got := strings.Join(entries, ","); got != tc.want {
				t.Errorf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestMigrateOptionalPluginFeatures(t *testing.T) {
	for _, feature := range []string{"weak", "rich", "desktop"} {
		report, main := pluginApp(t, `{"identifier":"org.example.notes","build":{"features":["`+feature+`"]}}`, featureManifest, "")
		enabled := feature != "weak"
		for code, want := range map[string]bool{
			"tauriplugin.PersistedAssetScope()": enabled,
			"tauriplugin.ForwardDeepLinks()":    enabled,
			"tauriplugin.SQL()":                 feature == "desktop",
			"tauriplugin.Store(":                feature == "desktop",
		} {
			if strings.Contains(main, code) != want {
				t.Errorf("%s expected %s present = %v, selected %v", feature, code, want, report.TauriPlugins)
			}
		}
	}
}

func TestMigrateBuildFeaturesSelectJSON5Capabilities(t *testing.T) {
	for _, feature := range []string{"links", "desktop", "cycle"} {
		policy, _, _, _ := migrated(t, map[string]string{
			"src-tauri/Cargo.toml":                 featureManifest,
			"src-tauri/tauri.conf.json":            `{"identifier":"org.example.notes","build":{"features":["` + feature + `"]}}`,
			"src-tauri/capabilities/example.json5": `{identifier:'example', windows:['main'],permissions:['core:window:allow-title']}`,
		})
		if allows(policy, "plugin:window|title") != (feature != "links") {
			t.Errorf("JSON5 capability, feature %q", feature)
		}
	}
}

func TestCargoWorkspaceFeatures(t *testing.T) {
	policy, cfg, _, out := migrated(t, map[string]string{
		"Cargo.toml": `[workspace]
members=["src-tauri"]
[workspace.dependencies]
ui={package="tauri",version="2",features=["image-png","unstable"]}
build={package="tauri-build",version="2",features=["config-json5"]}
database={package="tauri-plugin-sql",version="2",features=["sqlite"]}
tauri-plugin-store="2"`,
		"src-tauri/Cargo.toml": `[package]
name="app"
version="0.1.0"
[dependencies]
ui={workspace=true,features=["image-ico"]}
database={workspace=true,optional=true}
[build-dependencies]
build.workspace=true
[features]
default=["ui/devtools"]
extra=["ui/tray-icon","dep:database","database?/postgres"]`,
		"src-tauri/tauri.conf.json":            `{"identifier":"org.example.notes","build":{"features":["extra"]}}`,
		"src-tauri/capabilities/example.json5": `{identifier:'example', windows:['main'],permissions:['core:window:allow-title']}`,
	})
	f := cfg.Build.TauriFeatures
	if f == nil || !f.ImagePNG || !f.ImageICO || !f.Devtools || !f.Unstable || !cfg.Build.CargoTrayIcon {
		t.Fatalf("Tauri features %+v tray=%v", f, cfg.Build.CargoTrayIcon)
	}
	if !allows(policy, "plugin:window|title") {
		t.Error("inherited config-json5 ignored")
	}
	data, err := os.ReadFile(filepath.Join(out, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	main := string(data)
	if !strings.Contains(main, "tauriplugin.SQLite()") || !strings.Contains(main, "sqlpostgres") || strings.Contains(main, "tauriplugin.Store(") {
		t.Errorf("unexpected workspace plugins in generated main:\n%s", main)
	}
}

func TestCargoMemberDefaults(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "src-tauri")
	writeFile(t, filepath.Join(dir, "tauri.conf.json"), "{}")
	writeFile(t, filepath.Join(dir, "..", "Cargo.toml"), `[workspace.dependencies]
first={package="tauri-plugin-http",version="2",default-features=false,features=["unsafe-headers"]}
second={version="1",default-features=false}
third="1"
unused="2"
local={version="1",features=["shared"]}`)
	writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name="demo"
version="1.0.0"
[dependencies]
second={workspace=true,default-features=true}
third={workspace=true,default-features=false}
local="1"
[target.'cfg(unix)'.dependencies]
first={workspace=true,features=["unsafe-headers","dangerous-settings"]}`)
	crates := cratesOf(dir)
	h := crates["tauri-plugin-http"]
	if len(crates) != 4 || !h.noDefaults || !slices.Equal(h.features, []string{"dangerous-settings", "unsafe-headers"}) ||
		crates["second"].noDefaults || crates["third"].noDefaults || len(crates["local"].features) != 0 {
		t.Errorf("unexpected workspace crates: %+v", crates)
	}
}
