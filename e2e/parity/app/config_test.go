package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/migrate"
)

// TestConfigIsTheTranslatedTauriConfig keeps the two halves equivalent:
// gouri.conf.json must be what `gouri migrate` makes of tauri.conf.json.
// Regenerate it with PARITY_UPDATE_CONFIG=1.
func TestConfigIsTheTranslatedTauriConfig(t *testing.T) {
	// Read Cargo.toml, Cargo.lock and the icons just as migration does. A
	// byte-only conversion misses the executable name and the app's icon.
	translated, err := migrate.TranslateProjectConfig(migrate.ProjectConfigOptions{
		SrcTauriDir: "src-tauri",
		OutputDir:   ".",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(translated.Warnings) > 0 {
		t.Logf("translation warnings: %q", translated.Warnings)
	}
	var want map[string]any
	if err := json.Unmarshal(translated.ConfigJSON, &want); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("PARITY_UPDATE_CONFIG") == "1" {
		out, err := json.MarshalIndent(want, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("gouri.conf.json", append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	committed, err := os.ReadFile("gouri.conf.json")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(committed, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("gouri.conf.json is not the translation of tauri.conf.json; rerun with PARITY_UPDATE_CONFIG=1\n got %v\nwant %v", got, want)
	}
	if _, err := core.ParseConfig(committed); err != nil {
		t.Fatal(err)
	}
}

func TestCapabilitiesParse(t *testing.T) {
	cfg, err := core.ParseConfig(embeddedConfig)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := ipc.LoadProjectCapabilities(embeddedCapabilities, "src-tauri/capabilities", cfg)
	if err != nil || policy == nil {
		t.Fatalf("policy %v, err %v", policy, err)
	}
	if _, err := fs.Stat(embeddedDist, "dist/tray.png"); err != nil {
		t.Fatal(err)
	}
}

func TestWithWindows(t *testing.T) {
	out, err := withWindows(embeddedConfig, `[{"label":"a","title":"A","width":10,"height":20,"visible":false}]`)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.App.Windows) != 1 || cfg.App.Windows[0].Label != "a" || cfg.App.Windows[0].IsVisible() {
		t.Fatalf("windows not replaced: %+v", cfg.App.Windows)
	}
}

// TestDefaultSampleAppHasNoUnstableFeature guards the default parity sample
// app against enabling Tauri's `unstable` feature, which changes the main
// webview from WindowContent to WindowChild across every scenario.
func TestDefaultSampleAppHasNoUnstableFeature(t *testing.T) {
	cargo, err := os.ReadFile("src-tauri/Cargo.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(cargo), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "tauri =") && strings.Contains(trim, `"unstable"`) {
			t.Fatalf("src-tauri/Cargo.toml enables tauri unstable feature: %s", trim)
		}
		if strings.HasPrefix(trim, "default =") && strings.Contains(trim, `"unstable"`) {
			t.Fatalf("src-tauri/Cargo.toml enables unstable in default features: %s", trim)
		}
	}
	var raw struct {
		Build struct {
			TauriFeatures struct {
				Unstable bool `json:"unstable"`
			} `json:"tauriFeatures"`
		} `json:"build"`
	}
	if err := json.Unmarshal(embeddedConfig, &raw); err != nil {
		t.Fatal(err)
	}
	if raw.Build.TauriFeatures.Unstable {
		t.Fatal("gouri.conf.json enables build.tauriFeatures.unstable")
	}
}
