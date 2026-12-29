package migrate

import (
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
)

func TestCargoBinaryChoice(t *testing.T) {
	for _, tc := range []struct {
		name, manifest, conf, want string
		files                      []string
	}{
		{"package", "", `{}`, "my-reader", []string{"src/main.rs"}},
		{"product is independent", "", `{"productName":"Reader"}`, "my-reader", nil},
		{"declared target", "[[bin]]\nname='viewer'\npath='src/main.rs'", `{}`, "viewer", []string{"src/main.rs"}},
		{"declared filename", "[[bin]]\nname='reader'\nfilename='viewer'", `{}`, "viewer", nil},
		{"default run", "default-run='viewer'\n[[bin]]\nname='editor'\n[[bin]]\nname='viewer'", `{}`, "viewer", nil},
		{"required features", "[[bin]]\nname='editor'\nrequired-features=['edit']\n[[bin]]\nname='viewer'", `{}`, "viewer", nil},
		{"feature enabled", "[[bin]]\nname='editor'\nrequired-features=['edit']\n[[bin]]\nname='viewer'\nrequired-features=['view']", `{"build":{"features":["edit"]}}`, "editor", nil},
		{"inferred", "", `{}`, "viewer", []string{"src/bin/viewer.rs"}},
		{"inferred directory", "", `{}`, "viewer", []string{"src/bin/viewer/main.rs"}},
		{"ambiguous", "", `{}`, "", []string{"src/bin/a.rs", "src/bin/b.rs"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "src-tauri")
			writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='my-reader'\nversion='0.3.0'\n"+tc.manifest)
			writeFile(t, filepath.Join(dir, "tauri.conf.json"), tc.conf)
			for _, file := range tc.files {
				writeFile(t, filepath.Join(dir, file), "fn main() {}")
			}
			got, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir})
			if err != nil {
				t.Fatal(err)
			}
			out, err := core.ParseConfig(got.ConfigJSON)
			if err != nil {
				t.Fatal(err)
			}
			if out.Build.CargoBinaryName != tc.want || got.Config.MainBinaryName != "" {
				t.Errorf("explicit name %q, Cargo name %q, want %q", got.Config.MainBinaryName, out.Build.CargoBinaryName, tc.want)
			}
			if tc.want == "" && !strings.Contains(strings.Join(got.Warnings, "\n"), "default-run") {
				t.Error("missing ambiguous target warning")
			}
			if !strings.Contains(tc.conf, "productName") && got.Config.ProductName != "my-reader" {
				t.Errorf("product %q", got.Config.ProductName)
			}
		})
	}
}

func TestCargoWorkspaceVersion(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "app", "src-tauri")
	writeFile(t, filepath.Join(root, "Cargo.toml"), "[workspace.package]\nversion='2.1.0'\n")
	writeFile(t, filepath.Join(dir, "tauri.conf.json"), "{}")
	for _, tc := range []struct{ manifest, project, want string }{
		{"", root, "2.1.0"},
		{"workspace='../..'", root, "2.1.0"},
		{"workspace='../..'", filepath.Dir(dir), core.DefaultVersion},
		{"", filepath.Dir(dir), core.DefaultVersion},
		{"[workspace.package]\nversion='3.1.2'", root, "3.1.2"},
	} {
		writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='reader'\nversion.workspace=true\n"+tc.manifest)
		got, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, ProjectRoot: tc.project})
		if err != nil || got.Config.Version != tc.want {
			t.Errorf("%s: version %q, want %q, err %v", tc.manifest, got.Config.Version, tc.want, err)
		}
	}
}

func TestCargoTargetsAndPlatformOverrides(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "src-tauri")
	writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name = "base"
version = "0.1.0"
[[bin]]
name = "reader"
required-features = ["read"]
[[bin]]
name = "editor"
required-features = ["edit"]
`)
	writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"productName":"Desktop","build":{"features":["read"]}}`)
	writeFile(t, filepath.Join(dir, "tauri.linux.conf.json"), `{"build":{"features":["edit"]}}`)
	writeFile(t, filepath.Join(dir, "tauri.windows.conf.json"), `{"mainBinaryName":"custom"}`)
	result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{core.ConfigFileName: {Data: result.ConfigJSON}}
	for name, data := range result.PlatformOverlays {
		files[name] = &fstest.MapFile{Data: data}
	}
	for _, tc := range []struct{ goos, target, explicit string }{
		{"darwin", "reader", ""}, {"windows", "reader", "custom"}, {"linux", "editor", ""},
	} {
		cfg, err := core.ParseConfigFS(files, tc.goos)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Build.CargoPackageName != "base" || cfg.Build.CargoBinaryName != tc.target || cfg.MainBinaryName != tc.explicit || cfg.ProductName != "Desktop" {
			t.Errorf("%s: package %q, target %q, explicit %q, product %q", tc.goos, cfg.Build.CargoPackageName, cfg.Build.CargoBinaryName, cfg.MainBinaryName, cfg.ProductName)
		}
	}
}

func TestCargoTraySupportDoesNotCreateAnExtraIcon(t *testing.T) {
	for _, tt := range []struct {
		manifest, build string
		enabled         bool
	}{
		{"[dependencies]\ntauri={version='2',features=['tray-icon']}", "", true},
		{"[features]\ndefault=['a']\na=['b']\nb=['a','tauri/tray-icon']", "", true},
		{"[features]\nextra=['tauri/tray-icon']", "", false},
		{"[features]\nextra=['tauri/tray-icon']", "extra", true},
		{"[features]\ndefault=['a']\na=['a','other/tray-icon']", "", false},
		{"[dependencies]\ntauri='2'", "tauri/tray-icon", true},
	} {
		dir := filepath.Join(t.TempDir(), "src-tauri")
		writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='reader'\nversion='0.1.0'\n"+tt.manifest)
		writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"build":{"features":["`+tt.build+`"]}}`)
		got, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		out, err := core.ParseConfig(got.ConfigJSON)
		if err != nil {
			t.Fatal(err)
		}
		if out.Build.CargoTrayIcon != tt.enabled || out.App.TrayIcon != nil {
			t.Errorf("%s (%s): %s", tt.manifest, tt.build, got.ConfigJSON)
		}
	}
}

func TestCargoAuthorAndDescription(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(root, "Cargo.toml"), "[workspace.package]\nauthors=['A','B']\ndescription='Library and desktop application'\n")
	writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"bundle":{"shortDescription":"","publisher":"Publisher"}}`)
	for _, tt := range []struct{ manifest, authors, description string }{
		{"authors.workspace=true\ndescription.workspace=true", "A:B", "Library and desktop application"},
		{"authors=['C']\ndescription='Package'", "C", "Package"},
		{"", "", ""},
	} {
		writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='reader'\nversion='0.1.0'\n"+tt.manifest)
		result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, ProjectRoot: root})
		if err != nil {
			t.Fatal(err)
		}
		got, err := core.ParseConfig(result.ConfigJSON)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got.Build.CargoAuthors, ":") != tt.authors || got.Build.CargoDescription != tt.description || got.Bundle.Publisher != "Publisher" || got.Bundle.ShortDescription != "" {
			t.Errorf("%s: %s", tt.manifest, result.ConfigJSON)
		}
	}
}

func TestCargoBundleFallbacks(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src-tauri")
	const fields = "description='Catalog'\nhomepage='https://example.test/app'\nlicense='MIT'\n"
	writeFile(t, filepath.Join(root, "Cargo.toml"), "[workspace.package]\n"+fields)
	writeFile(t, filepath.Join(dir, "tauri.macos.conf.json"), `{"bundle":{"shortDescription":"For Mac","homepage":"https://example.test/mac","license":"ISC"}}`)
	writeFile(t, filepath.Join(dir, "tauri.windows.conf.json"), `{"bundle":{"shortDescription":"","homepage":"","license":""}}`)
	for _, manifest := range []string{fields, "description.workspace=true\nhomepage.workspace=true\nlicense.workspace=true\n"} {
		writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='viewer'\nversion='1.0.0'\n"+manifest)
		for _, base := range []string{`{}`, `{"bundle":{"shortDescription":null,"license":null,"homepage":null}}`} {
			writeFile(t, filepath.Join(dir, "tauri.conf.json"), base)
			result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, ProjectRoot: root})
			if err != nil {
				t.Fatal(err)
			}
			files := fstest.MapFS{"gouri.conf.json": {Data: result.ConfigJSON}}
			for name, data := range result.PlatformOverlays {
				files[name] = &fstest.MapFile{Data: data}
			}
			for system, want := range map[string][3]string{
				"linux":   {"Catalog", "https://example.test/app", "MIT"},
				"darwin":  {"For Mac", "https://example.test/mac", "ISC"},
				"windows": {},
			} {
				cfg, err := core.ParseConfigFS(files, system)
				if err != nil {
					t.Fatal(err)
				}
				b := cfg.Bundle
				if got := [3]string{b.ShortDescription, b.Homepage, b.License}; got != want || cfg.Build.CargoDescription != "Catalog" || b.Active != nil {
					t.Errorf("%s: got %q, want %q, package description=%q, active=%v", system, got, want, cfg.Build.CargoDescription, b.Active)
				}
			}
		}
	}
}

func TestCargoChildWebviewSelection(t *testing.T) {
	for _, tt := range []struct {
		manifest, build string
		want            bool
	}{
		{"[dependencies]\ntauri='2'", "", false},
		{"[dependencies]\ntauri={version='2',features=['unstable']}", "", true},
		{"[dependencies]\ntauri='2'\n[features]\noptional=['tauri/unstable']", "", false},
		{"[dependencies]\ntauri='2'\n[features]\noptional=['tauri/unstable']", "optional", true},
		{"[dependencies]\nwindowing={package='tauri',version='2'}\n[features]\ndefault=['windowing/unstable']", "", true},
		{"[dependencies]\ntauri='2'\nother={version='1',features=['unstable']}", "", false},
	} {
		dir := filepath.Join(t.TempDir(), "src-tauri")
		writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='panes'\nversion='1.0.0'\n"+tt.manifest)
		writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"build":{"features":["`+tt.build+`"]}}`)
		got, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := core.ParseConfig(got.ConfigJSON)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Build.TauriFeatures == nil {
			t.Fatalf("missing Tauri feature selection: %s", got.ConfigJSON)
		}
		if cfg.Build.TauriFeatures.Unstable != tt.want {
			t.Errorf("unstable = %v, want %v for %s (%s)", cfg.Build.TauriFeatures.Unstable, tt.want, tt.manifest, tt.build)
		}
	}
}

func TestCargoPluginFeatures(t *testing.T) {
	for _, tt := range []struct {
		name, manifest, build string
		want                  *core.TauriFeatures
		tray                  bool
	}{
		{"native", "[dependencies]\nother={version='1',features=['devtools','image-ico']}", "", nil, false},
		{"plain", "[dependencies]\ntauri='2'", "", &core.TauriFeatures{}, false},
		{"URL patterns", "[dependencies]\ntauri={version='2',features=['url-pattern']}", "", &core.TauriFeatures{URLPattern: true}, false},
		{"data URLs", "[dependencies]\ntauri='2'\n[features]\nhtml=['tauri/webview-data-url']", "html", &core.TauriFeatures{WebviewDataURL: true}, false},
		{"png", "[dependencies]\ntauri={version='2',features=['image-png']}", "", &core.TauriFeatures{ImagePNG: true}, false},
		{"alias", "[dependencies]\nui={package='tauri',version='2',features=['image-ico']}\n[features]\ndefault=['ui/devtools']\nextra=['ui/tray-icon']", "extra", &core.TauriFeatures{ImageICO: true, Devtools: true}, true},
		{"weak", "[dependencies]\nui={package='tauri',version='2',optional=true}\n[features]\npng=['ui?/image-png']", "png", nil, false},
		{"enabled", "[dependencies]\nui={package='tauri',version='2',optional=true}\n[features]\npng=['ui?/image-png','dep:ui']", "png", &core.TauriFeatures{ImagePNG: true}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "src-tauri")
			writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='features'\nversion='1.0.0'\n"+tt.manifest)
			writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"build":{"features":["`+tt.build+`"]}}`)
			got, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir})
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := core.ParseConfig(got.ConfigJSON)
			if err != nil {
				t.Fatal(err)
			}
			if f := cfg.Build.TauriFeatures; (f == nil) != (tt.want == nil) || f != nil && *f != *tt.want || cfg.Build.CargoTrayIcon != tt.tray {
				t.Errorf("got features %+v tray=%v, want %+v tray=%v", f, cfg.Build.CargoTrayIcon, tt.want, tt.tray)
			}
		})
	}
}

func TestCargoPlatformFeatures(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "src-tauri")
	writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"identifier":"org.example.features"}`)
	writeFile(t, filepath.Join(dir, "tauri.windows.conf.json"), `{"build":{"features":["tools"]}}`)
	writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name='features'
version='1.0.0'
[dependencies]
tauri='2'
[features]
tools=['tauri/devtools']
[target.'cfg(not(any(target_os = "ios",target_os = "android")))'.dependencies]
tauri={version="2",features=["tray-icon"]}
[target.'cfg(any(target_vendor="apple", windows))'.dependencies]
tauri={version="2",features=["image-png"]}
[target.'cfg(all(target_family = "unix", not(target_os = "ios"),))'.dependencies]
tauri={version="2",features=["unstable"]}
[target.'cfg(target_os="linux")'.dependencies]
tauri={version="2",features=["image-ico"]}`)
	result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{core.ConfigFileName: {Data: result.ConfigJSON}}
	for name, data := range result.PlatformOverlays {
		files[name] = &fstest.MapFile{Data: data}
	}
	for _, tt := range []struct {
		goos string
		want core.TauriFeatures
		tray bool
	}{
		{"", core.TauriFeatures{}, false},
		{"windows", core.TauriFeatures{ImagePNG: true, Devtools: true}, true},
		{"darwin", core.TauriFeatures{ImagePNG: true, Unstable: true}, true},
		{"linux", core.TauriFeatures{ImageICO: true, Unstable: true}, true},
		{"android", core.TauriFeatures{Unstable: true}, false},
		{"ios", core.TauriFeatures{ImagePNG: true}, false},
	} {
		cfg, err := core.ParseConfigFS(files, tt.goos)
		if err != nil {
			t.Fatal(err)
		}
		if f := cfg.Build.TauriFeatures; f == nil || *f != tt.want || cfg.Build.CargoTrayIcon != tt.tray {
			t.Errorf("%q: got %+v tray=%v, want %+v tray=%v", tt.goos, f, cfg.Build.CargoTrayIcon, tt.want, tt.tray)
		}
	}
}

func TestCargoArchitectureFeatures(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "src-tauri")
	writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"identifier":"org.example.targets"}`)
	writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name='targets'
version='1.0.0'
[dependencies]
tauri='2'
[target.x86_64-pc-windows-msvc.dependencies]
tauri={version="2",features=["tray-icon"]}
[target.aarch64-unknown-linux-gnu.dependencies]
tauri={version="2",features=["image-ico"]}
[target.'cfg(all(target_arch="x86_64",target_env="gnu"))'.dependencies]
tauri={version="2",features=["devtools"]}
[target.'cfg(any(target_abi="eabihf", all(target_pointer_width="32", windows)))'.dependencies]
tauri={version="2",features=["image-png"]}
[target.'cfg(not(target_arch="aarch64"))'.dependencies]
tauri={version="2",features=["unstable"]}`)
	result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{core.ConfigFileName: {Data: result.ConfigJSON}}
	for name, data := range result.PlatformOverlays {
		files[name] = &fstest.MapFile{Data: data}
	}
	for _, tt := range []struct {
		goos, arch string
		want       core.TauriFeatures
		tray       bool
	}{
		{"windows", "amd64", core.TauriFeatures{Unstable: true}, true},
		{"windows", "arm64", core.TauriFeatures{}, false},
		{"windows", "386", core.TauriFeatures{ImagePNG: true, Unstable: true}, false},
		{"linux", "amd64", core.TauriFeatures{Devtools: true, Unstable: true}, false},
		{"linux", "arm64", core.TauriFeatures{ImageICO: true}, false},
		{"linux", "arm", core.TauriFeatures{ImagePNG: true, Unstable: true}, false},
		{"darwin", "arm64", core.TauriFeatures{}, false},
		{"darwin", "amd64", core.TauriFeatures{Unstable: true}, false},
	} {
		cfg, err := core.ParseConfigFS(files, tt.goos)
		if err != nil {
			t.Fatal(err)
		}
		f, tray := cfg.Build.TauriForArch(tt.arch)
		if f == nil || *f != tt.want || tray != tt.tray {
			t.Errorf("%s/%s: %+v tray=%v, want %+v tray=%v", tt.goos, tt.arch, f, tray, tt.want, tt.tray)
		}
	}
}

func TestCargoTargetSelectors(t *testing.T) {
	for _, platform := range tauriPlatforms {
		for _, arch := range cargoArchs(platform) {
			dest := cargoTarget{platform: platform, arch: arch}
			triple := dest.triple()
			if triple == "" || !dest.matches(triple) || dest.matches(triple+"-other") || dest.cfg("any()") || !dest.cfg("all()") ||
				!dest.cfg(`any(windows, unix)`) || dest.cfg("all(windows,unix)") || !dest.cfg(`not(target_endian = "big")`) {
				t.Errorf("selectors for %s/%s %q", platform, arch, triple)
			}
		}
	}
}
