package main

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

// Recorded with @tauri-apps/cli 2.12.6 on macOS. Each fixture is a Rust
// package named "notes" with an empty main, built with cargo build --release
// and tauri bundle --bundles app --ci --no-sign. "modified" holds top-level
// changes from the default Info.plist. A null value means the key was absent.
func TestTauriMacBundle(t *testing.T) {
	var reference struct {
		Defaults map[string]any
		Cases    map[string]struct {
			Bundle   json.RawMessage
			Plugins  json.RawMessage
			Plists   map[string]map[string]any
			Modified map[string]any
			Assets   []string
		}
	}
	data, err := os.ReadFile("testdata/macos-bundle/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &reference); err != nil {
		t.Fatal(err)
	}
	for name, c := range reference.Cases {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			src, out := filepath.Join(parent, "src-tauri"), filepath.Join(parent, "src-gouri")
			write := func(path string, data []byte) {
				t.Helper()
				file := filepath.Join(src, path)
				if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, data, 0644); err != nil {
					t.Fatal(err)
				}
			}
			input := map[string]any{
				"productName": "Notes Viewer", "version": "2.8.9", "identifier": "org.example.notes",
				"build": map[string]string{"frontendDist": "../dist"}, "bundle": c.Bundle,
			}
			if c.Plugins != nil {
				input["plugins"] = c.Plugins
			}
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			write("tauri.conf.json", raw)
			write("Cargo.toml", []byte("[package]\nname='notes'\nversion='2.8.9'\nedition='2021'\n[workspace]\n"))
			write("src/main.rs", []byte("fn main() {}\n"))
			for path, plist := range c.Plists {
				xml, err := renderPlistXML(plist)
				if err != nil {
					t.Fatal(err)
				}
				write(path, []byte(xml))
			}
			if len(c.Assets) > 0 {
				write("icons/special.icns", []byte("icns"))
			}
			result, err := migrate.TranslateProjectConfig(migrate.ProjectConfigOptions{SrcTauriDir: src, OutputDir: out})
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := core.ParseConfig(result.ConfigJSON)
			if err != nil {
				t.Fatal(err)
			}
			contents := filepath.Join(out, "Notes Viewer.app", "Contents")
			hasIcon, _, err := bundleAppIcon(out, cfg, contents)
			if err != nil {
				t.Fatal(err)
			}
			for _, file := range c.Assets {
				data, err := os.ReadFile(filepath.Join(contents, filepath.FromSlash(file)))
				if err != nil || string(data) != "icns" {
					t.Errorf("asset %s not copied intact: %v", file, err)
				}
			}
			xml, err := renderInfoPlistWithDir(out, cfg, resolveMainBinaryName(cfg), hasIcon)
			if err != nil {
				t.Fatal(err)
			}
			got, err := parsePlistXML([]byte(xml))
			if err != nil {
				t.Fatal(err)
			}
			want := maps.Clone(reference.Defaults)
			for k, v := range c.Modified {
				if v == nil {
					delete(want, k)
				} else {
					want[k] = v
				}
			}
			for k, v := range want {
				if !reflect.DeepEqual(v, got[k]) {
					t.Errorf("%s: got %#v, Tauri %#v", k, got[k], v)
				}
			}
			for k := range got {
				if _, ok := want[k]; !ok {
					t.Errorf("unexpected key %s", k)
				}
			}
		})
	}
}

func TestDesktopDeepLinkSettings(t *testing.T) {
	for _, desktop := range []string{
		`{"schemes":"one"}`, `{"schemes":[1]}`, `{"role":"Writer"}`,
		`[{"name":2}]`, `[{"domains":1}]`, `{"misspelled":[] }`, `null`,
	} {
		var cfg core.Config
		cfg.App.TauriWindowDefaults = true
		cfg.Plugins = &core.PluginsConfig{Other: map[string]json.RawMessage{
			"deep-link": json.RawMessage(`{"desktop":` + desktop + `}`),
		}}
		if _, err := renderInfoPlist(cfg, "viewer", false); err == nil {
			t.Errorf("accepted invalid desktop entry %s", desktop)
		}
		if _, err := deepLinkDesktopSchemes(cfg); err == nil {
			t.Errorf("accepted invalid desktop entry in installer %s", desktop)
		}
	}
}
