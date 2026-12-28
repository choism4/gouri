package migrate

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
)

func TestCommandNumberFeaturesThroughWorkspacePaths(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(root, "Cargo.toml"), `[workspace]
members=["src-tauri","model","reader"]
resolver="2"
[workspace.dependencies]
model={path="model",default-features=false}
input={package="reader",path="reader",default-features=false}`)
	writeFile(t, filepath.Join(app, "Cargo.toml"), `[package]
name="notes"
version="1.0.0"
[dependencies]
tauri="2"
model={workspace=true}
[features]
precise=["model/accurate"]
[target.'cfg(target_os="linux")'.dependencies]
model={workspace=true,features=["keep"]}`)
	writeFile(t, filepath.Join(root, "model", "Cargo.toml"), `[package]
name="model"
version="1.0.0"
[dependencies]
input={workspace=true}
[features]
default=["accurate","keep"]
accurate=["input/decimal"]
keep=["input/ordered"]`)
	writeFile(t, filepath.Join(root, "reader", "Cargo.toml"), `[package]
name="reader"
version="1.0.0"
[dependencies]
wire={package="serde_json",version="1"}
[features]
default=["ordered","decimal"]
ordered=["wire/preserve_order"]
decimal=["wire/float_roundtrip","wire/arbitrary_precision"]`)
	member := loadCargoMember(root, app)
	configs := map[string]core.Config{core.PlatformConfigFileName("windows"): {Build: core.BuildConfig{Features: []string{"precise"}}}}
	order, roundtrip, arbitrary := serdeFeatureConditions(root, app, member, configs)
	if order != `runtime.GOOS == "linux"` || roundtrip != `runtime.GOOS == "windows"` || arbitrary != roundtrip {
		t.Fatalf("workspace features %q / %q / %q", order, roundtrip, arbitrary)
	}
}

func TestCommandNumberFeaturesUnifyActiveEdges(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(app, "Cargo.toml"), `[package]
name="app"
version="1.0.0"
[dependencies]
model={path="model",default-features=false,features=["weak"]}
adapter={path="adapter", optional=true}
[features]
enable=["dep:adapter"]`)
	writeFile(t, filepath.Join(app, "model", "Cargo.toml"), `[package]
name="model"
version="1.0.0"
[dependencies]
wire={package="serde_json",version="1",optional=true}
[features]
weak=["wire?/float_roundtrip"]
default=["dep:wire"]`)
	writeFile(t, filepath.Join(app, "adapter", "Cargo.toml"), `[package]
name="adapter"
version="1.0.0"
[dependencies]
model={path="../model"}`)
	member := loadCargoMember(root, app)
	for _, enabled := range []bool{false, true, false} {
		cfg := core.Config{}
		if enabled {
			cfg.Build.Features = []string{"enable"}
		}
		order, exact, arbitrary := serdeFeatureConditions(root, app, member, map[string]core.Config{"": cfg})
		if order != "" || arbitrary != "" || (exact == "true") != enabled {
			t.Fatalf("enabled %t: got %q / %q", enabled, order, exact)
		}
	}
}

func TestCommandNumberFeaturesIgnoreUnrelatedCrates(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "app")
	app := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(app, "Cargo.toml"), `[package]
name="app"
version="1.0.0"
edition="2021"
[dependencies]
model={path="model",optional=true}
other={path="../../other"}
macros={path="macros"}
[build-dependencies]
builder={path="builder"}
[dev-dependencies]
testkit={path="testkit"}`)
	for _, name := range []string{"model", "other", "macros", "builder", "testkit"} {
		dir := filepath.Join(app, name)
		if name == "other" {
			dir = filepath.Join(base, name)
		}
		manifest := `[package]
name="` + name + `"
version="1.0.0"
[dependencies]
serde_json={version="1",features=["float_roundtrip","preserve_order","arbitrary_precision"]}`
		if name == "macros" {
			manifest += `
[lib]
proc-macro=true`
		}
		writeFile(t, filepath.Join(dir, "Cargo.toml"), manifest)
	}
	if order, exact, arbitrary := serdeFeatureConditions(root, app, loadCargoMember(root, app), nil); order != "" || exact != "" || arbitrary != "" {
		t.Fatalf("unrelated feature applied: %q / %q", order, exact)
	}
	if _, err := os.Stat(filepath.Join(app, "Cargo.lock")); !os.IsNotExist(err) {
		t.Errorf("Cargo.lock should remain absent, got %v", err)
	}
}

func TestPluginJSONFeaturesFromLocalTargets(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"identifier":"org.example.notes"}`)
	writeFile(t, filepath.Join(root, "Cargo.toml"), `[workspace]
members=["src-tauri","model"]
resolver="2"
[workspace.dependencies]
model={path="model"}`)
	writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name="notes"
version="1.0.0"
[dependencies]
tauri="2"
model={workspace=true}`)
	writeFile(t, filepath.Join(root, "model", "Cargo.toml"), `[package]
name="model"
version="1.0.0"
[target.'cfg(target_os="linux")'.dependencies]
serde_json={version="1",features=["preserve_order"]}
[target.'cfg(target_arch="aarch64")'.dependencies]
serde_json={version="1",features=["float_roundtrip","arbitrary_precision"]}`)
	result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{core.ConfigFileName: {Data: result.ConfigJSON}}
	for name, data := range result.PlatformOverlays {
		files[name] = &fstest.MapFile{Data: data}
	}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		cfg, err := core.ParseConfigFS(files, goos)
		if err != nil {
			t.Fatal(err)
		}
		for _, arch := range []string{"amd64", "arm64"} {
			got, _ := cfg.Build.TauriForArch(arch)
			if got == nil || got.JSONPreserveOrder != (goos == "linux") || got.JSONFloatRoundtrip != (arch == "arm64") || got.JSONArbitraryPrecision != (arch == "arm64") {
				t.Errorf("%s/%s: %+v", goos, arch, got)
			}
		}
	}
}

func TestCargoResolverJSONFeatures(t *testing.T) {
	const deps = `
[dependencies]
tauri="2"
serde_json="1"
[build-dependencies]
serde_json={version="1",features=["preserve_order"]}
[target.'cfg(target_os="windows")'.dependencies]
serde_json={version="1",features=["float_roundtrip"]}
[target.'cfg(target_os="macos")'.build-dependencies]
serde_json={version="1",features=["arbitrary_precision"]}
`
	const member = `[package]
name="app"
version="1.0.0"
`
	for _, test := range []struct {
		name, workspace, app string
		shared               bool
	}{
		{"2015", "", "", true},
		{"2018", "", `edition="2018"`, true},
		{"2021", "", `edition="2021"`, false},
		{"2024", "", `edition="2024"`, false},
		{"explicit one", "", `edition="2021"
resolver="1"`, true},
		{"explicit two", "", `edition="2018"
resolver="2"`, false},
		{"virtual workspace", `[workspace]
members=["src-tauri"]`, `edition="2024"
resolver="3"`, true},
		{"workspace override", `[workspace]
members=["src-tauri"]
resolver="2"`, `edition="2018"
resolver="1"`, false},
		{"root edition", `[package]
name="top"
version="1.0.0"
edition="2024"
[workspace]
members=["src-tauri"]`, `edition="2018"`, false},
		{"inherited edition", `[package]
name="top"
version="1.0.0"
edition.workspace=true
[workspace]
members=["src-tauri"]
[workspace.package]
edition="2021"`, "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			app := filepath.Join(root, "src-tauri")
			if test.workspace != "" {
				writeFile(t, filepath.Join(root, "Cargo.toml"), test.workspace)
			}
			writeFile(t, filepath.Join(app, "Cargo.toml"), member+test.app+deps)
			writeFile(t, filepath.Join(app, "tauri.conf.json"), `{"identifier":"org.example.resolver"}`)
			m := loadCargoMember(root, app)
			if m.unifiedFeatures != test.shared {
				t.Fatalf("shared = %v", m.unifiedFeatures)
			}
			order, exact, arbitrary := serdeFeatureConditions(root, app, m, nil)
			if test.shared {
				if order != "true" || exact != "true" || arbitrary != "true" {
					t.Fatalf("resolver 1: %q / %q / %q", order, exact, arbitrary)
				}
			} else if order != "" || exact != `runtime.GOOS == "windows"` || arbitrary != "" {
				t.Fatalf("resolver 2 or 3: %q / %q / %q", order, exact, arbitrary)
			}
			res, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: app, ProjectRoot: root})
			if err != nil {
				t.Fatal(err)
			}
			if f := res.Config.Build.TauriFeatures; f == nil || f.JSONConfigOrder != test.shared || f.JSONPreserveOrder != test.shared || f.JSONFloatRoundtrip != test.shared || f.JSONArbitraryPrecision != test.shared {
				t.Fatalf("translated features %+v", f)
			}
		})
	}
}

func serdeFeatureConditions(root, src string, member cargoMember, configs map[string]core.Config) (string, string, string) {
	c := cargoFeatureConditions(root, src, member, configs)
	return c.order, c.roundtrip, c.arbitrary
}
